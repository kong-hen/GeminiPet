package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeTinyPNGBytes(t *testing.T, w, h int, noisy bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	rng := rand.New(rand.NewSource(42))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if noisy {
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(rng.Intn(256)),
					G: uint8(rng.Intn(256)),
					B: uint8(rng.Intn(256)),
					A: 255,
				})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 56, G: 189, B: 248, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码测试 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestStoreSeedStickersAddCollectDeleteAndHTTPTraversal(t *testing.T) {
	mediaDir := filepath.Join(t.TempDir(), "media")
	sandboxDir := filepath.Join(t.TempDir(), "sandbox")

	store, err := NewStore(mediaDir)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	stickers := store.ListStickers()
	if len(stickers) != 6 {
		t.Fatalf("期望内置植入 6 张星汐贴纸，实际 %d", len(stickers))
	}
	if _, ok := store.GetSticker("happy"); !ok {
		t.Fatal("缺少内置 happy 贴纸")
	}

	// 验证 DataURL 保存入站图片并同步到沙箱 inbox/
	pngData := makeTinyPNGBytes(t, 24, 16, false)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData)
	saved, err := store.SaveInboxFromDataURL(dataURL, "hello.png", sandboxDir)
	if err != nil {
		t.Fatalf("SaveInboxFromDataURL 失败: %v", err)
	}
	if saved.Width != 24 || saved.Height != 16 || !strings.HasPrefix(saved.SandboxRelPath, "inbox/") {
		t.Fatalf("入站图片保存属性异常: %+v", saved)
	}
	if _, err := os.Stat(filepath.Join(sandboxDir, filepath.FromSlash(saved.SandboxRelPath))); err != nil {
		t.Fatalf("沙箱副本未写入: %v", err)
	}

	// 从本地媒体路径收藏为新表情包，然后删除
	collected, err := store.SaveMediaAsSticker(saved.URL, "测试收藏", []string{"开心", "测试", "开心"})
	if err != nil {
		t.Fatalf("SaveMediaAsSticker 失败: %v", err)
	}
	if len(collected.Tags) != 2 || len(store.ListStickers()) != 7 {
		t.Fatalf("收藏标签去重或列表数量异常: %+v", collected)
	}
	if err := store.DeleteSticker(collected.ID); err != nil {
		t.Fatalf("DeleteSticker 失败: %v", err)
	}
	if len(store.ListStickers()) != 6 {
		t.Fatalf("删除后预期恢复 6 张，实际 %d", len(store.ListStickers()))
	}

	// HTTPHandler 正常访问与目录穿越防护
	handler := store.HTTPHandler()
	reqOK := httptest.NewRequest(http.MethodGet, "/media/stickers/happy.jpg", nil)
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || recOK.Body.Len() == 0 {
		t.Fatalf("HTTP 读取内置贴纸失败: code=%d len=%d", recOK.Code, recOK.Body.Len())
	}

	reqBad := httptest.NewRequest(http.MethodGet, "/media/../../etc/passwd", nil)
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusNotFound {
		t.Fatalf("目录穿越请求应返回 404，实际 %d", recBad.Code)
	}
}

func TestSaveInboxFromURLImportGeneratedAndPrepareBytesForQQ(t *testing.T) {
	mediaDir := filepath.Join(t.TempDir(), "media")
	sandboxDir := filepath.Join(t.TempDir(), "sandbox")
	store, err := NewStore(mediaDir)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	store.allowPrivateURLs = true

	pngBytes := makeTinyPNGBytes(t, 12, 12, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	saved, err := store.SaveInboxFromURL(context.Background(), srv.URL+"/test.png", "qq.png", sandboxDir)
	if err != nil {
		t.Fatalf("SaveInboxFromURL 失败: %v", err)
	}
	if !strings.HasPrefix(saved.URL, "/media/inbox/") {
		t.Fatalf("入站 URL 异常: %q", saved.URL)
	}

	// 测试转存生成图
	genSrc := filepath.Join(t.TempDir(), "raw_gen.png")
	if err := os.WriteFile(genSrc, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	dest, urlPath, w, h, err := store.ImportGeneratedImage(genSrc)
	if err != nil || w != 12 || h != 12 || !strings.HasPrefix(urlPath, "/media/generated/") {
		t.Fatalf("ImportGeneratedImage 异常: dest=%q url=%q w=%d h=%d err=%v", dest, urlPath, w, h, err)
	}

	// 制造超过 3.5MB 的高噪 PNG 测试 QQ 压缩逻辑
	hugePNG := makeTinyPNGBytes(t, 1400, 1400, true)
	if len(hugePNG) <= MaxQQUploadBytes {
		t.Fatalf("构造的测试 PNG (%dB) 未大于阈值 %dB", len(hugePNG), MaxQQUploadBytes)
	}
	hugePath := filepath.Join(t.TempDir(), "huge.png")
	if err := os.WriteFile(hugePath, hugePNG, 0o644); err != nil {
		t.Fatal(err)
	}
	outName, outBytes, err := store.PrepareBytesForQQ(hugePath)
	if err != nil {
		t.Fatalf("PrepareBytesForQQ 压缩失败: %v", err)
	}
	if len(outBytes) > MaxQQUploadBytes || !strings.HasSuffix(outName, ".jpg") {
		t.Fatalf("压缩后体积仍超限或格式未转为 jpg: name=%q len=%d", outName, len(outBytes))
	}

	// 验证 PruneSandboxInbox 仅保留最新 maxKeep 份沙箱图片
	sbDir := t.TempDir()
	sbInbox := filepath.Join(sbDir, "inbox")
	if err := os.MkdirAll(sbInbox, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		p := filepath.Join(sbInbox, fmt.Sprintf("img_%d.png", i))
		_ = os.WriteFile(p, pngBytes, 0o644)
		mod := time.Now().Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, mod, mod)
	}
	PruneSandboxInbox(sbDir, 2)
	kept, _ := os.ReadDir(sbInbox)
	if len(kept) != 2 {
		t.Fatalf("期望 PruneSandboxInbox 保留 2 份，实际 %d", len(kept))
	}
}

func TestResizeImageSmoothBoxAndBilinear(t *testing.T) {
	// 1. 4x4 黑白棋盘格降采样为 2x2：Box Filter 应平均得到约 128 的平滑灰度，而非最近邻的 0 或 255
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			v := uint8(0)
			if (x+y)%2 == 0 {
				v = 255
			}
			src.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	down := resizeImageNearestOrBox(src, 0.5)
	if down.Bounds().Dx() != 2 || down.Bounds().Dy() != 2 {
		t.Fatalf("降采样尺寸异常: %+v", down.Bounds())
	}
	c00 := down.At(0, 0).(color.RGBA)
	if c00.R < 120 || c00.R > 135 {
		t.Fatalf("Box 降采样应产生平滑灰度均值(~128)，实际=%+v", c00)
	}

	// 2. 2x2 黑白边界升采样为 4x4：双线性插值应产生平滑中间过渡色
	small := image.NewRGBA(image.Rect(0, 0, 2, 2))
	small.SetRGBA(0, 0, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	small.SetRGBA(1, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	small.SetRGBA(0, 1, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	small.SetRGBA(1, 1, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	up := resizeImageNearestOrBox(small, 2.0)
	if up.Bounds().Dx() != 4 || up.Bounds().Dy() != 4 {
		t.Fatalf("升采样尺寸异常: %+v", up.Bounds())
	}
	midLeft := up.At(1, 0).(color.RGBA)
	if midLeft.R == 0 || midLeft.R == 255 {
		t.Fatalf("双线性升采样中间像素应有平滑过渡值，实际=%+v", midLeft)
	}
}

func TestPruneSubdirAndAutoPruneOnSave(t *testing.T) {
	mediaDir := filepath.Join(t.TempDir(), "media")
	store, err := NewStore(mediaDir)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	pngBytes := makeTinyPNGBytes(t, 8, 8, false)
	inboxDir := filepath.Join(mediaDir, "inbox")
	generatedDir := filepath.Join(mediaDir, "generated")

	// 1. 直接验证 PruneSubdir 保留最新文件并阻止越权路径
	for i := 0; i < 6; i++ {
		p := filepath.Join(inboxDir, fmt.Sprintf("old_%02d.png", i))
		if err := os.WriteFile(p, pngBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		mod := time.Now().Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, mod, mod)
	}
	store.PruneSubdir("inbox", 3)
	entries, _ := os.ReadDir(inboxDir)
	if len(entries) != 3 {
		t.Fatalf("期望 PruneSubdir(\"inbox\", 3) 保留 3 份，实际 %d", len(entries))
	}
	for _, want := range []string{"old_03.png", "old_04.png", "old_05.png"} {
		if _, err := os.Stat(filepath.Join(inboxDir, want)); err != nil {
			t.Fatalf("期望保留较新文件 %s: %v", want, err)
		}
	}
	// 越权路径不应产生副作用
	store.PruneSubdir("../media", 1)

	// 2. 验证超过 200 份时 SaveInboxFromDataURL 与 SaveGeneratedImageBytes 自动裁剪至 200
	for i := 0; i < 205; i++ {
		p := filepath.Join(inboxDir, fmt.Sprintf("seed_in_%03d.png", i))
		_ = os.WriteFile(p, pngBytes, 0o644)
		gp := filepath.Join(generatedDir, fmt.Sprintf("seed_gen_%03d.png", i))
		_ = os.WriteFile(gp, pngBytes, 0o644)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	if _, err := store.SaveInboxFromDataURL(dataURL, "latest.png", ""); err != nil {
		t.Fatalf("SaveInboxFromDataURL 失败: %v", err)
	}
	if _, _, _, _, err := store.SaveGeneratedImageBytes(pngBytes, "image/png", "latest_gen.png"); err != nil {
		t.Fatalf("SaveGeneratedImageBytes 失败: %v", err)
	}

	inboxEntries, _ := os.ReadDir(inboxDir)
	genEntries, _ := os.ReadDir(generatedDir)
	if len(inboxEntries) != 200 {
		t.Fatalf("期望 inbox 自动裁剪后剩余 200 份，实际 %d", len(inboxEntries))
	}
	if len(genEntries) != 200 {
		t.Fatalf("期望 generated 自动裁剪后剩余 200 份，实际 %d", len(genEntries))
	}
}

func TestSecuritySSRFNonImageAndSymlinkBlocked(t *testing.T) {
	mediaDir := filepath.Join(t.TempDir(), "media")
	sandboxDir := filepath.Join(t.TempDir(), "sandbox")
	store, err := NewStore(mediaDir)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	// 1. 默认配置下必须拦截回环地址与内网 IP（SSRF 防护）
	pngBytes := makeTinyPNGBytes(t, 8, 8, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/text" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte(`{"secret":"not-an-image"}`))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	if _, err := store.SaveInboxFromURL(context.Background(), srv.URL+"/img.png", "ssrf.png", sandboxDir); err == nil {
		t.Fatal("默认配置应拦截指向 127.0.0.1 的入站下载 URL")
	}
	if _, err := store.SaveInboxFromURL(context.Background(), "http://169.254.169.254/latest/meta-data/", "meta.png", sandboxDir); err == nil {
		t.Fatal("默认配置应拦截云元数据链路本地地址")
	}

	// 2. 即使放行内网测试服务端，也必须拦截伪装为 image/png 的非图片内容
	storeAllow, err := NewStore(mediaDir)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	storeAllow.SetAllowPrivateURLs(true)
	if _, err := storeAllow.SaveInboxFromURL(context.Background(), srv.URL+"/text", "fake.png", sandboxDir); err == nil {
		t.Fatal("伪装 Content-Type 的非图片响应应被魔数校验拦截")
	}
	fakeDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("<svg><script>alert(1)</script></svg>"))
	if _, err := store.SaveInboxFromDataURL(fakeDataURL, "evil.png", sandboxDir); err == nil {
		t.Fatal("非图片 DataURL 应被拦截")
	}
	if _, err := store.AddStickerFromDataURL("恶意贴纸", nil, fakeDataURL, "evil.png"); err == nil {
		t.Fatal("非图片表情包上传应被拦截")
	}

	// 3. 符号链接指向媒体目录外部文件时，ResolveMediaURLToLocalPath 必须拒绝
	outsideFile := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(mediaDir, "inbox", "escape.png")
	if err := os.Symlink(outsideFile, symlinkPath); err == nil {
		if _, err := store.ResolveMediaURLToLocalPath("/media/inbox/escape.png"); err == nil {
			t.Fatal("指向媒体目录外的符号链接应被拦截")
		}
	}
}
