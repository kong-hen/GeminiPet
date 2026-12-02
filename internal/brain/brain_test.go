package brain

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseAgyModelsOutputAndClassification(t *testing.T) {
	raw := "\r\x1b[36m⠋ Fetching available models...\x1b[0m\r⠙ Fetching available models...\r" +
		"gemini-4-neon-high             Gemini 4 Neon (High)\n" +
		"gemini-4-neon-xhigh            Gemini 4 Neon (XHigh)\n" +
		"gemini-4-neon-medium           Gemini 4 Neon (Medium)\n" +
		"gemini-4-carbon-high           Gemini 4 Carbon (High)\n" +
		"gemini-4-hydrogen-high         Gemini 4 Hydrogen (High)\n" +
		"gemini-pro-orchestrator-neon   Orchestrator (Neon)\n" +
		"claude-opus-5-5-high           Claude Opus 5.5 (High)\n"

	models := ParseAgyModelsOutput(raw)
	if len(models) != 7 {
		t.Fatalf("期望解析出 7 个模型，实际得到 %d: %+v", len(models), models)
	}

	byID := make(map[string]ModelInfo, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}

	if !byID["gemini-4-neon-xhigh"].Recommended || byID["gemini-4-neon-xhigh"].Tier != "Neon" {
		t.Fatalf("neon-xhigh 分类或推荐标记异常: %+v", byID["gemini-4-neon-xhigh"])
	}
	if !byID["gemini-4-hydrogen-high"].Recommended || byID["gemini-4-hydrogen-high"].Tier != "Hydrogen" {
		t.Fatalf("hydrogen-high 分类或推荐标记异常: %+v", byID["gemini-4-hydrogen-high"])
	}
	if byID["gemini-4-carbon-high"].Tier != "Carbon" || byID["gemini-4-carbon-high"].Recommended {
		t.Fatalf("carbon-high 分类异常: %+v", byID["gemini-4-carbon-high"])
	}
	if byID["gemini-pro-orchestrator-neon"].Tier != "Orchestrator" {
		t.Fatalf("orchestrator 分类异常: %+v", byID["gemini-pro-orchestrator-neon"])
	}
	if byID["claude-opus-5-5-high"].Tier != "Claude" {
		t.Fatalf("claude 分类异常: %+v", byID["claude-opus-5-5-high"])
	}
}

func TestListModelsFallbackWhenMissingBinary(t *testing.T) {
	models, err := ListModels("/non-existent/path/to/agy")
	if err != nil {
		t.Fatalf("缺失二进制时应回退兜底模型列表而不是报错，实际 err=%v", err)
	}
	if len(models) == 0 {
		t.Fatal("兜底模型列表不应为空")
	}
	foundRec := false
	for _, m := range models {
		if m.ID == "gemini-4-neon-xhigh" && m.Recommended {
			foundRec = true
		}
	}
	if !foundRec {
		t.Fatal("兜底模型列表应包含推荐模型 gemini-4-neon-xhigh")
	}
}

func TestProbeCliMissingBinary(t *testing.T) {
	st := ProbeCli("/non-existent/path/to/agy")
	if st.Installed {
		t.Fatalf("预期 Installed=false，实际 %+v", st)
	}
	if st.Error == "" {
		t.Fatal("预期返回中文错误提示")
	}
}

// 创建一个可执行的临时占位脚本，使 ResolveBinaryPath 通过校验，实际执行交给 commandBuilder 拦截。
func makeDummyExecutable(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("写入占位脚本失败: %v", err)
	}
	return p
}

func newHelperCmdBuilder(mode string) func(ctx context.Context, binPath string, args []string, workDir string) *exec.Cmd {
	return func(ctx context.Context, _ string, args []string, workDir string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestBrainHelperProcess", "--")
		cmd.Args = append(cmd.Args, args...)
		cmd.Env = append(os.Environ(),
			"GO_WANT_BRAIN_HELPER=1",
			"BRAIN_HELPER_MODE="+mode,
		)
		if workDir != "" {
			cmd.Dir = workDir
		}
		return cmd
	}
}

// TestBrainHelperProcess 作为子进程替身模拟 agy 的 stream-json 行为。
func TestBrainHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_BRAIN_HELPER") != "1" {
		return
	}
	defer os.Exit(0)

	mode := os.Getenv("BRAIN_HELPER_MODE")
	reader := bufio.NewReader(os.Stdin)

	switch mode {
	case "nested_normal":
		fmt.Println(`{"event":"init","conversation_id":"conv-100","init":{"model":"gemini-4-neon-medium"}}`)
		turn := 0
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			var in streamUserInput
			if jErr := json.Unmarshal([]byte(strings.TrimSpace(line)), &in); jErr != nil {
				fmt.Printf(`{"event":"result","result":{"status":"ERROR","error":"bad input"}}` + "\n")
				return
			}
			turn++
			fmt.Printf(`{"event":"step_update","step_update":{"conversation_id":"conv-100","step_type":"user_input","state":"DONE"}}` + "\n")
			fmt.Printf(`{"event":"step_update","step_update":{"conversation_id":"conv-100","step_type":"agent_response","state":"ACTIVE","text_delta":"你好，"}}` + "\n")
			fmt.Printf(`{"event":"step_update","step_update":{"conversation_id":"conv-100","step_type":"agent_response","state":"DONE","text_delta":"我是星汐"}}` + "\n")
			fmt.Printf(`{"event":"result","result":{"conversation_id":"conv-100","status":"SUCCESS","response":"你好，我是星汐：%s","error":"","duration_seconds":1.25,"num_turns":%d,"usage":{"input_tokens":100,"output_tokens":20,"cache_read_tokens":%d,"total_tokens":120}}}`+"\n",
				in.Message.Content, turn, (turn-1)*80)
		}

	case "large_json_140kb":
		bigPayload := strings.Repeat("星", 48000) // ~144KB UTF-8
		fmt.Printf(`{"event":"init","conversation_id":"conv-big","init":{"model":"gemini-4-neon-high","padding":"%s"}}`+"\n", strings.Repeat("x", 130000))
		_, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fmt.Printf(`{"event":"step_update","step_update":{"conversation_id":"conv-big","step_type":"agent_response","state":"ACTIVE","text_delta":"大消息开始"}}` + "\n")
		resObj := map[string]any{
			"event": "result",
			"result": map[string]any{
				"conversation_id":  "conv-big",
				"status":           "SUCCESS",
				"response":         bigPayload,
				"duration_seconds": 2.5,
				"usage": map[string]any{
					"input_tokens":  500,
					"output_tokens": 48000,
					"total_tokens":  48500,
				},
			},
		}
		b, _ := json.Marshal(resObj)
		fmt.Println(string(b))

	case "empty_result_fallback_delta":
		fmt.Println(`{"event":"init","conversation_id":"conv-delta","init":{"model":"gemini-4-neon-medium"}}`)
		_, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"conv-delta","step_type":"thinking","state":"ACTIVE","text_delta":"[内部思考不应混入]"}}`)
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"conv-delta","step_type":"agent_response","state":"ACTIVE","text_delta":"第一段话"}}`)
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"conv-delta","step_type":"agent_response","state":"DONE","text_delta":"|||第二段话"}}`)
		fmt.Println(`{"event":"result","result":{"conversation_id":"conv-delta","status":"SUCCESS","response":"","error":"","duration_seconds":0.8,"usage":{"input_tokens":10,"output_tokens":8,"total_tokens":18}}}`)

	case "error_status":
		fmt.Println(`{"event":"init","conversation_id":"conv-err","init":{"model":"gemini-4-neon-medium"}}`)
		_, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fmt.Println(`{"event":"result","result":{"conversation_id":"conv-err","status":"FAILED","response":"","error":"模型配额已耗尽"}}`)

	case "single_shot_p":
		// 校验传入的参数中 -p 紧跟 prompt，而不是紧跟 --output-format
		args := os.Args
		foundPrompt := ""
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-p" {
				foundPrompt = args[i+1]
			}
		}
		if foundPrompt == "" || strings.HasPrefix(foundPrompt, "--") {
			fmt.Printf(`{"event":"result","result":{"status":"ERROR","error":"bad -p flag: %s"}}`+"\n", foundPrompt)
			return
		}
		fmt.Printf(`{"event":"result","result":{"conversation_id":"conv-p","status":"SUCCESS","response":"单轮回复:%s","duration_seconds":0.3,"usage":{"total_tokens":33}}}`+"\n", foundPrompt)

	case "generate_image":
		outFile, err := os.CreateTemp("", "agy-gen-*.png")
		if err != nil {
			fmt.Printf(`{"event":"result","result":{"status":"ERROR","error":"%v"}}`+"\n", err)
			return
		}
		_, _ = outFile.Write([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3, 4})
		_ = outFile.Close()
		respObj := map[string]any{
			"event": "result",
			"result": map[string]any{
				"conversation_id":  "conv-draw",
				"status":           "SUCCESS",
				"response":         fmt.Sprintf(`已画好：{"generatedPath":%q}`, outFile.Name()),
				"duration_seconds": 1.2,
			},
		}
		b, _ := json.Marshal(respObj)
		fmt.Println(string(b))

	case "generate_image_stale_file":
		outFile, err := os.CreateTemp("", "agy-stale-*.png")
		if err != nil {
			fmt.Printf(`{"event":"result","result":{"status":"ERROR","error":"%v"}}`+"\n", err)
			return
		}
		_, _ = outFile.Write([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 9, 9})
		_ = outFile.Close()
		oldTime := time.Now().Add(-1 * time.Hour)
		_ = os.Chtimes(outFile.Name(), oldTime, oldTime)
		respObj := map[string]any{
			"event": "result",
			"result": map[string]any{
				"conversation_id": "conv-stale",
				"status":          "SUCCESS",
				"response":        fmt.Sprintf(`{"generatedPath":%q}`, outFile.Name()),
			},
		}
		b, _ := json.Marshal(respObj)
		fmt.Println(string(b))

	case "unexpected_exit":
		fmt.Println(`{"event":"init","conversation_id":"conv-crash","init":{"model":"gemini-4-neon-medium"}}`)
		_, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fmt.Println(`{"event":"result","result":{"conversation_id":"conv-crash","status":"SUCCESS","response":"临退前回复","duration_seconds":0.1,"usage":{"total_tokens":10}}}`)
		os.Exit(2)
	}
}

func TestManagerNestedStreamEventsAndCallbacks(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	var (
		mu             sync.Mutex
		thinkingEvents []bool
		logCount       int
	)

	mgr := NewManager(Config{
		BinaryPath:           dummyBin,
		Model:                "gemini-4-neon-medium",
		SandboxDir:           t.TempDir(),
		PersistentStream:     true,
		MaxTurnsBeforeRotate: 2,
		TurnTimeoutSecs:      10,
		OnThinking: func(thinking bool) {
			mu.Lock()
			thinkingEvents = append(thinkingEvents, thinking)
			mu.Unlock()
		},
		OnLog: func(level, msg string) {
			mu.Lock()
			logCount++
			mu.Unlock()
		},
	})
	mgr.commandBuilder = newHelperCmdBuilder("nested_normal")
	defer mgr.Stop()

	res1, err := mgr.SendTurn(context.Background(), "第一句")
	if err != nil {
		t.Fatalf("第 1 轮失败: %v", err)
	}
	if res1.RawText != "你好，我是星汐：第一句" || res1.ConversationID != "conv-100" {
		t.Fatalf("第 1 轮响应异常: %+v", res1)
	}

	res2, err := mgr.SendTurn(context.Background(), "第二句")
	if err != nil {
		t.Fatalf("第 2 轮失败: %v", err)
	}
	if res2.CacheReadTokens != 80 {
		t.Fatalf("第 2 轮应复用缓存 token=80，实际 %d", res2.CacheReadTokens)
	}

	st := mgr.Status()
	if !st.Running || st.TurnCount != 2 || st.LastCacheReadTokens != 80 {
		t.Fatalf("状态字段异常: %+v", st)
	}

	// 第 3 轮应触发 MaxTurnsBeforeRotate=2 自动轮转重置
	res3, err := mgr.SendTurn(context.Background(), "第三句")
	if err != nil {
		t.Fatalf("轮转后第 3 轮失败: %v", err)
	}
	if res3.CacheReadTokens != 0 || mgr.Status().TurnCount != 1 {
		t.Fatalf("轮转后预期 TurnCount 重置为 1 且 cache=0，实际 res=%+v, status=%+v", res3, mgr.Status())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(thinkingEvents) != 6 || !thinkingEvents[0] || thinkingEvents[1] {
		t.Fatalf("OnThinking 回调序列异常: %+v", thinkingEvents)
	}
	if logCount == 0 {
		t.Fatal("预期收到 OnLog 日志回调")
	}
}

func TestManagerLargeJSONLineOver100KB(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	mgr := NewManager(Config{
		BinaryPath:       dummyBin,
		SandboxDir:       t.TempDir(),
		PersistentStream: true,
		TurnTimeoutSecs:  10,
	})
	mgr.commandBuilder = newHelperCmdBuilder("large_json_140kb")
	defer mgr.Stop()

	res, err := mgr.SendTurn(context.Background(), "测试大行")
	if err != nil {
		t.Fatalf("读取 >100KB JSON 行失败: %v", err)
	}
	if len(res.RawText) < 100*1024 {
		t.Fatalf("预期返回文本大于 100KB，实际 %d bytes", len(res.RawText))
	}
}

func TestManagerEmptyResultFallbackToTextDelta(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	mgr := NewManager(Config{
		BinaryPath:       dummyBin,
		SandboxDir:       t.TempDir(),
		PersistentStream: true,
		TurnTimeoutSecs:  10,
	})
	mgr.commandBuilder = newHelperCmdBuilder("empty_result_fallback_delta")
	defer mgr.Stop()

	res, err := mgr.SendTurn(context.Background(), "测试 delta 保底")
	if err != nil {
		t.Fatalf("期望 delta 保底成功，实际 err=%v", err)
	}
	if res.RawText != "第一段话|||第二段话" {
		t.Fatalf("delta 保底内容异常，期望 '第一段话|||第二段话'，实际 %q", res.RawText)
	}
}

func TestManagerErrorStatusReturned(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	mgr := NewManager(Config{
		BinaryPath:       dummyBin,
		SandboxDir:       t.TempDir(),
		PersistentStream: true,
		TurnTimeoutSecs:  10,
	})
	mgr.commandBuilder = newHelperCmdBuilder("error_status")
	defer mgr.Stop()

	_, err := mgr.SendTurn(context.Background(), "触发失败")
	if err == nil || !strings.Contains(err.Error(), "FAILED") || !strings.Contains(err.Error(), "模型配额已耗尽") {
		t.Fatalf("预期返回包含 FAILED 与错误详情的错误，实际: %v", err)
	}
	if mgr.Status().LastError == "" {
		t.Fatal("预期 BrainStatus.LastError 记录错误信息")
	}
}

func TestManagerSingleShotPromptFlagOrder(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	mgr := NewManager(Config{
		BinaryPath:       dummyBin,
		SandboxDir:       t.TempDir(),
		PersistentStream: false,
		TurnTimeoutSecs:  10,
	})
	mgr.commandBuilder = newHelperCmdBuilder("single_shot_p")
	defer mgr.Stop()

	res, err := mgr.SendTurn(context.Background(), "你好单轮")
	if err != nil {
		t.Fatalf("单轮模式失败: %v", err)
	}
	if res.RawText != "单轮回复:你好单轮" {
		t.Fatalf("单轮回复异常: %+v", res)
	}
}

func TestManagerGenerateImage(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	mgr := NewManager(Config{
		BinaryPath:      dummyBin,
		SandboxDir:      t.TempDir(),
		TurnTimeoutSecs: 10,
	})
	mgr.commandBuilder = newHelperCmdBuilder("generate_image")

	imgPath, err := mgr.GenerateImage(context.Background(), "星空下喝奶茶的少女", t.TempDir())
	if err != nil {
		t.Fatalf("GenerateImage 失败: %v", err)
	}
	defer os.Remove(imgPath)

	info, err := os.Stat(imgPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("期望返回真实存在的图片文件，实际 path=%q err=%v", imgPath, err)
	}
}

func TestGenerateImageIsolationAndPathSecurity(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	workDir := t.TempDir()
	mgr := NewManager(Config{
		BinaryPath:       dummyBin,
		SandboxDir:       workDir,
		PersistentStream: true,
		TurnTimeoutSecs:  10,
	})
	defer mgr.Stop()

	// 1. 先跑一轮常规对话，建立主对话 ConversationID="conv-big"
	mgr.commandBuilder = newHelperCmdBuilder("large_json_140kb")
	res, err := mgr.SendTurn(context.Background(), "第一轮")
	if err != nil || res.ConversationID != "conv-big" {
		t.Fatalf("首轮建立对话会话失败: res=%+v err=%v", res, err)
	}

	// 2. 运行独立生图任务（返回 conversation_id="conv-draw"），不得污染主对话 ConversationID
	mgr.commandBuilder = newHelperCmdBuilder("generate_image")
	imgPath, err := mgr.GenerateImage(context.Background(), "夜雨咖啡馆", workDir)
	if err != nil {
		t.Fatalf("GenerateImage 失败: %v", err)
	}
	_ = os.Remove(imgPath)
	if gotConv := mgr.Status().ConversationID; gotConv != "conv-big" {
		t.Fatalf("GenerateImage 污染了主对话 ConversationID: got=%q want=%q", gotConv, "conv-big")
	}

	// 3. 验证生图返回任务开始前的存量图片（模拟诱导读取已有缓存图片）时被拒绝
	mgr.commandBuilder = newHelperCmdBuilder("generate_image_stale_file")
	if _, err := mgr.GenerateImage(context.Background(), "诱导读取旧文件", workDir); err == nil {
		t.Fatal("预期返回任务开始前的存量文件时被安全拦截")
	}

	// 4. 验证目录白名单：即使文件是新创建的，只要不在允许目录内就拒绝返回
	allowedOnly := filepath.Join(workDir, "allowed-only")
	outsideDir := filepath.Join(workDir, "secret-outside")
	_ = os.MkdirAll(allowedOnly, 0o755)
	_ = os.MkdirAll(outsideDir, 0o755)
	secretImg := filepath.Join(outsideDir, "private.png")
	if err := os.WriteFile(secretImg, []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("写入测试图片失败: %v", err)
	}
	if got := extractGeneratedImagePath(fmt.Sprintf(`{"generatedPath":%q}`, secretImg), []string{allowedOnly}, time.Now().Add(-time.Minute)); got != "" {
		t.Fatalf("白名单外目录的图片不应被接受: got=%q", got)
	}

	// 5. 验证 ~/.gemini/antigravity-cli/brain 目录被放行，且带前置文本+含空格路径的嵌入式 JSON 可正确解析
	fakeHome := t.TempDir()
	cliConvDir := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "brain", "conv-cli-1234")
	spacedWorkDir := filepath.Join(fakeHome, "Application Support", "GeminiPet", "draw-work")
	if err := os.MkdirAll(cliConvDir, 0o755); err != nil {
		t.Fatalf("创建模拟 antigravity-cli 目录失败: %v", err)
	}
	if err := os.MkdirAll(spacedWorkDir, 0o755); err != nil {
		t.Fatalf("创建含空格工作目录失败: %v", err)
	}
	cliImg := filepath.Join(cliConvDir, "xingxi_cat.jpg")
	spacedImg := filepath.Join(spacedWorkDir, "draw_spaced.png")
	if err := os.WriteFile(cliImg, []byte{0xFF, 0xD8, 0xFF, 0xE0}, 0o644); err != nil {
		t.Fatalf("写入测试 jpg 失败: %v", err)
	}
	if err := os.WriteFile(spacedImg, []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("写入含空格路径图片失败: %v", err)
	}

	allowedWithCLI := allowedImageDirsForHome(spacedWorkDir, fakeHome)
	since := time.Now().Add(-time.Minute)

	wrappedCLIResp := fmt.Sprintf("已调用图片生成子代理，等待图片生成完成。\n{\"generatedPath\":%q}", cliImg)
	if got := extractGeneratedImagePath(wrappedCLIResp, allowedWithCLI, since); got != filepath.Clean(cliImg) {
		t.Fatalf("未能识别 antigravity-cli/brain 产物路径: got=%q want=%q", got, cliImg)
	}

	wrappedSpacedResp := fmt.Sprintf("已调用图片生成子代理，等待图片生成完成。\n```json\n{\"generatedPath\":%q}\n```", spacedImg)
	if got := extractGeneratedImagePath(wrappedSpacedResp, allowedWithCLI, since); got != filepath.Clean(spacedImg) {
		t.Fatalf("未能提取含空格路径的内嵌 JSON: got=%q want=%q", got, spacedImg)
	}

	// 6. 模型漏写路径时，可按本次生图 conversation_id 兜底定位 antigravity-cli/brain/<convId> 新产物
	if got := findRecentGeneratedImageInConvDirsForHome(spacedWorkDir, fakeHome, "conv-cli-1234", allowedWithCLI, since); got != filepath.Clean(cliImg) {
		t.Fatalf("conversation_id 兜底扫描未命中预期图片: got=%q want=%q", got, cliImg)
	}

	// 7. 识别 503 服务端无容量错误，返回明确中文归因
	err503 := classifyGenerateImageFailure("transport error (Unavailable, HTTP 503): No capacity available for model gemini-3.1-flash-image on the server")
	if !strings.Contains(err503.Error(), "HTTP 503") || !strings.Contains(err503.Error(), "无可用容量") {
		t.Fatalf("503 错误归因不准确: %v", err503)
	}
}

func TestLiveAgyStreamTwoTurns(t *testing.T) {
	if os.Getenv("GEMINI_PET_LIVE_AGY") != "1" {
		t.Skip("未设置 GEMINI_PET_LIVE_AGY=1，跳过真实 agy 联调测试")
	}

	sandboxDir := t.TempDir()
	mgr := NewManager(Config{
		Model:            "gemini-4-neon-low",
		SandboxDir:       sandboxDir,
		PersistentStream: true,
		TurnTimeoutSecs:  60,
	})
	defer mgr.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	res1, err := mgr.SendTurn(ctx, "记住暗号：海盐气泡水。请只回复“收到”。")
	if err != nil {
		t.Fatalf("真实 agy 第 1 轮调用失败: %v", err)
	}
	if strings.TrimSpace(res1.RawText) == "" {
		t.Fatal("真实 agy 第 1 轮响应为空")
	}

	res2, err := mgr.SendTurn(ctx, "刚才的暗号是什么？只回复暗号名称。")
	if err != nil {
		t.Fatalf("真实 agy 第 2 轮调用失败: %v", err)
	}
	if strings.TrimSpace(res2.RawText) == "" {
		t.Fatal("真实 agy 第 2 轮响应为空")
	}
	if res2.ConversationID == "" || res2.ConversationID != res1.ConversationID {
		t.Fatalf("预期两轮复用同一 conversationId，turn1=%q turn2=%q", res1.ConversationID, res2.ConversationID)
	}
	if res2.CacheReadTokens <= 0 {
		t.Fatalf("预期第 2 轮复用上下文缓存 (cacheReadTokens > 0)，实际=%d", res2.CacheReadTokens)
	}
}

func TestManagerOnStatusChangeCallbacksAndNoDeadlock(t *testing.T) {
	dummyBin := makeDummyExecutable(t)
	var (
		mu       sync.Mutex
		statuses []BrainStatus
	)
	var mgr *Manager
	mgr = NewManager(Config{
		BinaryPath:       dummyBin,
		Model:            "gemini-4-neon-medium",
		SandboxDir:       t.TempDir(),
		PersistentStream: true,
		TurnTimeoutSecs:  10,
		OnStatusChange: func(st BrainStatus) {
			// 在回调中直接调用 Status() 验证回调是在 stateMu 锁外触发的，不会死锁
			snap := mgr.Status()
			mu.Lock()
			statuses = append(statuses, st)
			_ = snap
			mu.Unlock()
		},
	})
	mgr.commandBuilder = newHelperCmdBuilder("nested_normal")

	if _, err := mgr.SendTurn(context.Background(), "第一句"); err != nil {
		t.Fatalf("SendTurn 失败: %v", err)
	}
	if err := mgr.Restart(); err != nil {
		t.Fatalf("Restart 失败: %v", err)
	}
	mgr.Stop()

	mu.Lock()
	got := append([]BrainStatus(nil), statuses...)
	mu.Unlock()

	if len(got) < 3 {
		t.Fatalf("期望至少收到 Turn/Restart(Stop+Start)/Stop 状态回调，实际=%+v", got)
	}
	if got[0].TurnCount != 1 || got[0].Thinking {
		t.Fatalf("首轮结束状态异常: %+v", got[0])
	}
	last := got[len(got)-1]
	if last.Running || last.Thinking {
		t.Fatalf("Stop 后状态应为 Running=false, Thinking=false，实际=%+v", last)
	}

	// 验证常驻进程意外退出时也能触发 OnStatusChange
	exitCh := make(chan BrainStatus, 4)
	mgrCrash := NewManager(Config{
		BinaryPath:       dummyBin,
		Model:            "gemini-4-neon-medium",
		SandboxDir:       t.TempDir(),
		PersistentStream: true,
		TurnTimeoutSecs:  10,
		OnStatusChange: func(st BrainStatus) {
			if !st.Running && st.LastError != "" {
				select {
				case exitCh <- st:
				default:
				}
			}
		},
	})
	mgrCrash.commandBuilder = newHelperCmdBuilder("unexpected_exit")
	defer mgrCrash.Stop()

	if _, err := mgrCrash.SendTurn(context.Background(), "触发退出"); err != nil {
		t.Fatalf("SendTurn 失败: %v", err)
	}
	select {
	case st := <-exitCh:
		if st.Running || !strings.Contains(st.LastError, "常驻进程退出") {
			t.Fatalf("意外退出状态不符合预期: %+v", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("超时未收到常驻进程意外退出的 OnStatusChange 回调")
	}
}

func TestProbeCliCachedAndListModelsCached(t *testing.T) {
	tmpDir := t.TempDir()
	counterFile := filepath.Join(tmpDir, "count.txt")
	scriptPath := filepath.Join(tmpDir, "agy-mock")
	script := fmt.Sprintf(`#!/bin/sh
echo "x" >> %q
if [ "$1" = "--version" ]; then
  echo "agy 1.2.3"
  exit 0
fi
if [ "$1" = "models" ]; then
  echo "gemini-4-neon-high Gemini 4 Neon (High)"
  echo "gemini-4-carbon-medium Gemini 4 Carbon (Medium)"
  exit 0
fi
exit 0
`, counterFile)
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("写入 mock 脚本失败: %v", err)
	}

	origNow := probeCacheNow
	fakeNow := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	probeCacheNow = func() time.Time { return fakeNow }
	defer func() {
		probeCacheNow = origNow
		probeCacheMu.Lock()
		probeCacheBuckets = make(map[string]*probeCacheBucket)
		probeCacheMu.Unlock()
	}()

	countInvocations := func() int {
		raw, err := os.ReadFile(counterFile)
		if err != nil {
			return 0
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) == 1 && lines[0] == "" {
			return 0
		}
		return len(lines)
	}

	// 1. ProbeCliCached 命中缓存（含 TrimSpace 分桶一致）
	st1 := ProbeCliCached(scriptPath, false)
	if !st1.Installed || !st1.Authenticated || st1.Version != "agy 1.2.3" {
		t.Fatalf("ProbeCliCached 结果异常: %+v", st1)
	}
	cAfterFirst := countInvocations()
	if cAfterFirst != 2 { // --version + models
		t.Fatalf("期望首次 ProbeCliCached 执行 2 次命令，实际 %d", cAfterFirst)
	}

	st2 := ProbeCliCached("  "+scriptPath+"  ", false)
	if !st2.Authenticated || countInvocations() != cAfterFirst {
		t.Fatalf("带空白相同路径应命中缓存，调用次数=%d", countInvocations())
	}

	// forceRefresh 强制刷新
	_ = ProbeCliCached(scriptPath, true)
	if countInvocations() != cAfterFirst+2 {
		t.Fatalf("forceRefresh=true 应触发重新探测，调用次数=%d", countInvocations())
	}

	// 2. ListModelsCached 命中缓存、并发安全与 5 分钟 TTL 过期
	m1, err := ListModelsCached(scriptPath, false)
	if err != nil || len(m1) != 2 {
		t.Fatalf("ListModelsCached 失败: len=%d err=%v", len(m1), err)
	}
	cAfterModels := countInvocations()

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, e := ListModelsCached(scriptPath, false)
			if e != nil || len(m) != 2 {
				t.Errorf("并发 ListModelsCached 异常: len=%d err=%v", len(m), e)
			}
			_ = ProbeCliCached(scriptPath, false)
		}()
	}
	wg.Wait()
	if countInvocations() != cAfterModels {
		t.Fatalf("TTL 内并发查询应全部命中缓存，实际调用次数从 %d 变为 %d", cAfterModels, countInvocations())
	}

	// 推进时间超过 5 分钟，应自动失效重查
	fakeNow = fakeNow.Add(6 * time.Minute)
	m2, err := ListModelsCached(scriptPath, false)
	if err != nil || len(m2) != 2 || countInvocations() != cAfterModels+1 {
		t.Fatalf("超过 5 分钟 TTL 后应刷新模型缓存，调用次数=%d err=%v", countInvocations(), err)
	}

	// 3. CLI 失败返回兜底清单时不得负缓存 5 分钟，后续登录恢复应立即读到真实模型
	flakyFlag := filepath.Join(tmpDir, "logged_in")
	flakyScript := filepath.Join(tmpDir, "agy-flaky")
	flakyBody := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "models" ]; then
  if [ -f %q ]; then
    echo "gemini-4-neon-xhigh Gemini 4 Neon (XHigh)"
    exit 0
  fi
  echo "not logged in"
  exit 1
fi
exit 0
`, flakyFlag)
	if err := os.WriteFile(flakyScript, []byte(flakyBody), 0o755); err != nil {
		t.Fatal(err)
	}
	fbModels, err := ListModelsCached(flakyScript, false)
	if err != nil || len(fbModels) != len(DefaultFallbackModels()) {
		t.Fatalf("未登录应回退兜底模型清单: len=%d err=%v", len(fbModels), err)
	}
	// 立即模拟登录成功（不推进时间），再次查询必须直接命中真实模型而非被负缓存锁死
	if err := os.WriteFile(flakyFlag, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	realModels, err := ListModelsCached(flakyScript, false)
	if err != nil || len(realModels) != 1 || realModels[0].ID != "gemini-4-neon-xhigh" {
		t.Fatalf("登录后应立即拉取到真实模型，不应命中兜底负缓存: %+v err=%v", realModels, err)
	}
}

func TestDefaultCommandBuilderSetsWorkDirAndSafeNilAttrs(t *testing.T) {
	applyPlatformCmdAttrs(nil)

	workDir := t.TempDir()
	cmd := defaultCommandBuilder(context.Background(), "agy", []string{"--version"}, workDir)
	if cmd.Dir != workDir {
		t.Fatalf("期望工作目录为 %q，实际为 %q", workDir, cmd.Dir)
	}
	if len(cmd.Args) != 2 || cmd.Args[1] != "--version" {
		t.Fatalf("命令参数异常: %+v", cmd.Args)
	}
}
