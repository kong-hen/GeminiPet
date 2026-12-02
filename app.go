package main

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/options"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"geminipet/internal/autonomy"
	"geminipet/internal/brain"
	"geminipet/internal/config"
	"geminipet/internal/hub"
	"geminipet/internal/media"
	"geminipet/internal/memory"
	"geminipet/internal/persona"
	"geminipet/internal/qq"
)

// App 是暴露给 Wails 前端的主体应用结构体，严格对齐 frontend/src/types/api.ts 中的 IPC 方法。
type App struct {
	ctx       context.Context
	hub       *hub.Hub
	initErr   error
	forceQuit atomic.Bool
}

// NewApp 创建主应用实例并初始化核心 Hub。
func NewApp() *App {
	h, err := hub.New(hub.Options{})
	return &App{
		hub:     h,
		initErr: err,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.hub == nil {
		return
	}
	a.hub.SetEmitter(func(event string, data any) {
		if a.ctx != nil {
			wailsruntime.EventsEmit(a.ctx, event, data)
		}
	})
	a.hub.Start(ctx)
}

func (a *App) shutdown(ctx context.Context) {
	_ = ctx
	if a.hub != nil {
		a.hub.Stop()
	}
}

// MediaHandler 供 Wails AssetServer.Handler 提供 `/media/...` 本地图片访问。
func (a *App) MediaHandler() http.Handler {
	if a.hub == nil {
		return http.NotFoundHandler()
	}
	return a.hub.MediaHandler()
}

// CloseToTaskbarEnabled 返回是否默认在关闭窗口时收起到任务栏或程序坞。
func (a *App) CloseToTaskbarEnabled() bool {
	if a.hub == nil {
		return true
	}
	return a.hub.CloseToTaskbarEnabled()
}

func (a *App) beforeClose(ctx context.Context) bool {
	// macOS 使用 HideWindowOnClose 原生隐藏至 Dock（且保留 Cmd+Q 退出能力）；
	// Windows/Linux 无默认 Dock，将关闭按钮拦截为最小化到任务栏以免窗口消失。
	if runtime.GOOS != "darwin" && !a.forceQuit.Load() && a.CloseToTaskbarEnabled() {
		wailsruntime.WindowMinimise(ctx)
		return true
	}
	return false
}

func (a *App) onSecondInstanceLaunch(_ options.SecondInstanceData) {
	if a.ctx == nil {
		return
	}
	wailsruntime.WindowUnminimise(a.ctx)
	wailsruntime.Show(a.ctx)
}

// QuitApp 主动彻底退出应用程序（绕过关闭拦截）。
func (a *App) QuitApp() {
	a.forceQuit.Store(true)
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

// MemoryAdjustProfileAffinity 手动调节指定人物的好感度并返回更新后的档案。
func (a *App) MemoryAdjustProfileAffinity(personId string, delta float64, reason string) (memory.PersonProfile, error) {
	h, err := a.requireHub()
	if err != nil {
		return memory.PersonProfile{}, err
	}
	return h.MemoryAdjustProfileAffinity(personId, delta, reason)
}

func (a *App) requireHub() (*hub.Hub, error) {
	if a.initErr != nil {
		return nil, a.initErr
	}
	if a.hub == nil {
		return nil, errors.New("应用核心中枢尚未就绪")
	}
	return a.hub, nil
}

// GetDashboardSnapshot 返回控制台首页初始化所需的全量聚合快照。
func (a *App) GetDashboardSnapshot() (hub.DashboardSnapshot, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.DashboardSnapshot{}, err
	}
	return h.GetDashboardSnapshot()
}

// UpdateConfig 合并并持久化部分配置补丁（留空 appSecret 表示保留既有密钥）。
func (a *App) UpdateConfig(patchJson string) (config.RedactedAppConfig, error) {
	h, err := a.requireHub()
	if err != nil {
		return config.RedactedAppConfig{}, err
	}
	return h.UpdateConfig(patchJson)
}

// ProbeAgy 探测指定或自动查找到的 Antigravity CLI (agy) 安装与登录状态。
func (a *App) ProbeAgy(customPath string) (brain.CliStatus, error) {
	h, err := a.requireHub()
	if err != nil {
		return brain.CliStatus{}, err
	}
	return h.ProbeAgy(customPath), nil
}

// ListAgyModels 获取可用模型列表并按系列分级。
func (a *App) ListAgyModels(customPath string) ([]brain.ModelInfo, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.ListAgyModels(customPath)
}

// RefreshAgyModels 绕过缓存强制重新拉取可用模型列表。
func (a *App) RefreshAgyModels(customPath string) ([]brain.ModelInfo, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.RefreshAgyModels(customPath)
}

// RestartBrain 重启常驻流式大脑子进程。
func (a *App) RestartBrain() (brain.BrainStatus, error) {
	h, err := a.requireHub()
	if err != nil {
		return brain.BrainStatus{}, err
	}
	return h.RestartBrain()
}

// GetDiagnosticLogs 获取最近 limit 条诊断日志（按时间倒序）。
func (a *App) GetDiagnosticLogs(limit int) ([]hub.DiagnosticLogEntry, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.GetDiagnosticLogs(limit), nil
}

// QQConnect 启动或恢复 QQ 官方机器人长连接。
func (a *App) QQConnect() (qq.ConnectionStatus, error) {
	h, err := a.requireHub()
	if err != nil {
		return qq.ConnectionStatus{}, err
	}
	return h.QQConnect()
}

// QQDisconnect 断开 QQ 官方机器人长连接。
func (a *App) QQDisconnect() (qq.ConnectionStatus, error) {
	h, err := a.requireHub()
	if err != nil {
		return qq.ConnectionStatus{}, err
	}
	return h.QQDisconnect()
}

// CreatePairCode 生成一次性 6 位认主配对码。
func (a *App) CreatePairCode() (qq.PairingStatus, error) {
	h, err := a.requireHub()
	if err != nil {
		return qq.PairingStatus{}, err
	}
	return h.CreatePairCode(), nil
}

// SendDesktopChat 在桌面端发送一条消息给星汐并获取拆分气泡回复。
func (a *App) SendDesktopChat(text string) (hub.DesktopChatResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.DesktopChatResult{}, err
	}
	return h.SendDesktopChat(text)
}

// SimulateQQMessage 在本地模拟 QQ 私聊或群聊入站（支持 pair 认主与气泡联调）。
func (a *App) SimulateQQMessage(scope string, senderId string, text string) (hub.DesktopChatResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.DesktopChatResult{}, err
	}
	return h.SimulateQQMessage(scope, senderId, text)
}

// GetTimelineMessages 按渠道过滤并读取合并时间线历史消息（支持 all/desktop/qq_c2c/qq_group）。
func (a *App) GetTimelineMessages(channel string, limit int) ([]memory.ConversationMessage, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.GetTimelineMessages(channel, limit)
}

// ListPersonas 列出所有人格卡摘要。
func (a *App) ListPersonas() ([]persona.PersonaSummary, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.ListPersonas()
}

// LoadPersonaDetail 读取指定人格卡完整 Markdown 与元信息。
func (a *App) LoadPersonaDetail(id string) (persona.PersonaCard, error) {
	h, err := a.requireHub()
	if err != nil {
		return persona.PersonaCard{}, err
	}
	return h.LoadPersonaDetail(id)
}

// SavePersonaCard 保存修改后的人格卡 Markdown。
func (a *App) SavePersonaCard(id string, markdown string) (persona.PersonaCard, error) {
	h, err := a.requireHub()
	if err != nil {
		return persona.PersonaCard{}, err
	}
	return h.SavePersonaCard(id, markdown)
}

// ShiftMood 调整六维心情向量。
func (a *App) ShiftMood(deltaJson string) (persona.MoodSnapshot, error) {
	h, err := a.requireHub()
	if err != nil {
		return persona.MoodSnapshot{}, err
	}
	return h.ShiftMood(deltaJson)
}

// InteractPet 执行桌面快捷互动（摸头/投喂/夸夸/休息）。
func (a *App) InteractPet(kind string) (hub.PetInteractResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.PetInteractResult{}, err
	}
	return h.InteractPet(kind)
}

// MemoryList 按状态与关键词检索长期记忆列表。
func (a *App) MemoryList(status string, query string, limit int) ([]memory.MemoryFact, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.MemoryList(status, query, limit)
}

// MemoryListByPerson 按状态、人物归属与关键词检索长期记忆列表。
func (a *App) MemoryListByPerson(status string, personId string, query string, limit int) ([]memory.MemoryFact, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.MemoryListByPerson(status, personId, query, limit)
}

// MemoryRemember 写入新记忆条目（自动处理同类冲突软取代）。
func (a *App) MemoryRemember(inputJson string) (memory.MemoryFact, error) {
	h, err := a.requireHub()
	if err != nil {
		return memory.MemoryFact{}, err
	}
	return h.MemoryRemember(inputJson)
}

// MemoryForget 将指定记忆标记为遗忘（支持恢复）。
func (a *App) MemoryForget(id string) (memory.MemoryFact, error) {
	h, err := a.requireHub()
	if err != nil {
		return memory.MemoryFact{}, err
	}
	return h.MemoryForget(id)
}

// MemoryRestore 恢复已遗忘或已过时的记忆条目。
func (a *App) MemoryRestore(id string) (memory.MemoryFact, error) {
	h, err := a.requireHub()
	if err != nil {
		return memory.MemoryFact{}, err
	}
	return h.MemoryRestore(id)
}

// MemoryListProfiles 返回所有人物关系档案。
func (a *App) MemoryListProfiles() ([]memory.PersonProfile, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.MemoryListProfiles(), nil
}

// MemoryUpdateProfile 更新指定人物档案的显示名、昵称、备注与特征标签。
func (a *App) MemoryUpdateProfile(personId string, displayName string, nickname string, notes string, traits []string) (memory.PersonProfile, error) {
	h, err := a.requireHub()
	if err != nil {
		return memory.PersonProfile{}, err
	}
	return h.MemoryUpdateProfile(personId, displayName, nickname, notes, traits)
}

// MemoryConsolidateNow 立即执行记忆整理归档。
func (a *App) MemoryConsolidateNow() (hub.ConsolidateResultDTO, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.ConsolidateResultDTO{}, err
	}
	return h.MemoryConsolidateNow()
}

// AutonomyGetLogs 读取主观日记、机械审计日志、配额与当前作息。
func (a *App) AutonomyGetLogs(limit int) (hub.AutonomyLogsPayload, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.AutonomyLogsPayload{}, err
	}
	return h.AutonomyGetLogs(limit), nil
}

// AutonomyListDiaries 按页码分页读取主观日记（按时间倒序）。
func (a *App) AutonomyListDiaries(page int, pageSize int) (autonomy.DiaryPage, error) {
	h, err := a.requireHub()
	if err != nil {
		return autonomy.DiaryPage{}, err
	}
	return h.AutonomyListDiaries(page, pageSize), nil
}

// AutonomyTriggerTick 手动触发一次自主节拍评估。
func (a *App) AutonomyTriggerTick() (hub.AutonomyTickResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.AutonomyTickResult{}, err
	}
	return h.AutonomyTriggerTick()
}

// AutonomyAddDiary 手动写一条主观内心日记。
func (a *App) AutonomyAddDiary(text string, tags []string) (autonomy.DiaryEntry, error) {
	h, err := a.requireHub()
	if err != nil {
		return autonomy.DiaryEntry{}, err
	}
	return h.AutonomyAddDiary(text, tags)
}

// AutonomySendProactive 经过统一出站门闸检查后发送主动 QQ 消息。
func (a *App) AutonomySendProactive(scope string, targetOpenId string, text string, bypassQuietHours bool) (hub.OutboundDecisionDTO, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.OutboundDecisionDTO{}, err
	}
	return h.AutonomySendProactive(scope, targetOpenId, text, bypassQuietHours)
}

// SendDesktopChatWithImage 从桌面端发送带可选图片附件的对话并触发看图回复。
func (a *App) SendDesktopChatWithImage(text, imageDataUrl, fileName string) (hub.DesktopChatResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.DesktopChatResult{}, err
	}
	return h.SendDesktopChatWithImage(text, imageDataUrl, fileName)
}

// ListStickers 列出本地表情包库全部贴纸。
func (a *App) ListStickers() ([]media.Sticker, error) {
	h, err := a.requireHub()
	if err != nil {
		return nil, err
	}
	return h.ListStickers(), nil
}

// AddSticker 导入自定义图片为新表情包。
func (a *App) AddSticker(name string, tags []string, imageDataUrl, fileName string) (media.Sticker, error) {
	h, err := a.requireHub()
	if err != nil {
		return media.Sticker{}, err
	}
	return h.AddSticker(name, tags, imageDataUrl, fileName)
}

// SaveMediaAsSticker 将聊天中的图片或 AI 现画一键收藏进表情包库。
func (a *App) SaveMediaAsSticker(mediaUrl, name string, tags []string) (media.Sticker, error) {
	h, err := a.requireHub()
	if err != nil {
		return media.Sticker{}, err
	}
	return h.SaveMediaAsSticker(mediaUrl, name, tags)
}

// DeleteSticker 删除指定表情包条目。
func (a *App) DeleteSticker(id string) error {
	h, err := a.requireHub()
	if err != nil {
		return err
	}
	return h.DeleteSticker(id)
}

// SendSticker 发送表情包至桌面聊天或直发已绑定的 QQ 主人。
func (a *App) SendSticker(stickerId string, sendToQQ bool) (hub.DesktopChatResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.DesktopChatResult{}, err
	}
	return h.SendSticker(stickerId, sendToQQ)
}

// GenerateImageNow 主动触发 AI 现画生图并插入聊天时间线（可选同步发往 QQ）。
func (a *App) GenerateImageNow(prompt string, sendToQQ bool) (hub.GenerateImageResult, error) {
	h, err := a.requireHub()
	if err != nil {
		return hub.GenerateImageResult{}, err
	}
	return h.GenerateImageNow(prompt, sendToQQ)
}
