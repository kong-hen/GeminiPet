package qq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAPIBaseSelection(t *testing.T) {
	prod := NewClient(ClientConfig{AppID: "a", AppSecret: "b", Sandbox: false})
	if prod.apiBaseURL() != ProdAPIBase {
		t.Fatalf("生产模式域名错误: %s", prod.apiBaseURL())
	}
	sb := NewClient(ClientConfig{AppID: "a", AppSecret: "b", Sandbox: true})
	if sb.apiBaseURL() != SandboxAPIBase {
		t.Fatalf("沙箱模式域名错误: %s", sb.apiBaseURL())
	}
}

func TestTokenAcquisitionAndRenewal(t *testing.T) {
	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := tokenCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			// 测试字符串形式 expires_in
			_, _ = w.Write([]byte(`{"access_token":"tok-1","expires_in":"7200"}`))
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"tok-2","expires_in":7200}`))
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cli := NewClient(ClientConfig{
		AppID:     "app-1",
		AppSecret: "sec-1",
		TokenURL:  srv.URL,
	})
	cli.nowFn = func() time.Time { return now }

	t1, err := cli.GetAccessToken(context.Background())
	if err != nil || t1 != "tok-1" {
		t.Fatalf("首次获取 Token 失败: tok=%q err=%v", t1, err)
	}
	// 缓存命中
	t1Cached, err := cli.GetAccessToken(context.Background())
	if err != nil || t1Cached != "tok-1" || tokenCalls.Load() != 1 {
		t.Fatalf("预期命中 Token 缓存: tok=%q calls=%d err=%v", t1Cached, tokenCalls.Load(), err)
	}
	// 时间推进至过期前 30 秒，应触发续期
	now = now.Add(7170 * time.Second)
	t2, err := cli.GetAccessToken(context.Background())
	if err != nil || t2 != "tok-2" || tokenCalls.Load() != 2 {
		t.Fatalf("预期自动续期获取 tok-2: tok=%q calls=%d err=%v", t2, tokenCalls.Load(), err)
	}
}

func TestPassiveWindowAndMsgSeq(t *testing.T) {
	now := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	cli := NewClient(ClientConfig{})
	cli.nowFn = func() time.Time { return now }

	cli.RecordPassiveMsg("c2c:u1", "msg-100", now)
	if !cli.HasPassiveWindow("c2c:u1") {
		t.Fatal("刚记录的被动窗口应有效")
	}

	if s1, s2 := cli.NextMsgSeq("msg-100"), cli.NextMsgSeq("msg-100"); s1 != 1 || s2 != 2 {
		t.Fatalf("NextMsgSeq 递增异常: %d, %d", s1, s2)
	}

	now = now.Add(56 * time.Minute)
	if cli.HasPassiveWindow("c2c:u1") {
		t.Fatal("超过 55 分钟后被动窗口应过期")
	}
}

func TestPairingCodeOneTimeAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	cli := NewClient(ClientConfig{})
	cli.nowFn = func() time.Time { return now }

	ps := cli.CreatePairCode()
	if len(ps.Code) != 6 || ps.Paired {
		t.Fatalf("生成的配对状态异常: %+v", ps)
	}

	// 非配对消息
	isCmd, ok, _ := cli.TryConsumePairCode("你好呀", "u1")
	if isCmd || ok {
		t.Fatal("普通消息不应被识别为配对指令")
	}

	// 错误配对码
	isCmd, ok, reason := cli.TryConsumePairCode("pair 000000", "u1")
	if !isCmd || (ok && ps.Code != "000000") {
		t.Fatalf("错误配对码预期失败: isCmd=%v ok=%v reason=%s", isCmd, ok, reason)
	}

	// 正确配对码一次消费
	isCmd, ok, reason = cli.TryConsumePairCode("  pair "+ps.Code+" ", "owner-xyz")
	if !isCmd || !ok || reason != "" {
		t.Fatalf("正确配对码应成功认主: isCmd=%v ok=%v reason=%s", isCmd, ok, reason)
	}
	if cur := cli.GetPairingStatus(); !cur.Paired || cur.OwnerOpenID != "owner-xyz" || cur.Code != "" {
		t.Fatalf("配对后状态异常: %+v", cur)
	}

	// 重复使用同一个配对码应失败
	isCmd, ok, _ = cli.TryConsumePairCode("pair "+ps.Code, "other-user")
	if !isCmd || ok {
		t.Fatal("一次性配对码不可重复使用")
	}

	// 过期校验
	ps2 := cli.CreatePairCode()
	now = now.Add(11 * time.Minute)
	isCmd, ok, reason = cli.TryConsumePairCode("pair "+ps2.Code, "u2")
	if !isCmd || ok || !strings.Contains(reason, "过期") {
		t.Fatalf("过期配对码预期被拒绝: isCmd=%v ok=%v reason=%s", isCmd, ok, reason)
	}
}

func TestWebSocketHandshakeHeartbeatDispatchPairResumeAndSend(t *testing.T) {
	var (
		mu              sync.Mutex
		gotIdentify     bool
		gotIntents      int
		gotToken        string
		gotHeartbeat    atomic.Int32
		gotResume       atomic.Bool
		sentRequests    []map[string]any
		sentPaths       []string
		wsConnNum       atomic.Int32
		inboundMessages []InboundMessage
		pairedOwnerCh   = make(chan string, 2)
		inboundCh       = make(chan InboundMessage, 4)
		resumedCh       = make(chan struct{}, 1)
	)

	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"qq-tok-live","expires_in":7200}`))

		case r.URL.Path == "/gateway":
			if r.Header.Get("Authorization") != "QQBot qq-tok-live" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"url": wsURL})

		case r.URL.Path == "/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()

			var connWriteMu sync.Mutex
			safeWrite := func(v any) error {
				connWriteMu.Lock()
				defer connWriteMu.Unlock()
				return conn.WriteJSON(v)
			}

			connIdx := wsConnNum.Add(1)
			// 1. 发送 OP 10 Hello (80ms 心跳周期)
			_ = safeWrite(map[string]any{
				"op": 10,
				"d":  map[string]any{"heartbeat_interval": 80},
			})

			// 2. 读取 OP 2 Identify 或 OP 6 Resume
			var first map[string]any
			if err := conn.ReadJSON(&first); err != nil {
				return
			}
			op := int(first["op"].(float64))
			dMap, _ := first["d"].(map[string]any)

			if connIdx == 1 && op == 2 {
				mu.Lock()
				gotIdentify = true
				if v, ok := dMap["intents"].(float64); ok {
					gotIntents = int(v)
				}
				if tok, ok := dMap["token"].(string); ok {
					gotToken = tok
				}
				mu.Unlock()

				// 发送 OP 0 READY
				_ = safeWrite(map[string]any{
					"op": 0,
					"s":  1,
					"t":  "READY",
					"d": map[string]any{
						"session_id": "sess-999",
						"user": map[string]any{
							"id":       "bot-001",
							"username": "星汐测试Bot",
						},
					},
				})

				// 等待至少一次客户端 OP 1 心跳并回复 OP 11 ACK
				for {
					var frame map[string]any
					if err := conn.ReadJSON(&frame); err != nil {
						return
					}
					if int(frame["op"].(float64)) == 1 {
						gotHeartbeat.Add(1)
						_ = safeWrite(map[string]any{"op": 11})
						break
					}
				}

				// 推送群聊 @机器人 消息（含前缀清理）
				_ = safeWrite(map[string]any{
					"op": 0,
					"s":  2,
					"t":  "GROUP_AT_MESSAGE_CREATE",
					"d": map[string]any{
						"id":           "grp-msg-1",
						"content":      " <@!bot-001>  今晚吃什么 ",
						"timestamp":    "2026-12-01T20:10:00+08:00",
						"group_openid": "group-alpha",
						"author": map[string]any{
							"member_openid": "member-77",
							"username":      "路人甲",
						},
					},
				})

				// 推送 C2C pair 配对消息（由测试预先生成的配对码触发）
				time.Sleep(40 * time.Millisecond)
				// 同时读取可能继续发来的心跳，避免阻塞
				go func() {
					for {
						var f map[string]any
						if err := conn.ReadJSON(&f); err != nil {
							return
						}
						if int(f["op"].(float64)) == 1 {
							gotHeartbeat.Add(1)
							_ = safeWrite(map[string]any{"op": 11})
						}
					}
				}()

				// 通知客户端下发 OP 7 Reconnect 验证 OP 6 Resume
				time.Sleep(150 * time.Millisecond)
				_ = safeWrite(map[string]any{"op": 7})
				time.Sleep(50 * time.Millisecond)
				return
			}

			if connIdx >= 2 && op == 6 {
				gotResume.Store(true)
				_ = safeWrite(map[string]any{
					"op": 0,
					"s":  3,
					"t":  "RESUMED",
					"d":  map[string]any{},
				})
				select {
				case resumedCh <- struct{}{}:
				default:
				}
				// 保持读取直到关闭并响应心跳
				for {
					var f map[string]any
					if err := conn.ReadJSON(&f); err != nil {
						return
					}
					if opVal, ok := f["op"].(float64); ok && int(opVal) == 1 {
						_ = safeWrite(map[string]any{"op": 11})
					}
				}
			}

		case strings.HasPrefix(r.URL.Path, "/v2/"):
			if r.Header.Get("Authorization") != "QQBot qq-tok-live" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			sentPaths = append(sentPaths, r.URL.Path)
			sentRequests = append(sentRequests, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"sent-1","timestamp":"2026-12-01T20:10:01Z"}`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := NewClient(ClientConfig{
		AppID:      "app-live",
		AppSecret:  "sec-live",
		TokenURL:   srv.URL + "/token",
		APIBaseURL: srv.URL,
		OnMessage: func(m InboundMessage) {
			mu.Lock()
			inboundMessages = append(inboundMessages, m)
			mu.Unlock()
			inboundCh <- m
		},
		OnPaired: func(owner string) {
			pairedOwnerCh <- owner
		},
	})

	if err := cli.Connect(context.Background()); err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}
	defer func() { _ = cli.Disconnect() }()

	st := cli.Status()
	if st.State != StateConnected || st.BotID != "bot-001" {
		t.Fatalf("READY 后状态异常: %+v", st)
	}

	mu.Lock()
	if !gotIdentify || gotIntents != IntentGroupAndC2CEvent || gotToken != "QQBot qq-tok-live" {
		mu.Unlock()
		t.Fatalf("OP 2 Identify 参数错误: identify=%v intents=%d token=%q", gotIdentify, gotIntents, gotToken)
	}
	mu.Unlock()

	select {
	case m := <-inboundCh:
		if m.Scope != "group" || m.GroupOpenID != "group-alpha" || m.Text != "今晚吃什么" {
			t.Fatalf("群聊消息解析或 @ 前缀清理异常: %+v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待 GROUP_AT_MESSAGE_CREATE 超时")
	}

	if !cli.HasPassiveWindow("group:group-alpha") {
		t.Fatal("期望 group:group-alpha 被动窗口有效")
	}

	// 测试发 C2C 与群消息（两次同 msg_id 的 msg_seq 应递增为 1, 2）
	if err := cli.SendGroupMessage(context.Background(), "group-alpha", "吃溏心蛋拌面", "grp-msg-1"); err != nil {
		t.Fatalf("SendGroupMessage 失败: %v", err)
	}
	if err := cli.SendGroupMessage(context.Background(), "group-alpha", "你要不要一起", "grp-msg-1"); err != nil {
		t.Fatalf("第二次 SendGroupMessage 失败: %v", err)
	}
	if err := cli.SendC2CMessage(context.Background(), "user-99", "主动打招呼", ""); err != nil {
		t.Fatalf("主动 SendC2CMessage 失败: %v", err)
	}

	mu.Lock()
	if len(sentRequests) != 3 {
		mu.Unlock()
		t.Fatalf("预期收到 3 次发消息请求，实际 %d", len(sentRequests))
	}
	if sentPaths[0] != "/v2/groups/group-alpha/messages" || sentPaths[2] != "/v2/users/user-99/messages" {
		mu.Unlock()
		t.Fatalf("发消息接口路径错误: %+v", sentPaths)
	}
	if int(sentRequests[0]["msg_seq"].(float64)) != 1 || int(sentRequests[1]["msg_seq"].(float64)) != 2 {
		mu.Unlock()
		t.Fatalf("同一 passiveMsgID 多次回复的 msg_seq 未递增: %+v", sentRequests)
	}
	if _, hasMsgID := sentRequests[2]["msg_id"]; hasMsgID {
		mu.Unlock()
		t.Fatal("主动发消息不应携带 msg_id")
	}
	mu.Unlock()

	// 验证 OP 7 Reconnect 后自动发 OP 6 Resume 并进入 RESUMED
	select {
	case <-resumedCh:
	case <-time.After(5 * time.Second):
		t.Fatal("等待 OP 6 Resume -> RESUMED 超时")
	}
	if !gotResume.Load() {
		t.Fatal("预期重连后发送了 OP 6 Resume")
	}
	if gotHeartbeat.Load() == 0 {
		t.Fatal("预期发送过至少一次 OP 1 心跳")
	}

	// 验证 C2C_MESSAGE_CREATE 中的 pair <CODE> 入站认主逻辑
	ps := cli.CreatePairCode()
	pairPayload, _ := json.Marshal(map[string]any{
		"id":        "c2c-pair-1",
		"content":   "pair " + ps.Code,
		"timestamp": "2026-12-01T20:11:00+08:00",
		"author": map[string]any{
			"user_openid": "master-openid-88",
			"username":    "主人",
		},
	})
	cli.handleDispatch("C2C_MESSAGE_CREATE", pairPayload)

	select {
	case owner := <-pairedOwnerCh:
		if owner != "master-openid-88" {
			t.Fatalf("认主回调 OpenID 异常: %s", owner)
		}
	case <-time.After(time.Second):
		t.Fatal("等待 OnPaired 回调超时")
	}
	if !cli.HasPassiveWindow("c2c:master-openid-88") {
		t.Fatal("配对后应已记录 C2C 被动窗口以便回复认主成功")
	}
}

func TestNormalizeTimestampUTCOnInboundDispatch(t *testing.T) {
	received := make(chan InboundMessage, 2)
	cli := NewClient(ClientConfig{
		OnMessage: func(m InboundMessage) {
			received <- m
		},
	})

	c2cPayload, _ := json.Marshal(map[string]any{
		"id":        "c2c-tz-1",
		"content":   "你在干嘛呀",
		"timestamp": "2026-12-01T21:43:43+08:00",
		"author": map[string]any{
			"user_openid": "u-tz-1",
			"username":    "KongHen02",
		},
	})
	cli.handleDispatch("C2C_MESSAGE_CREATE", c2cPayload)

	groupPayload, _ := json.Marshal(map[string]any{
		"id":           "grp-tz-1",
		"content":      "<@!bot1> 晚上好",
		"timestamp":    "2026-12-01T21:44:19.25+08:00",
		"group_openid": "g-tz-1",
		"author": map[string]any{
			"member_openid": "m-tz-1",
			"username":      "阿辰",
		},
	})
	cli.handleDispatch("GROUP_AT_MESSAGE_CREATE", groupPayload)

	msg1 := <-received
	if msg1.Timestamp != "2026-12-01T13:43:43Z" {
		t.Fatalf("C2C +08:00 时间戳未转为 UTC，实际 %q", msg1.Timestamp)
	}
	msg2 := <-received
	if msg2.Timestamp != "2026-12-01T13:44:19.25Z" {
		t.Fatalf("群聊 +08:00 时间戳未转为 UTC，实际 %q", msg2.Timestamp)
	}
}

func TestInboundAttachmentsAndMediaUploadSend(t *testing.T) {
	received := make(chan InboundMessage, 1)
	var (
		mu          sync.Mutex
		uploadPaths []string
		uploadReqs  []map[string]any
		msgPaths    []string
		msgReqs     []map[string]any
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"qq-media-tok","expires_in":7200}`))
		case strings.HasSuffix(r.URL.Path, "/files"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			uploadPaths = append(uploadPaths, r.URL.Path)
			uploadReqs = append(uploadReqs, body)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"file_uuid":"uuid-1","file_info":"fi_encoded_123","ttl":3600}`))
		case strings.HasSuffix(r.URL.Path, "/messages"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			msgPaths = append(msgPaths, r.URL.Path)
			msgReqs = append(msgReqs, body)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"sent-img-1","timestamp":"2026-12-01T14:00:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := NewClient(ClientConfig{
		AppID:      "app-media",
		AppSecret:  "sec-media",
		TokenURL:   srv.URL + "/token",
		APIBaseURL: srv.URL,
		OnMessage: func(m InboundMessage) {
			received <- m
		},
	})

	payload, _ := json.Marshal(map[string]any{
		"id":        "c2c-img-in-1",
		"content":   "",
		"timestamp": "2026-12-01T22:00:00+08:00",
		"attachments": []map[string]any{
			{
				"content_type": "image/png",
				"filename":     "photo.png",
				"url":          "//multimedia.nt.qq.com.cn/download?appid=1",
				"width":        800,
				"height":       600,
			},
		},
		"author": map[string]any{
			"user_openid": "u-img-1",
			"username":    "主人",
		},
	})
	cli.handleDispatch("C2C_MESSAGE_CREATE", payload)

	inMsg := <-received
	if len(inMsg.Attachments) != 1 || inMsg.Attachments[0].URL != "https://multimedia.nt.qq.com.cn/download?appid=1" {
		t.Fatalf("入站图片附件解析或协议补全失败: %+v", inMsg.Attachments)
	}

	rawImg := []byte{0x89, 0x50, 0x4E, 0x47, 1, 2, 3, 4}
	if err := cli.SendC2CImage(context.Background(), "u-img-1", "sticker.png", rawImg, "", "c2c-img-in-1"); err != nil {
		t.Fatalf("SendC2CImage 失败: %v", err)
	}
	if err := cli.SendGroupImage(context.Background(), "g-img-1", "draw.png", rawImg, "画好了", "grp-msg-9"); err != nil {
		t.Fatalf("SendGroupImage 失败: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(uploadPaths) != 2 || uploadPaths[0] != "/v2/users/u-img-1/files" || uploadPaths[1] != "/v2/groups/g-img-1/files" {
		t.Fatalf("富媒体上传路径错误: %+v", uploadPaths)
	}
	if int(uploadReqs[0]["file_type"].(float64)) != 1 || uploadReqs[0]["file_data"] != base64.StdEncoding.EncodeToString(rawImg) {
		t.Fatalf("Base64 上传参数错误: %+v", uploadReqs[0])
	}
	if int(msgReqs[0]["msg_type"].(float64)) != 7 || msgReqs[0]["media"].(map[string]any)["file_info"] != "fi_encoded_123" {
		t.Fatalf("msg_type=7 媒体发送体错误: %+v", msgReqs[0])
	}
	if int(msgReqs[0]["msg_seq"].(float64)) != 1 || int(msgReqs[1]["msg_seq"].(float64)) != 1 {
		t.Fatalf("被动回复 msg_seq 异常: %+v", msgReqs)
	}
}

func TestGetAccessTokenConcurrentWithWriteLock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok-concurrent","expires_in":7200}`))
	}))
	defer srv.Close()

	cli := NewClient(ClientConfig{
		AppID:      "app-lock",
		AppSecret:  "sec-lock",
		TokenURL:   srv.URL + "/token",
		APIBaseURL: srv.URL,
	})

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				tok, err := cli.GetAccessToken(context.Background())
				if err != nil || tok != "tok-concurrent" {
					t.Errorf("GetAccessToken 异常: tok=%q err=%v", tok, err)
					return
				}
			}
		}()
	}
	for g := 0; g < 3; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				cli.recordEventTimestamp("2026-12-01T15:00:00Z")
				cli.UpdateConfig(ClientConfig{
					AppID:     "app-lock",
					AppSecret: "sec-lock",
					TokenURL:  srv.URL + "/token",
				})
			}
		}()
	}
	wg.Wait()
}

func TestConnectConcurrentNoDuplicateSession(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var wsHandshakes atomic.Int32

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-dup","expires_in":7200}`))
		case "/gateway":
			time.Sleep(25 * time.Millisecond)
			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
			_ = json.NewEncoder(w).Encode(map[string]string{"url": wsURL})
		case "/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			wsHandshakes.Add(1)
			_ = conn.WriteJSON(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 120}})
			var first map[string]any
			if err := conn.ReadJSON(&first); err != nil {
				return
			}
			_ = conn.WriteJSON(map[string]any{
				"op": 0,
				"s":  1,
				"t":  "READY",
				"d":  map[string]any{"session_id": "s-dup", "user": map[string]any{"id": "b1", "username": "bot"}},
			})
			for {
				var f map[string]any
				if err := conn.ReadJSON(&f); err != nil {
					return
				}
				if opVal, ok := f["op"].(float64); ok && int(opVal) == 1 {
					_ = conn.WriteJSON(map[string]any{"op": 11})
				}
			}
		}
	}))
	defer srv.Close()

	cli := NewClient(ClientConfig{
		AppID:      "app-dup",
		AppSecret:  "sec-dup",
		TokenURL:   srv.URL + "/token",
		APIBaseURL: srv.URL,
	})
	defer func() { _ = cli.Disconnect() }()

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := cli.Connect(context.Background()); err != nil {
				t.Errorf("并发 Connect 失败: %v", err)
			}
		}()
	}
	wg.Wait()

	if wsHandshakes.Load() != 1 {
		t.Fatalf("期望并发 Connect 只建立 1 条 WebSocket 连接，实际握手 %d 次", wsHandshakes.Load())
	}
}

func TestHeartbeatFailureTriggersReconnect(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var wsConnCount atomic.Int32
	reconnectedCh := make(chan struct{}, 2)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-hb","expires_in":7200}`))
		case "/gateway":
			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
			_ = json.NewEncoder(w).Encode(map[string]string{"url": wsURL})
		case "/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			idx := wsConnCount.Add(1)
			_ = conn.WriteJSON(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 50}})
			var first map[string]any
			if err := conn.ReadJSON(&first); err != nil {
				return
			}
			if idx == 1 {
				_ = conn.WriteJSON(map[string]any{
					"op": 0,
					"s":  1,
					"t":  "READY",
					"d":  map[string]any{"session_id": "s-hb", "user": map[string]any{"id": "b-hb", "username": "bot"}},
				})
				// 故意只读取不回复 OP 11，等待客户端连续 4 次无 ACK 主动断开并触发重连
				for {
					var f map[string]any
					if err := conn.ReadJSON(&f); err != nil {
						return
					}
				}
			}
			_ = conn.WriteJSON(map[string]any{"op": 0, "s": 2, "t": "RESUMED", "d": map[string]any{}})
			select {
			case reconnectedCh <- struct{}{}:
			default:
			}
			for {
				var f map[string]any
				if err := conn.ReadJSON(&f); err != nil {
					return
				}
				if opVal, ok := f["op"].(float64); ok && int(opVal) == 1 {
					_ = conn.WriteJSON(map[string]any{"op": 11})
				}
			}
		}
	}))
	defer srv.Close()

	cli := NewClient(ClientConfig{
		AppID:      "app-hb",
		AppSecret:  "sec-hb",
		TokenURL:   srv.URL + "/token",
		APIBaseURL: srv.URL,
	})
	defer func() { _ = cli.Disconnect() }()

	if err := cli.Connect(context.Background()); err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}

	select {
	case <-reconnectedCh:
	case <-time.After(4 * time.Second):
		t.Fatalf("连续无心跳 ACK 后未在预期时间内重连 (wsConnCount=%d)", wsConnCount.Load())
	}
	if wsConnCount.Load() < 2 {
		t.Fatalf("预期至少建立第 2 条重连会话，实际 %d", wsConnCount.Load())
	}
}

func TestPairCodeBruteForceLimitAndClearOwner(t *testing.T) {
	var msgCalls atomic.Int32
	cli := NewClient(ClientConfig{
		OwnerOpenID: "owner-init",
		OnMessage: func(InboundMessage) {
			msgCalls.Add(1)
		},
	})

	// 1. 验证 UpdateConfig 允许清空 OwnerOpenID
	cli.UpdateConfig(ClientConfig{OwnerOpenID: ""})
	if st := cli.GetPairingStatus(); st.Paired || st.OwnerOpenID != "" {
		t.Fatalf("UpdateConfig 传空 OwnerOpenID 应清空旧绑定: %+v", st)
	}

	// 2. 生成配对码后连续输错 5 次，第 5 次作废；且任何错误 pair 均不触发 OnMessage
	ps := cli.CreatePairCode()
	wrongCode := "AAAAAA"
	if ps.Code == wrongCode {
		wrongCode = "BBBBBB"
	}
	for i := 1; i <= 5; i++ {
		payload, _ := json.Marshal(map[string]any{
			"id":      "p-err",
			"content": "pair " + wrongCode,
			"author":  map[string]any{"user_openid": "attacker"},
		})
		cli.handleDispatch("C2C_MESSAGE_CREATE", payload)
	}
	if msgCalls.Load() != 0 {
		t.Fatalf("错误的 pair 指令不应透传为普通聊天消息: calls=%d", msgCalls.Load())
	}
	// 此时即使输入正确配对码也必须失败
	isCmd, ok, _ := cli.TryConsumePairCode("pair "+ps.Code, "real-owner")
	if !isCmd || ok {
		t.Fatalf("连续 5 次错误后原配对码应已被作废: isCmd=%v ok=%v", isCmd, ok)
	}
}

func TestGetAccessTokenConcurrentSingleFlightAndIdentifyOS(t *testing.T) {
	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenCalls.Add(1)
		time.Sleep(30 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok-single","expires_in":7200}`))
	}))
	defer srv.Close()

	var nowMu sync.Mutex
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cli := NewClient(ClientConfig{
		AppID:     "app-sync",
		AppSecret: "sec-sync",
		TokenURL:  srv.URL,
	})
	cli.nowFn = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := cli.GetAccessToken(context.Background())
			if err != nil {
				errs <- err
				return
			}
			if tok != "tok-single" {
				errs <- context.DeadlineExceeded
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发 GetAccessToken 出错: %v", err)
	}
	if calls := tokenCalls.Load(); calls != 1 {
		t.Fatalf("双检锁应防止并发惊群，预期仅请求 1 次 Token 接口，实际 %d 次", calls)
	}

	// 验证 Identify 握手中的 $os 字段与 runtime.GOOS 一致
	gotOSCh := make(chan string, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var wsSrv *httptest.Server
	wsSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-ws","expires_in":7200}`))
		case "/gateway":
			wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/ws"
			_ = json.NewEncoder(w).Encode(map[string]string{"url": wsURL})
		case "/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.WriteJSON(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 100}})
			var identify map[string]any
			if err := conn.ReadJSON(&identify); err == nil {
				if d, ok := identify["d"].(map[string]any); ok {
					if props, ok := d["properties"].(map[string]any); ok {
						if osName, ok := props["$os"].(string); ok {
							select {
							case gotOSCh <- osName:
							default:
							}
						}
					}
				}
			}
			_ = conn.WriteJSON(map[string]any{
				"op": 0,
				"s":  1,
				"t":  "READY",
				"d":  map[string]any{"session_id": "s-os", "user": map[string]any{"id": "b1", "username": "bot"}},
			})
			for {
				var msg map[string]any
				if err := conn.ReadJSON(&msg); err != nil {
					return
				}
			}
		}
	}))
	defer wsSrv.Close()

	wsCli := NewClient(ClientConfig{
		AppID:      "app-os",
		AppSecret:  "sec-os",
		TokenURL:   wsSrv.URL + "/token",
		APIBaseURL: wsSrv.URL,
	})
	defer func() { _ = wsCli.Disconnect() }()

	if err := wsCli.Connect(context.Background()); err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}
	select {
	case gotOS := <-gotOSCh:
		if gotOS != runtime.GOOS {
			t.Fatalf("Identify $os 应为 %q，实际 %q", runtime.GOOS, gotOS)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("超时未收到 Identify 握手")
	}
}
