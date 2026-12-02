package qq

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"geminipet/internal/fsutil"
	"github.com/gorilla/websocket"
)

const (
	// TokenEndpoint 为 QQ 官方机器人获取 AppAccessToken 的统一接口（生产与沙箱共用）。
	TokenEndpoint = "https://bots.qq.com/app/getAppAccessToken"
	// ProdAPIBase 为 QQ 官方机器人生产环境 API 主机。
	ProdAPIBase = "https://api.sgroup.qq.com"
	// SandboxAPIBase 为 QQ 官方机器人沙箱环境 API 主机。
	SandboxAPIBase = "https://sandbox.api.sgroup.qq.com"

	// IntentGroupAndC2CEvent 订阅群聊 @ 与私聊 C2C 事件 (1 << 25)。
	IntentGroupAndC2CEvent = 1 << 25

	// PassiveWindowTTL 为本地保守跟踪的被动回复窗口时长（官方 60 分钟，本地按 55 分钟）。
	PassiveWindowTTL = 55 * time.Minute
	// PairCodeTTL 为一次性配对码有效期。
	PairCodeTTL = 10 * time.Minute
)

const (
	StateDisconnected = "disconnected"
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateReconnecting = "reconnecting"
	StateError        = "error"
)

// ConnectionStatus 描述 QQ 机器人长连接的当前状态。
type ConnectionStatus struct {
	State          string `json:"state"`
	BotID          string `json:"botId"`
	BotUsername    string `json:"botUsername"`
	Error          string `json:"error"`
	LastEventAt    string `json:"lastEventAt"`
	ReconnectCount int    `json:"reconnectCount"`
}

// PairingStatus 描述一次性认主配对码与绑定状态。
type PairingStatus struct {
	Code        string `json:"code"`
	ExpiresAt   string `json:"expiresAt"`
	OwnerOpenID string `json:"ownerOpenId"`
	Paired      bool   `json:"paired"`
}

// InboundAttachment 描述 QQ 入站事件携带的图片或媒体附件。
type InboundAttachment struct {
	ContentType string `json:"content_type"`
	Filename    string `json:"filename"`
	URL         string `json:"url"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Size        int64  `json:"size"`
}

// InboundMessage 描述标准化后的 QQ 入站消息。
type InboundMessage struct {
	Scope       string              `json:"scope"`
	OpenID      string              `json:"openId"`
	GroupOpenID string              `json:"groupOpenId"`
	SenderName  string              `json:"senderName"`
	MsgID       string              `json:"msgId"`
	Text        string              `json:"text"`
	Attachments []InboundAttachment `json:"attachments,omitempty"`
	Timestamp   string              `json:"timestamp"`
}

// ClientConfig 定义 QQ 客户端构造与运行时配置。
type ClientConfig struct {
	AppID       string
	AppSecret   string
	Sandbox     bool
	OwnerOpenID string

	// 可选自定义端点（供本地测试或代理覆盖）
	TokenURL   string
	APIBaseURL string

	HTTPClient *http.Client
	Dialer     *websocket.Dialer

	OnMessage func(InboundMessage)
	OnStatus  func(ConnectionStatus)
	OnPaired  func(ownerOpenID string)
	OnLog     func(level, msg string)
}

type passiveEntry struct {
	msgID string
	at    time.Time
}

type msgSeqEntry struct {
	seq       int
	updatedAt time.Time
}

// Client 为纯 Go 实现的 QQ 官方机器人协议客户端。
type Client struct {
	cfg ClientConfig

	httpClient *http.Client
	dialer     *websocket.Dialer

	mu     sync.RWMutex
	status ConnectionStatus

	// Token 缓存与并发刷新互斥锁
	tokenMu     sync.Mutex
	accessToken string
	tokenExpiry time.Time

	// WebSocket 与会话恢复状态
	writeMu     sync.Mutex
	conn        *websocket.Conn
	sessionID   string
	lastSeq     int64
	hasSeq      bool
	stopCh        chan struct{}
	loopDoneCh    chan struct{}
	running       bool
	connecting    bool
	connectCancel context.CancelFunc
	readyNotify   chan struct{}

	// 被动回复窗口与 msg_seq 自增序列
	passiveMu      sync.Mutex
	passiveWindows map[string]passiveEntry
	msgSeqCounters map[string]msgSeqEntry

	// 一次性配对码状态
	pairMu             sync.Mutex
	pairCode           string
	pairExpiry         time.Time
	pairFailedAttempts int
	ownerOpenID        string

	// 支持测试注入当前时间
	nowFn func() time.Time
}

var atPrefixRegex = regexp.MustCompile(`^(\s*<@!?[^>]+>\s*)+`)

// NewClient 创建 QQ 官方机器人客户端实例。
func NewClient(cfg ClientConfig) *Client {
	httpCli := cfg.HTTPClient
	if httpCli == nil {
		httpCli = &http.Client{Timeout: 15 * time.Second}
	}
	dialer := cfg.Dialer
	if dialer == nil {
		dialer = &websocket.Dialer{
			HandshakeTimeout: 15 * time.Second,
		}
	}
	c := &Client{
		cfg:            cfg,
		httpClient:     httpCli,
		dialer:         dialer,
		status:         ConnectionStatus{State: StateDisconnected},
		passiveWindows: make(map[string]passiveEntry),
		msgSeqCounters: make(map[string]msgSeqEntry),
		ownerOpenID:    strings.TrimSpace(cfg.OwnerOpenID),
		nowFn:          time.Now,
	}
	return c
}

// UpdateConfig 更新机器人凭据与配置；若凭据变化会自动失效旧 Token。
func (c *Client) UpdateConfig(cfg ClientConfig) {
	c.mu.Lock()
	credsChanged := c.cfg.AppID != cfg.AppID || c.cfg.AppSecret != cfg.AppSecret || c.cfg.Sandbox != cfg.Sandbox
	if cfg.HTTPClient != nil {
		c.httpClient = cfg.HTTPClient
	}
	if cfg.Dialer != nil {
		c.dialer = cfg.Dialer
	}
	if cfg.OnMessage != nil {
		c.cfg.OnMessage = cfg.OnMessage
	}
	if cfg.OnStatus != nil {
		c.cfg.OnStatus = cfg.OnStatus
	}
	if cfg.OnPaired != nil {
		c.cfg.OnPaired = cfg.OnPaired
	}
	if cfg.OnLog != nil {
		c.cfg.OnLog = cfg.OnLog
	}
	c.cfg.AppID = cfg.AppID
	c.cfg.AppSecret = cfg.AppSecret
	c.cfg.Sandbox = cfg.Sandbox
	if cfg.TokenURL != "" {
		c.cfg.TokenURL = cfg.TokenURL
	}
	if cfg.APIBaseURL != "" {
		c.cfg.APIBaseURL = cfg.APIBaseURL
	}
	if credsChanged {
		c.accessToken = ""
		c.tokenExpiry = time.Time{}
	}
	c.mu.Unlock()

	c.SetOwnerOpenID(cfg.OwnerOpenID)
}

// Status 返回当前 QQ 连接状态快照。
func (c *Client) Status() ConnectionStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.status
}

func (c *Client) apiBaseURL() string {
	c.mu.RLock()
	custom := strings.TrimRight(strings.TrimSpace(c.cfg.APIBaseURL), "/")
	sandbox := c.cfg.Sandbox
	c.mu.RUnlock()

	if custom != "" {
		return custom
	}
	if sandbox {
		return SandboxAPIBase
	}
	return ProdAPIBase
}

func (c *Client) tokenURLLocked() string {
	custom := strings.TrimSpace(c.cfg.TokenURL)
	if custom != "" {
		return custom
	}
	return TokenEndpoint
}

func (c *Client) getHTTPClient() *http.Client {
	c.mu.RLock()
	cli := c.httpClient
	c.mu.RUnlock()
	return cli
}

func (c *Client) getDialer() *websocket.Dialer {
	c.mu.RLock()
	d := c.dialer
	c.mu.RUnlock()
	return d
}

// GetAccessToken 获取有效 AppAccessToken，若临近过期会自动续期（带双检锁防并发惊群）。
func (c *Client) GetAccessToken(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	c.mu.RLock()
	tok := c.accessToken
	exp := c.tokenExpiry
	appID := strings.TrimSpace(c.cfg.AppID)
	appSecret := strings.TrimSpace(c.cfg.AppSecret)
	c.mu.RUnlock()

	if appID == "" || appSecret == "" {
		return "", errors.New("未配置 QQ 机器人的 AppID 或 AppSecret")
	}
	if tok != "" && c.now().Add(60*time.Second).Before(exp) {
		return tok, nil
	}

	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()

	for attempt := 0; attempt < 2; attempt++ {
		c.mu.RLock()
		tok = c.accessToken
		exp = c.tokenExpiry
		appID = strings.TrimSpace(c.cfg.AppID)
		appSecret = strings.TrimSpace(c.cfg.AppSecret)
		tURL := c.tokenURLLocked()
		httpCli := c.httpClient
		c.mu.RUnlock()

		if appID == "" || appSecret == "" {
			return "", errors.New("未配置 QQ 机器人的 AppID 或 AppSecret")
		}
		if tok != "" && c.now().Add(60*time.Second).Before(exp) {
			return tok, nil
		}

		reqBody, err := json.Marshal(map[string]string{
			"appId":        appID,
			"clientSecret": appSecret,
		})
		if err != nil {
			return "", fmt.Errorf("编码获取 Token 请求失败: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tURL, bytes.NewReader(reqBody))
		if err != nil {
			return "", fmt.Errorf("创建获取 Token 请求失败: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := httpCli.Do(req)
		if err != nil {
			return "", fmt.Errorf("请求 QQ Token 接口失败: %w", err)
		}

		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			return "", fmt.Errorf("读取 QQ Token 响应失败: %w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("QQ Token 接口返回异常状态 %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
		}

		var parsed struct {
			AccessToken string          `json:"access_token"`
			ExpiresIn   json.RawMessage `json:"expires_in"`
			Code        int             `json:"code"`
			Message     string          `json:"message"`
		}
		if err := json.Unmarshal(rawBody, &parsed); err != nil {
			return "", fmt.Errorf("解析 QQ Token 响应 JSON 失败: %w", err)
		}
		if parsed.AccessToken == "" {
			return "", fmt.Errorf("QQ Token 接口未返回 access_token (code=%d, msg=%s)", parsed.Code, parsed.Message)
		}

		expiresSecs := parseFlexibleInt(parsed.ExpiresIn, 7200)
		if expiresSecs <= 0 {
			expiresSecs = 7200
		}

		c.mu.Lock()
		sameCreds := strings.TrimSpace(c.cfg.AppID) == appID && strings.TrimSpace(c.cfg.AppSecret) == appSecret
		if sameCreds {
			c.accessToken = parsed.AccessToken
			c.tokenExpiry = c.now().Add(time.Duration(expiresSecs) * time.Second)
		}
		c.mu.Unlock()

		if sameCreds {
			return parsed.AccessToken, nil
		}
	}

	return "", errors.New("QQ 凭据在刷新 Token 期间发生变更，请重试")
}

func parseFlexibleInt(raw json.RawMessage, fallback int) int {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return fallback
	}
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		trimmed = strings.Trim(trimmed, `"`)
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil {
		return fallback
	}
	return v
}

func (c *Client) fetchGatewayURL(ctx context.Context, token string) (string, error) {
	url := c.apiBaseURL() + "/gateway"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("构建 /gateway 请求失败: %w", err)
	}
	req.Header.Set("Authorization", "QQBot "+token)

	resp, err := c.getHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 /gateway 接口失败: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("读取 /gateway 响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("/gateway 接口返回状态 %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}

	var parsed struct {
		URL     string `json:"url"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", fmt.Errorf("解析 /gateway 响应 JSON 失败: %w", err)
	}
	if strings.TrimSpace(parsed.URL) == "" {
		return "", fmt.Errorf("/gateway 未返回有效 WebSocket URL: %s", parsed.Message)
	}
	return parsed.URL, nil
}

// Connect 获取 Token 与 Gateway 地址并建立长连接，启动心跳与断线重连循环。
func (c *Client) Connect(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	connCtx, connCancel := context.WithCancel(ctx)
	c.mu.Lock()
	if c.running || c.connecting {
		c.mu.Unlock()
		connCancel()
		return nil
	}
	c.connecting = true
	c.connectCancel = connCancel
	c.status.State = StateConnecting
	c.status.Error = ""
	c.mu.Unlock()
	c.emitStatus()

	clearConnecting := true
	defer func() {
		connCancel()
		if clearConnecting {
			c.mu.Lock()
			c.connecting = false
			c.connectCancel = nil
			c.mu.Unlock()
		}
	}()

	tok, err := c.GetAccessToken(connCtx)
	if err != nil {
		if !errors.Is(connCtx.Err(), context.Canceled) {
			c.setErrorState(err.Error())
		}
		return err
	}

	gwURL, err := c.fetchGatewayURL(connCtx, tok)
	if err != nil {
		if !errors.Is(connCtx.Err(), context.Canceled) {
			c.setErrorState(err.Error())
		}
		return err
	}

	conn, _, err := c.getDialer().DialContext(connCtx, gwURL, nil)
	if err != nil {
		errMsg := fmt.Sprintf("连接 QQ WebSocket 网关失败: %v", err)
		if !errors.Is(connCtx.Err(), context.Canceled) {
			c.setErrorState(errMsg)
		}
		return errors.New(errMsg)
	}

	stopCh := make(chan struct{})
	loopDone := make(chan struct{})
	readyNotify := make(chan struct{})

	c.mu.Lock()
	if !c.connecting || connCtx.Err() != nil {
		c.connecting = false
		c.connectCancel = nil
		c.mu.Unlock()
		_ = conn.Close()
		return context.Canceled
	}
	c.conn = conn
	c.stopCh = stopCh
	c.loopDoneCh = loopDone
	c.readyNotify = readyNotify
	c.running = true
	c.connecting = false
	c.connectCancel = nil
	c.mu.Unlock()
	clearConnecting = false

	go c.connectionLoop(conn, stopCh, loopDone)

	// 等待首个 READY/RESUMED 就绪事件（最多 5 秒，超时不阻塞返回连接中状态）
	select {
	case <-readyNotify:
	case <-connCtx.Done():
	case <-time.After(5 * time.Second):
	}
	return nil
}

// Disconnect 主动断开 WebSocket 长连接、取消进行中的握手并停止自动重连。
func (c *Client) Disconnect() error {
	c.mu.Lock()
	cancelConnect := c.connectCancel
	c.connectCancel = nil
	c.connecting = false
	if !c.running {
		c.status.State = StateDisconnected
		c.status.Error = ""
		c.mu.Unlock()
		if cancelConnect != nil {
			cancelConnect()
		}
		c.emitStatus()
		return nil
	}
	stopCh := c.stopCh
	loopDone := c.loopDoneCh
	conn := c.conn
	c.running = false
	c.conn = nil
	c.mu.Unlock()

	if cancelConnect != nil {
		cancelConnect()
	}
	if stopCh != nil {
		close(stopCh)
	}
	if conn != nil {
		c.writeMu.Lock()
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "client disconnect"))
		_ = conn.Close()
		c.writeMu.Unlock()
	}
	if loopDone != nil {
		select {
		case <-loopDone:
		case <-time.After(3 * time.Second):
		}
	}

	c.mu.Lock()
	c.status.State = StateDisconnected
	c.status.Error = ""
	c.mu.Unlock()
	c.emitStatus()
	return nil
}

func (c *Client) connectionLoop(initialConn *websocket.Conn, stopCh chan struct{}, loopDone chan struct{}) {
	defer close(loopDone)

	conn := initialConn
	backoff := time.Second

	for {
		if conn != nil {
			err := c.runSession(conn, stopCh)
			c.closeConn(conn)
			conn = nil

			select {
			case <-stopCh:
				return
			default:
			}

			if err != nil {
				c.log("warn", fmt.Sprintf("QQ WebSocket 会话断开，准备重连: %v", err))
			}
		}

		// 标记进入重连状态
		c.mu.Lock()
		c.status.State = StateReconnecting
		c.status.ReconnectCount++
		c.mu.Unlock()
		c.emitStatus()

		timer := time.NewTimer(backoff)
		select {
		case <-stopCh:
			timer.Stop()
			return
		case <-timer.C:
		}

		dialCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-dialCtx.Done():
			}
		}()
		tok, tErr := c.GetAccessToken(dialCtx)
		if tErr != nil {
			cancel()
			select {
			case <-stopCh:
				return
			default:
			}
			c.setErrorState(tErr.Error())
			backoff = nextBackoff(backoff)
			continue
		}
		gwURL, gErr := c.fetchGatewayURL(dialCtx, tok)
		if gErr != nil {
			cancel()
			select {
			case <-stopCh:
				return
			default:
			}
			c.setErrorState(gErr.Error())
			backoff = nextBackoff(backoff)
			continue
		}
		newConn, _, dErr := c.getDialer().DialContext(dialCtx, gwURL, nil)
		cancel()
		if dErr != nil {
			select {
			case <-stopCh:
				return
			default:
			}
			c.setErrorState(fmt.Sprintf("重连 QQ WebSocket 失败: %v", dErr))
			backoff = nextBackoff(backoff)
			continue
		}

		c.mu.Lock()
		stopped := !c.running
		if !stopped {
			select {
			case <-stopCh:
				stopped = true
			default:
			}
		}
		if stopped {
			c.mu.Unlock()
			_ = newConn.Close()
			return
		}
		c.conn = newConn
		c.mu.Unlock()
		conn = newConn
		backoff = time.Second
	}
}

func nextBackoff(cur time.Duration) time.Duration {
	nxt := cur * 2
	if nxt > 30*time.Second {
		return 30 * time.Second
	}
	return nxt
}

func (c *Client) closeConn(conn *websocket.Conn) {
	if conn == nil {
		return
	}
	c.writeMu.Lock()
	_ = conn.Close()
	c.writeMu.Unlock()
}

type gatewayPayload struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d,omitempty"`
	S  *int64          `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
}

func (c *Client) runSession(conn *websocket.Conn, stopCh chan struct{}) error {
	// 1. 读取首帧 OP 10 Hello 获取心跳周期
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, firstRaw, err := conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("读取 OP 10 Hello 失败: %w", err)
	}
	var hello gatewayPayload
	if err := json.Unmarshal(firstRaw, &hello); err != nil {
		return fmt.Errorf("解析 OP 10 Hello JSON 失败: %w", err)
	}
	if hello.Op != 10 {
		return fmt.Errorf("期望收到 OP 10 Hello，实际收到 op=%d", hello.Op)
	}
	var helloData struct {
		HeartbeatInterval int `json:"heartbeat_interval"`
	}
	if err := json.Unmarshal(hello.D, &helloData); err != nil || helloData.HeartbeatInterval <= 0 {
		helloData.HeartbeatInterval = 41250
	}

	// 2. 发送 OP 2 Identify 或 OP 6 Resume
	if err := c.sendIdentifyOrResume(conn, stopCh); err != nil {
		return err
	}

	// 3. 启动定时心跳协程与 ACK 超时监控
	hbInterval := time.Duration(helloData.HeartbeatInterval) * time.Millisecond
	if hbInterval < 50*time.Millisecond {
		hbInterval = 50 * time.Millisecond
	}
	readTimeout := hbInterval * 5
	if readTimeout < 5*time.Second {
		readTimeout = 5 * time.Second
	}

	var missedAck atomic.Int32
	hbStop := make(chan struct{})
	defer close(hbStop)
	go c.heartbeatLoop(conn, hbInterval, &missedAck, stopCh, hbStop)

	// 4. 循环读取下行事件
	for {
		select {
		case <-stopCh:
			return nil
		default:
		}

		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("读取 WebSocket 帧失败: %w", err)
		}

		var frame gatewayPayload
		if err := json.Unmarshal(raw, &frame); err != nil {
			c.log("warn", fmt.Sprintf("忽略无法解析的网关帧: %v", err))
			continue
		}

		if frame.S != nil {
			c.mu.Lock()
			c.lastSeq = *frame.S
			c.hasSeq = true
			c.mu.Unlock()
		}

		switch frame.Op {
		case 0: // Dispatch
			c.handleDispatch(frame.T, frame.D)
		case 1: // 服务端主动心跳探测
			_ = c.sendHeartbeat(conn)
		case 7: // Reconnect
			return errors.New("服务端下发 OP 7 Reconnect 指令")
		case 9: // Invalid Session
			var resumable bool
			_ = json.Unmarshal(frame.D, &resumable)
			if !resumable {
				c.mu.Lock()
				c.sessionID = ""
				c.hasSeq = false
				c.lastSeq = 0
				c.mu.Unlock()
			}
			return fmt.Errorf("服务端下发 OP 9 Invalid Session (resumable=%v)", resumable)
		case 11: // Heartbeat ACK
			missedAck.Store(0)
		}
	}
}

func (c *Client) sendIdentifyOrResume(conn *websocket.Conn, stopCh <-chan struct{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	go func() {
		select {
		case <-stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	tok, err := c.GetAccessToken(ctx)
	if err != nil {
		return err
	}

	c.mu.RLock()
	sessID := c.sessionID
	hasSeq := c.hasSeq
	seq := c.lastSeq
	c.mu.RUnlock()

	if sessID != "" && hasSeq {
		payload := map[string]any{
			"op": 6,
			"d": map[string]any{
				"token":      "QQBot " + tok,
				"session_id": sessID,
				"seq":        seq,
			},
		}
		c.log("info", fmt.Sprintf("发送 OP 6 Resume 恢复会话 (sessionId=%s, seq=%d)", sessID, seq))
		return c.writeJSON(conn, payload)
	}

	payload := map[string]any{
		"op": 2,
		"d": map[string]any{
			"token":   "QQBot " + tok,
			"intents": IntentGroupAndC2CEvent,
			"shard":   []int{0, 1},
			"properties": map[string]string{
				"$os":      runtime.GOOS,
				"$browser": "geminipet",
				"$device":  "geminipet",
			},
		},
	}
	c.log("info", "发送 OP 2 Identify 鉴权握手")
	return c.writeJSON(conn, payload)
}

func (c *Client) heartbeatLoop(conn *websocket.Conn, interval time.Duration, missedAck *atomic.Int32, stopCh, hbStop chan struct{}) {
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-hbStop:
			return
		case <-ticker.C:
			if err := c.sendHeartbeat(conn); err != nil {
				c.log("warn", fmt.Sprintf("发送 OP 1 心跳失败，主动断开触发重连: %v", err))
				c.closeConn(conn)
				return
			}
			if missedAck != nil && missedAck.Add(1) >= 4 {
				c.log("warn", "连续 4 次未收到 OP 11 心跳确认，主动断开触发重连")
				c.closeConn(conn)
				return
			}
		}
	}
}

func (c *Client) sendHeartbeat(conn *websocket.Conn) error {
	c.mu.RLock()
	var d any
	if c.hasSeq {
		d = c.lastSeq
	}
	c.mu.RUnlock()

	return c.writeJSON(conn, map[string]any{
		"op": 1,
		"d":  d,
	})
}

func (c *Client) writeJSON(conn *websocket.Conn, v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(v)
}

func (c *Client) handleDispatch(eventType string, rawData json.RawMessage) {
	now := c.now()
	nowISO := now.UTC().Format(time.RFC3339)

	switch eventType {
	case "READY":
		var ready struct {
			SessionID string `json:"session_id"`
			User      struct {
				ID       string `json:"id"`
				Username string `json:"username"`
			} `json:"user"`
		}
		if err := json.Unmarshal(rawData, &ready); err != nil {
			c.log("warn", fmt.Sprintf("解析 READY 事件失败: %v", err))
			return
		}
		c.mu.Lock()
		c.sessionID = ready.SessionID
		c.status.State = StateConnected
		c.status.BotID = ready.User.ID
		c.status.BotUsername = ready.User.Username
		c.status.Error = ""
		c.status.LastEventAt = nowISO
		readyNotify := c.readyNotify
		c.readyNotify = nil
		c.mu.Unlock()

		if readyNotify != nil {
			close(readyNotify)
		}
		c.emitStatus()
		c.log("info", fmt.Sprintf("QQ 机器人连接就绪 (%s / %s)", ready.User.Username, ready.User.ID))

	case "RESUMED":
		c.mu.Lock()
		c.status.State = StateConnected
		c.status.Error = ""
		c.status.LastEventAt = nowISO
		readyNotify := c.readyNotify
		c.readyNotify = nil
		c.mu.Unlock()

		if readyNotify != nil {
			close(readyNotify)
		}
		c.emitStatus()
		c.log("info", "QQ 机器人断点续传 RESUMED 成功")

	case "C2C_MESSAGE_CREATE":
		var msg struct {
			ID          string              `json:"id"`
			Content     string              `json:"content"`
			Timestamp   string              `json:"timestamp"`
			Attachments []InboundAttachment `json:"attachments"`
			Author      struct {
				ID          string `json:"id"`
				UserOpenID  string `json:"user_openid"`
				UnionOpenID string `json:"union_openid"`
				Username    string `json:"username"`
			} `json:"author"`
		}
		if err := json.Unmarshal(rawData, &msg); err != nil {
			c.log("warn", fmt.Sprintf("解析 C2C_MESSAGE_CREATE 失败: %v", err))
			return
		}
		openID := firstNonEmpty(msg.Author.UserOpenID, msg.Author.ID, msg.Author.UnionOpenID)
		if openID == "" {
			return
		}
		text := strings.TrimSpace(msg.Content)
		ts := fsutil.NormalizeTimestampUTC(msg.Timestamp, now)
		c.recordEventTimestamp(nowISO)

		// 记录私聊被动回复窗口
		if msg.ID != "" {
			c.RecordPassiveMsg("c2c:"+openID, msg.ID, c.now())
		}

		// 检查是否为一次性 pair <CODE> 认主指令（无论核销成功或失败均不再透传给普通对话）
		isPair, pairedOK, reason := c.TryConsumePairCode(text, openID)
		if isPair {
			if !pairedOK {
				c.log("warn", fmt.Sprintf("C2C 用户 %s 配对失败: %s", openID, reason))
			} else {
				c.log("info", fmt.Sprintf("C2C 用户 %s 认主配对成功", openID))
			}
			return
		}

		c.emitMessage(InboundMessage{
			Scope:       "c2c",
			OpenID:      openID,
			SenderName:  firstNonEmpty(msg.Author.Username, openID),
			MsgID:       msg.ID,
			Text:        text,
			Attachments: normalizeInboundAttachments(msg.Attachments),
			Timestamp:   ts,
		})

	case "GROUP_AT_MESSAGE_CREATE":
		var msg struct {
			ID          string              `json:"id"`
			Content     string              `json:"content"`
			Timestamp   string              `json:"timestamp"`
			GroupOpenID string              `json:"group_openid"`
			Attachments []InboundAttachment `json:"attachments"`
			Author      struct {
				ID           string `json:"id"`
				MemberOpenID string `json:"member_openid"`
				Username     string `json:"username"`
			} `json:"author"`
		}
		if err := json.Unmarshal(rawData, &msg); err != nil {
			c.log("warn", fmt.Sprintf("解析 GROUP_AT_MESSAGE_CREATE 失败: %v", err))
			return
		}
		groupID := strings.TrimSpace(msg.GroupOpenID)
		memberID := firstNonEmpty(msg.Author.MemberOpenID, msg.Author.ID)
		if groupID == "" {
			return
		}
		cleanedText := cleanGroupMention(msg.Content)
		ts := fsutil.NormalizeTimestampUTC(msg.Timestamp, now)
		c.recordEventTimestamp(nowISO)

		// 记录群聊被动回复窗口
		if msg.ID != "" {
			c.RecordPassiveMsg("group:"+groupID, msg.ID, c.now())
		}

		c.emitMessage(InboundMessage{
			Scope:       "group",
			OpenID:      memberID,
			GroupOpenID: groupID,
			SenderName:  firstNonEmpty(msg.Author.Username, memberID),
			MsgID:       msg.ID,
			Text:        cleanedText,
			Attachments: normalizeInboundAttachments(msg.Attachments),
			Timestamp:   ts,
		})
	}
}

func cleanGroupMention(content string) string {
	s := strings.TrimSpace(content)
	s = atPrefixRegex.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// RecordPassiveMsg 记录会话最近一次收到的被动 msg_id 及接收时间。
func (c *Client) RecordPassiveMsg(key, msgID string, at time.Time) {
	if strings.TrimSpace(key) == "" || strings.TrimSpace(msgID) == "" {
		return
	}
	if at.IsZero() {
		at = c.now()
	}
	c.passiveMu.Lock()
	c.passiveWindows[key] = passiveEntry{msgID: msgID, at: at}
	c.passiveMu.Unlock()
}

// HasPassiveWindow 判断指定会话键（如 "c2c:<openId>" 或 "group:<groupOpenId>"）是否处于 55 分钟被动回复窗口内。
func (c *Client) HasPassiveWindow(key string) bool {
	_, ok := c.GetPassiveMsgID(key)
	return ok
}

// GetPassiveMsgID 获取指定会话键在 55 分钟有效窗口内的最近 msg_id。
func (c *Client) GetPassiveMsgID(key string) (string, bool) {
	c.passiveMu.Lock()
	defer c.passiveMu.Unlock()

	entry, ok := c.passiveWindows[key]
	if !ok || entry.msgID == "" {
		return "", false
	}
	if c.now().Sub(entry.at) > PassiveWindowTTL {
		delete(c.passiveWindows, key)
		return "", false
	}
	return entry.msgID, true
}

// NextMsgSeq 为同一个 msg_id 分配单调递增的 msg_seq，并周期清理过期计数器防止内存泄漏。
func (c *Client) NextMsgSeq(msgID string) int {
	now := c.now()
	c.passiveMu.Lock()
	defer c.passiveMu.Unlock()

	if len(c.msgSeqCounters) > 128 {
		for k, entry := range c.msgSeqCounters {
			if now.Sub(entry.updatedAt) > PassiveWindowTTL {
				delete(c.msgSeqCounters, k)
			}
		}
	}
	entry := c.msgSeqCounters[msgID]
	entry.seq++
	entry.updatedAt = now
	c.msgSeqCounters[msgID] = entry
	return entry.seq
}

// SendC2CMessage 向指定私聊用户发送文本消息；若传入 passiveMsgID 则自动附带递增 msg_seq。
func (c *Client) SendC2CMessage(ctx context.Context, openID, content, passiveMsgID string) error {
	if strings.TrimSpace(openID) == "" {
		return errors.New("发送 C2C 消息失败：目标 openId 不能为空")
	}
	if strings.TrimSpace(content) == "" {
		return errors.New("发送 C2C 消息失败：消息内容不能为空")
	}
	endpoint := fmt.Sprintf("%s/v2/users/%s/messages", c.apiBaseURL(), strings.TrimSpace(openID))
	return c.sendMessageRequest(ctx, endpoint, content, passiveMsgID)
}

// SendGroupMessage 向指定群聊发送文本消息；若传入 passiveMsgID 则自动附带递增 msg_seq。
func (c *Client) SendGroupMessage(ctx context.Context, groupOpenID, content, passiveMsgID string) error {
	if strings.TrimSpace(groupOpenID) == "" {
		return errors.New("发送群消息失败：目标 groupOpenId 不能为空")
	}
	if strings.TrimSpace(content) == "" {
		return errors.New("发送群消息失败：消息内容不能为空")
	}
	endpoint := fmt.Sprintf("%s/v2/groups/%s/messages", c.apiBaseURL(), strings.TrimSpace(groupOpenID))
	return c.sendMessageRequest(ctx, endpoint, content, passiveMsgID)
}

// SendC2CImage 上传图片字节并以富媒体消息 (msg_type=7) 发送到私聊。
func (c *Client) SendC2CImage(ctx context.Context, openID, fileName string, imageBytes []byte, caption, passiveMsgID string) error {
	trimmedID := strings.TrimSpace(openID)
	if trimmedID == "" {
		return errors.New("发送 C2C 图片失败：目标 openId 不能为空")
	}
	if len(imageBytes) == 0 {
		return errors.New("发送 C2C 图片失败：图片数据不能为空")
	}
	uploadURL := fmt.Sprintf("%s/v2/users/%s/files", c.apiBaseURL(), trimmedID)
	fileInfo, err := c.uploadMedia(ctx, uploadURL, fileName, imageBytes)
	if err != nil {
		return err
	}
	msgURL := fmt.Sprintf("%s/v2/users/%s/messages", c.apiBaseURL(), trimmedID)
	return c.sendMediaMessageRequest(ctx, msgURL, fileInfo, caption, passiveMsgID)
}

// SendGroupImage 上传图片字节并以富媒体消息 (msg_type=7) 发送到群聊。
func (c *Client) SendGroupImage(ctx context.Context, groupOpenID, fileName string, imageBytes []byte, caption, passiveMsgID string) error {
	trimmedID := strings.TrimSpace(groupOpenID)
	if trimmedID == "" {
		return errors.New("发送群图片失败：目标 groupOpenId 不能为空")
	}
	if len(imageBytes) == 0 {
		return errors.New("发送群图片失败：图片数据不能为空")
	}
	uploadURL := fmt.Sprintf("%s/v2/groups/%s/files", c.apiBaseURL(), trimmedID)
	fileInfo, err := c.uploadMedia(ctx, uploadURL, fileName, imageBytes)
	if err != nil {
		return err
	}
	msgURL := fmt.Sprintf("%s/v2/groups/%s/messages", c.apiBaseURL(), trimmedID)
	return c.sendMediaMessageRequest(ctx, msgURL, fileInfo, caption, passiveMsgID)
}

func (c *Client) uploadMedia(ctx context.Context, endpoint, fileName string, data []byte) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tok, err := c.GetAccessToken(ctx)
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(fileName)
	if name == "" {
		name = "image.png"
	}
	payload := map[string]any{
		"file_type":    1,
		"file_data":    base64.StdEncoding.EncodeToString(data),
		"file_name":    name,
		"srv_send_msg": false,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("编码媒体上传请求失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", fmt.Errorf("创建媒体上传请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "QQBot "+tok)

	resp, err := c.getHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("调用 QQ 媒体上传接口失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("QQ 媒体上传接口返回错误状态 %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out struct {
		FileInfo string `json:"file_info"`
	}
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return "", fmt.Errorf("解析媒体上传响应失败: %w", err)
	}
	if strings.TrimSpace(out.FileInfo) == "" {
		return "", fmt.Errorf("QQ 媒体上传响应缺少 file_info: %s", strings.TrimSpace(string(respBytes)))
	}
	return out.FileInfo, nil
}

func (c *Client) sendMessageRequest(ctx context.Context, endpoint, content, passiveMsgID string) error {
	bodyMap := map[string]any{
		"content":  content,
		"msg_type": 0,
	}
	return c.postMessageBody(ctx, endpoint, bodyMap, passiveMsgID)
}

func (c *Client) sendMediaMessageRequest(ctx context.Context, endpoint, fileInfo, caption, passiveMsgID string) error {
	bodyMap := map[string]any{
		"msg_type": 7,
		"media": map[string]any{
			"file_info": fileInfo,
		},
	}
	if trimmedCaption := strings.TrimSpace(caption); trimmedCaption != "" {
		bodyMap["content"] = trimmedCaption
	}
	return c.postMessageBody(ctx, endpoint, bodyMap, passiveMsgID)
}

func (c *Client) postMessageBody(ctx context.Context, endpoint string, bodyMap map[string]any, passiveMsgID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	tok, err := c.GetAccessToken(ctx)
	if err != nil {
		return err
	}

	if trimmedMsgID := strings.TrimSpace(passiveMsgID); trimmedMsgID != "" {
		bodyMap["msg_id"] = trimmedMsgID
		bodyMap["msg_seq"] = c.NextMsgSeq(trimmedMsgID)
	}

	rawBody, err := json.Marshal(bodyMap)
	if err != nil {
		return fmt.Errorf("编码发送消息请求体失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return fmt.Errorf("创建发送消息请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "QQBot "+tok)

	resp, err := c.getHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("调用 QQ 发消息接口失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("QQ 发消息接口返回错误状态 %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	return nil
}

// CreatePairCode 生成一次性 6 位大写字母数字认主配对码（有效期 10 分钟）。
func (c *Client) CreatePairCode() PairingStatus {
	const charset = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var sb strings.Builder
	sb.Grow(6)
	maxIdx := big.NewInt(int64(len(charset)))
	for i := 0; i < 6; i++ {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			sb.WriteByte(charset[i%len(charset)])
			continue
		}
		sb.WriteByte(charset[n.Int64()])
	}

	now := c.now()
	expiresAt := now.Add(PairCodeTTL)

	c.pairMu.Lock()
	c.pairCode = sb.String()
	c.pairExpiry = expiresAt
	c.pairFailedAttempts = 0
	owner := c.ownerOpenID
	c.pairMu.Unlock()

	return PairingStatus{
		Code:        sb.String(),
		ExpiresAt:   expiresAt.UTC().Format(time.RFC3339),
		OwnerOpenID: owner,
		Paired:      owner != "",
	}
}

// GetPairingStatus 返回当前认主配对码与绑定状态（若当前配对码已过期则自动清空）。
func (c *Client) GetPairingStatus() PairingStatus {
	c.pairMu.Lock()
	defer c.pairMu.Unlock()

	if c.pairCode != "" && c.now().After(c.pairExpiry) {
		c.pairCode = ""
		c.pairExpiry = time.Time{}
	}
	expStr := ""
	if !c.pairExpiry.IsZero() && c.pairCode != "" {
		expStr = c.pairExpiry.UTC().Format(time.RFC3339)
	}
	return PairingStatus{
		Code:        c.pairCode,
		ExpiresAt:   expStr,
		OwnerOpenID: c.ownerOpenID,
		Paired:      c.ownerOpenID != "",
	}
}

// SetOwnerOpenID 更新已绑定的主人 OpenID。
func (c *Client) SetOwnerOpenID(openID string) {
	c.pairMu.Lock()
	c.ownerOpenID = strings.TrimSpace(openID)
	c.pairMu.Unlock()
}

// TryConsumePairCode 检验入站消息是否为 `pair <6位大写字母数字>` 并执行一次性核销认主。
func (c *Client) TryConsumePairCode(text, senderOpenID string) (isPairCmd bool, ok bool, reason string) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 || !strings.EqualFold(fields[0], "pair") {
		return false, false, ""
	}
	if len(fields) != 2 {
		return true, false, "配对指令格式应为: pair <6位配对码>"
	}
	candidate := strings.TrimSpace(fields[1])
	if !isSixUpperAlnum(candidate) {
		return true, false, "配对码必须是 6 位大写字母或数字"
	}
	if strings.TrimSpace(senderOpenID) == "" {
		return true, false, "无法识别发送者 OpenID"
	}

	c.pairMu.Lock()
	activeCode := c.pairCode
	expiry := c.pairExpiry
	if activeCode == "" {
		c.pairMu.Unlock()
		return true, false, "当前没有有效的待配对码，请先在桌面端生成"
	}
	if c.now().After(expiry) {
		c.pairCode = ""
		c.pairExpiry = time.Time{}
		c.pairMu.Unlock()
		return true, false, "配对码已过期，请重新生成"
	}
	if candidate != activeCode {
		c.pairFailedAttempts++
		if c.pairFailedAttempts >= 5 {
			c.pairCode = ""
			c.pairExpiry = time.Time{}
			c.pairFailedAttempts = 0
			c.pairMu.Unlock()
			return true, false, "配对码连续输错次数过多，已作废，请在桌面端重新生成"
		}
		c.pairMu.Unlock()
		return true, false, "配对码不匹配"
	}

	// 核销一次性配对码并绑定主人 OpenID
	c.pairCode = ""
	c.pairExpiry = time.Time{}
	c.pairFailedAttempts = 0
	c.ownerOpenID = strings.TrimSpace(senderOpenID)
	c.pairMu.Unlock()

	c.mu.RLock()
	cb := c.cfg.OnPaired
	c.mu.RUnlock()
	if cb != nil {
		cb(strings.TrimSpace(senderOpenID))
	}
	return true, true, ""
}

func isSixUpperAlnum(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		isUpper := ch >= 'A' && ch <= 'Z'
		isDigit := ch >= '0' && ch <= '9'
		if !isUpper && !isDigit {
			return false
		}
	}
	return true
}

func (c *Client) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *Client) recordEventTimestamp(ts string) {
	c.mu.Lock()
	c.status.LastEventAt = ts
	c.mu.Unlock()
}

func (c *Client) setErrorState(msg string) {
	c.mu.Lock()
	c.status.State = StateError
	c.status.Error = msg
	c.mu.Unlock()
	c.emitStatus()
}

func (c *Client) emitStatus() {
	c.mu.RLock()
	st := c.status
	cb := c.cfg.OnStatus
	c.mu.RUnlock()
	if cb != nil {
		cb(st)
	}
}

func (c *Client) emitMessage(msg InboundMessage) {
	c.mu.RLock()
	cb := c.cfg.OnMessage
	c.mu.RUnlock()
	if cb != nil {
		cb(msg)
	}
}

func (c *Client) log(level, msg string) {
	c.mu.RLock()
	cb := c.cfg.OnLog
	c.mu.RUnlock()
	if cb != nil {
		cb(level, msg)
	}
}

func normalizeInboundAttachments(items []InboundAttachment) []InboundAttachment {
	if len(items) == 0 {
		return nil
	}
	out := make([]InboundAttachment, 0, len(items))
	for _, it := range items {
		u := strings.TrimSpace(it.URL)
		if strings.HasPrefix(u, "//") {
			u = "https:" + u
		}
		if u == "" {
			continue
		}
		it.URL = u
		it.Filename = strings.TrimSpace(it.Filename)
		it.ContentType = strings.TrimSpace(it.ContentType)
		out = append(out, it)
	}
	return out
}
