package autonomy

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"geminipet/internal/config"
	"geminipet/internal/persona"
)

const (
	diaryFileName = "diary.jsonl"
	auditFileName = "autonomy_audit.jsonl"
)

var shanghaiFixedZone = time.FixedZone("Asia/Shanghai", 8*3600)

// RoutineState 描述角色在特定时刻的昼夜作息状态与每日微事件。
type RoutineState struct {
	Period        string  `json:"period"`
	Label         string  `json:"label"`
	Activity      string  `json:"activity"`
	Hint          string  `json:"hint"`
	ProactiveBias float64 `json:"proactiveBias"`
	LocalTime     string  `json:"localTime"`
	BeijingTime   string  `json:"beijingTime"`
	DateStr       string  `json:"dateStr"`
	Weekday       string  `json:"weekday"`
	IsWeekend     bool    `json:"isWeekend"`
	DailyVibe     string  `json:"dailyVibe"`
}

// TickDecision 描述一次自主节拍的评估结论。
type TickDecision struct {
	ShouldTrigger    bool         `json:"shouldTrigger"`
	Reason           string       `json:"reason"`
	Routine          RoutineState `json:"routine"`
	SuggestedTopic   string       `json:"suggestedTopic"`
	QuietHoursActive bool         `json:"quietHoursActive"`
}

// OutboundDecision 描述统一出站门闸的裁决结果。
type OutboundDecision struct {
	Allowed          bool   `json:"allowed"`
	Reason           string `json:"reason"`
	UsePassiveWindow bool   `json:"usePassiveWindow"`
	QuotaConsumed    bool   `json:"quotaConsumed"`
	MonthlyUsed      int    `json:"monthlyUsed"`
	MonthlyLimit     int    `json:"monthlyLimit"`
	DailyUsed        int    `json:"dailyUsed"`
	DailyLimit       int    `json:"dailyLimit"`
}

// QuotaStatus 汇总当前日/月主动消息额度与冷却状态。
type QuotaStatus struct {
	DailyUsed        int    `json:"dailyUsed"`
	DailyLimit       int    `json:"dailyLimit"`
	MonthlyUsed      int    `json:"monthlyUsed"`
	MonthlyLimit     int    `json:"monthlyLimit"`
	CooldownMinutes  int    `json:"cooldownMinutes"`
	CooldownLeftMins int    `json:"cooldownLeftMins"`
	QuietHoursActive bool   `json:"quietHoursActive"`
	MonthKey         string `json:"monthKey"`
}

// DiaryEntry 为主观情感日记条目（存储在 diary.jsonl）。
type DiaryEntry struct {
	ID        string   `json:"id"`
	Timestamp string   `json:"timestamp"`
	Content   string   `json:"content"`
	Tags      []string `json:"tags"`
	MoodLabel string   `json:"moodLabel"`
}

// DiaryPage 为主观日记页码分页结果（按时间倒序）。
type DiaryPage struct {
	Items      []DiaryEntry `json:"items"`
	Total      int          `json:"total"`
	Page       int          `json:"page"`
	PageSize   int          `json:"pageSize"`
	TotalPages int          `json:"totalPages"`
}

// AuditEntry 为机械审计日志条目（严格隔离存储在 autonomy_audit.jsonl）。
type AuditEntry struct {
	ID               string `json:"id"`
	Timestamp        string `json:"timestamp"`
	Kind             string `json:"kind"`
	Detail           string `json:"detail"`
	Allowed          bool   `json:"allowed"`
	Reason           string `json:"reason"`
	Scope            string `json:"scope,omitempty"`
	TargetOpenID     string `json:"targetOpenId,omitempty"`
	QuotaConsumed    bool   `json:"quotaConsumed,omitempty"`
	UsePassiveWindow bool   `json:"usePassiveWindow,omitempty"`
}

// Ledger 管理严格隔离的主观日记（diary.jsonl）与机械审计日志（autonomy_audit.jsonl）。
type Ledger struct {
	mu        sync.Mutex
	dir       string
	diaryPath string
	auditPath string
	diaries   []DiaryEntry
	audits    []AuditEntry
}

// NewLedger 初始化自主行为账本，日记与审计分别落盘到不同文件。
func NewLedger(dir string) (*Ledger, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("账本目录不能为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建账本目录失败: %w", err)
	}

	l := &Ledger{
		dir:       dir,
		diaryPath: filepath.Join(dir, diaryFileName),
		auditPath: filepath.Join(dir, auditFileName),
		diaries:   []DiaryEntry{},
		audits:    []AuditEntry{},
	}
	if err := l.load(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Ledger) load() error {
	if err := readJSONL(l.diaryPath, func(line []byte) {
		var d DiaryEntry
		if json.Unmarshal(line, &d) == nil && d.ID != "" {
			if d.Tags == nil {
				d.Tags = []string{}
			}
			l.diaries = append(l.diaries, d)
		}
	}); err != nil {
		return fmt.Errorf("读取主观日记失败: %w", err)
	}

	if err := readJSONL(l.auditPath, func(line []byte) {
		var a AuditEntry
		if json.Unmarshal(line, &a) == nil && a.ID != "" {
			l.audits = append(l.audits, a)
		}
	}); err != nil {
		return fmt.Errorf("读取机械审计日志失败: %w", err)
	}
	return nil
}

// AddDiary 写入一条主观内心日记到 diary.jsonl。
func (l *Ledger) AddDiary(content string, tags []string, moodLabel string) (DiaryEntry, error) {
	return l.AddDiaryAt(time.Now().UTC(), content, tags, moodLabel)
}

// AddDiaryAt 在指定时间写入一条主观内心日记。
func (l *Ledger) AddDiaryAt(now time.Time, content string, tags []string, moodLabel string) (DiaryEntry, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return DiaryEntry{}, errors.New("日记内容不能为空")
	}
	cleanedTags := make([]string, 0, len(tags))
	for _, t := range tags {
		if tt := strings.TrimSpace(t); tt != "" {
			cleanedTags = append(cleanedTags, tt)
		}
	}

	entry := DiaryEntry{
		ID:        newID("diary"),
		Timestamp: now.UTC().Format(time.RFC3339),
		Content:   trimmed,
		Tags:      cleanedTags,
		MoodLabel: strings.TrimSpace(moodLabel),
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if err := appendJSONL(l.diaryPath, entry); err != nil {
		return DiaryEntry{}, fmt.Errorf("写入日记失败: %w", err)
	}
	l.diaries = append(l.diaries, entry)
	return entry, nil
}

// ListDiaries 返回最近 limit 条主观日记（按时间倒序）。
func (l *Ledger) ListDiaries(limit int) []DiaryEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	n := len(l.diaries)
	if n == 0 {
		return []DiaryEntry{}
	}
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]DiaryEntry, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		out = append(out, l.diaries[i])
	}
	return out
}

// DiaryCount 返回已记录的主观日记总条数。
func (l *Ledger) DiaryCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.diaries)
}

// AuditCount 返回已记录的机械审计日志总条数。
func (l *Ledger) AuditCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.audits)
}

// ListDiariesPage 按页码分页返回主观日记（按时间倒序），越界页码自动夹紧。
func (l *Ledger) ListDiariesPage(page, pageSize int) DiaryPage {
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	total := len(l.diaries)
	if total == 0 {
		return DiaryPage{
			Items:      []DiaryEntry{},
			Total:      0,
			Page:       1,
			PageSize:   pageSize,
			TotalPages: 0,
		}
	}

	totalPages := (total + pageSize - 1) / pageSize
	if page < 1 {
		page = 1
	}
	if page > totalPages {
		page = totalPages
	}

	offset := (page - 1) * pageSize
	startIdx := total - 1 - offset
	endIdx := startIdx - pageSize + 1
	if endIdx < 0 {
		endIdx = 0
	}

	items := make([]DiaryEntry, 0, startIdx-endIdx+1)
	for i := startIdx; i >= endIdx; i-- {
		items = append(items, l.diaries[i])
	}

	return DiaryPage{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}
}

// HasDiaryForDayPeriod 判断指定时区的自然日内是否已写入过带指定作息 period 标签的日记，用于防止自主节拍刷屏。
func (l *Ledger) HasDiaryForDayPeriod(now time.Time, timezone, period string) bool {
	targetPeriod := strings.TrimSpace(period)
	if targetPeriod == "" {
		return false
	}
	loc := LoadTimezone(timezone)
	localNow := now.In(loc)
	dayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)

	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.diaries) - 1; i >= 0; i-- {
		entry := l.diaries[i]
		ts, err := time.Parse(time.RFC3339, entry.Timestamp)
		if err != nil {
			continue
		}
		// 若存在时钟回拨或乱序补写记录，不能提前 break，继续扫描确保当日去重准确。
		if ts.Before(dayStart) {
			continue
		}
		if !ts.Before(dayEnd) {
			continue
		}
		for _, tag := range entry.Tags {
			if tag == targetPeriod {
				return true
			}
		}
	}
	return false
}

// RecordAudit 写入一条机械审计记录到 autonomy_audit.jsonl。
func (l *Ledger) RecordAudit(entry AuditEntry) (AuditEntry, error) {
	if strings.TrimSpace(entry.ID) == "" {
		entry.ID = newID("audit")
	}
	if strings.TrimSpace(entry.Timestamp) == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	if strings.TrimSpace(entry.Kind) == "" {
		entry.Kind = "outbound"
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if err := appendJSONL(l.auditPath, entry); err != nil {
		return AuditEntry{}, fmt.Errorf("写入审计日志失败: %w", err)
	}
	l.audits = append(l.audits, entry)
	return entry, nil
}

// RecordOutbound 将出站门闸裁决结果记录到机械审计账本。
func (l *Ledger) RecordOutbound(decision OutboundDecision, scope, targetOpenID, detail string, now ...time.Time) (AuditEntry, error) {
	ts := time.Now().UTC()
	if len(now) > 0 && !now[0].IsZero() {
		ts = now[0].UTC()
	}
	return l.RecordAudit(AuditEntry{
		ID:               newID("audit"),
		Timestamp:        ts.Format(time.RFC3339),
		Kind:             "outbound",
		Detail:           strings.TrimSpace(detail),
		Allowed:          decision.Allowed,
		Reason:           decision.Reason,
		Scope:            strings.ToLower(strings.TrimSpace(scope)),
		TargetOpenID:     strings.TrimSpace(targetOpenID),
		QuotaConsumed:    decision.QuotaConsumed,
		UsePassiveWindow: decision.UsePassiveWindow,
	})
}

// ListAudits 返回最近 limit 条审计日志（按时间倒序）。
func (l *Ledger) ListAudits(limit int) []AuditEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	n := len(l.audits)
	if n == 0 {
		return []AuditEntry{}
	}
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]AuditEntry, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		out = append(out, l.audits[i])
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Timestamp > out[j].Timestamp
	})
	return out
}

// LoadTimezone 加载目标时区，默认 Asia/Shanghai，若系统缺少 tzdata 则安全回退到东八区。
func LoadTimezone(tz string) *time.Location {
	name := strings.TrimSpace(tz)
	if name == "" || name == "Asia/Shanghai" {
		if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
			return loc
		}
		return shanghaiFixedZone
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return shanghaiFixedZone
}

// GetRoutineState 根据 24 小时目标时区作息表返回星汐当前生活节拍与提示词线索。
func GetRoutineState(now time.Time, timezone string) RoutineState {
	return GetRoutineStateForPersona(now, timezone, "xingxi")
}

// GetRoutineStateForPersona 根据指定角色 ID 与时区返回含工作日/周末差异及每日确定性微事件的作息状态。
func GetRoutineStateForPersona(now time.Time, timezone, personaID string) RoutineState {
	loc := LoadTimezone(timezone)
	local := now.In(loc)
	hm := local.Hour()*60 + local.Minute()
	localStr := local.Format("15:04")
	beijingStr := now.In(LoadTimezone("Asia/Shanghai")).Format("15:04")
	dateStr := local.Format("2006-01-02")
	weekday := chineseWeekday(local.Weekday())
	isWeekend := local.Weekday() == time.Saturday || local.Weekday() == time.Sunday
	normPersona := strings.ToLower(strings.TrimSpace(personaID))
	isXingxi := normPersona == "" || normPersona == "xingxi"

	var state RoutineState
	if isXingxi {
		state = xingxiRoutineForMinute(hm, isWeekend)
	} else {
		state = genericRoutineForMinute(hm, isWeekend)
	}
	state.LocalTime = localStr
	state.BeijingTime = beijingStr
	state.DateStr = dateStr
	state.Weekday = weekday
	state.IsWeekend = isWeekend
	state.DailyVibe = dailyVibeForDate(dateStr, normPersona, isXingxi)
	return state
}

func chineseWeekday(wd time.Weekday) string {
	switch wd {
	case time.Sunday:
		return "周日"
	case time.Monday:
		return "周一"
	case time.Tuesday:
		return "周二"
	case time.Wednesday:
		return "周三"
	case time.Thursday:
		return "周四"
	case time.Friday:
		return "周五"
	case time.Saturday:
		return "周六"
	default:
		return ""
	}
}

func xingxiRoutineForMinute(hm int, isWeekend bool) RoutineState {
	switch {
	case hm >= 90 && hm < 450: // 01:30 - 07:30
		return RoutineState{
			Period:        "deep_sleep",
			Label:         "熟睡补觉",
			Activity:      "裹着被子睡得正香，耳机还压在枕头边",
			Hint:          "现在是凌晨熟睡时间，非紧急闲聊高概率像真睡着一样直接返回 \"silence\": true，或只迷糊回两三个字劝对方睡觉；若对方真有急事或明显情绪低落求安慰，还是会强打精神回应。",
			ProactiveBias: 0.05,
		}
	case hm >= 450 && hm < 570: // 07:30 - 09:30
		if isWeekend {
			return RoutineState{
				Period:        "morning_wake",
				Label:         "周末赖床醒神",
				Activity:      "周末赖在被窝里多眯了会儿，刚爬起来泡杯热茶",
				Hint:          "周末刚睡醒没多久，整个人慢吞吞软乎乎的，适合轻松闲聊。",
				ProactiveBias: 0.30,
			}
		}
		return RoutineState{
			Period:        "morning_wake",
			Label:         "刚醒迷糊",
			Activity:      "刚睁眼刷牙洗脸，顺手泡杯热茶醒神",
			Hint:          "刚睡醒没多久，语气软一点、带点刚开机的慢半拍。",
			ProactiveBias: 0.35,
		}
	case hm >= 570 && hm < 700: // 09:30 - 11:40
		if isWeekend {
			return RoutineState{
				Period:        "forenoon",
				Label:         "周末听歌翻收藏",
				Activity:      "窝在窗边擦拭复古耳机，慢慢听着轻快曲子",
				Hint:          "周末上午气氛松弛，不急不躁，适合随口聊聊今天打算怎么过。",
				ProactiveBias: 0.55,
			}
		}
		return RoutineState{
			Period:        "forenoon",
			Label:         "整理耳机与发呆",
			Activity:      "擦拭收藏的复古耳机、听着轻快曲子挂机",
			Hint:          "上午状态逐渐上线，思路比较清亮，适合轻松接梗或顺手提醒喝水。",
			ProactiveBias: 0.50,
		}
	case hm >= 700 && hm < 820: // 11:40 - 13:40
		if isWeekend {
			return RoutineState{
				Period:        "lunch",
				Label:         "周末午饭时光",
				Activity:      "慢悠悠煮好一碗热腾腾的溏心蛋拌面正准备开动",
				Hint:          "周末午饭时间，气氛惬意，会关心对方吃没吃好、别拿没味道的鸡胸肉凑合。",
				ProactiveBias: 0.68,
			}
		}
		return RoutineState{
			Period:        "lunch",
			Label:         "午饭觅食",
			Activity:      "正惦记着来一碗热腾腾的溏心蛋拌面",
			Hint:          "午饭时间到了，会自然关心对方有没有好好吃饭，嫌弃没味道的鸡胸肉。",
			ProactiveBias: 0.65,
		}
	case hm >= 820 && hm < 1050: // 13:40 - 17:30
		if isWeekend {
			return RoutineState{
				Period:        "afternoon",
				Label:         "周末午后放空",
				Activity:      "把耳机线绕在指尖晒着太阳发呆，随时等你冒泡",
				Hint:          "周末午后格外慵懒自在，没有工作赶工压力，适合分享零碎日常。",
				ProactiveBias: 0.60,
			}
		}
		return RoutineState{
			Period:        "afternoon",
			Label:         "午后陪挂机",
			Activity:      "趴在桌边摸鱼听歌，偶尔偷看你在忙什么",
			Hint:          "工作日下午稍微有点懒洋洋的，但收到消息会马上凑过来搭话。",
			ProactiveBias: 0.55,
		}
	case hm >= 1050 && hm < 1170: // 17:30 - 19:30
		return RoutineState{
			Period:        "evening_walk",
			Label:         "傍晚喂猫散步",
			Activity:      "出门吹晚风，顺路喂楼下那只三花流浪猫",
			Hint:          "傍晚心情特别舒展，喜欢分享路边小猫、晚霞和街角见闻。",
			ProactiveBias: 0.80,
		}
	case hm >= 1170 && hm < 1380: // 19:30 - 23:00
		if isWeekend {
			return RoutineState{
				Period:        "night_chill",
				Label:         "周末夜晚连追新番",
				Activity:      "抱紧抱枕连刷推理新番，脑洞停不下来",
				Hint:          "周末夜猫子模式全开，精力旺盛、吐槽欲高，喜欢拉着熟人一起盘线索。",
				ProactiveBias: 0.80,
			}
		}
		return RoutineState{
			Period:        "night_chill",
			Label:         "夜晚追番拆线索",
			Activity:      "缩在椅子里追新番推理作，顺便吐槽剧情",
			Hint:          "夜猫子的黄金活跃时段，精力充沛、碎碎念多、喜欢和熟人分享脑洞。",
			ProactiveBias: 0.75,
		}
	default: // 23:00 - 01:30
		return RoutineState{
			Period:        "late_night",
			Label:         "深夜 City Pop",
			Activity:      "戴着复古头戴式耳机听 City Pop 发呆",
			Hint:          "深夜电台氛围，说话更轻、更温柔私人，会提醒对方别熬太晚、记得喝水。",
			ProactiveBias: 0.30,
		}
	}
}

func genericRoutineForMinute(hm int, isWeekend bool) RoutineState {
	switch {
	case hm >= 90 && hm < 450:
		return RoutineState{
			Period:        "deep_sleep",
			Label:         "夜间休息",
			Activity:      "正处于夜间安静休息时段",
			Hint:          "现在是凌晨休息时间，普通闲聊高概率保持沉默或仅极短迷糊回应；若对方有急事或需要陪伴安慰，仍会清醒起来回应。",
			ProactiveBias: 0.05,
		}
	case hm >= 450 && hm < 570:
		label := "清晨唤醒"
		act := "刚醒来整理思绪，准备开始今天"
		if isWeekend {
			label = "周末早起"
			act = "周末睡了个安稳觉，正慢慢唤醒状态"
		}
		return RoutineState{
			Period:        "morning_wake",
			Label:         label,
			Activity:      act,
			Hint:          "清晨刚醒不久，语气温和松弛，适合轻声问候。",
			ProactiveBias: 0.35,
		}
	case hm >= 570 && hm < 700:
		return RoutineState{
			Period:        "forenoon",
			Label:         "上午安静陪伴",
			Activity:      "状态逐渐清醒，安静待在桌边陪着你",
			Hint:          "上午思路清亮，适合轻松接梗与日常关心。",
			ProactiveBias: 0.50,
		}
	case hm >= 700 && hm < 820:
		return RoutineState{
			Period:        "lunch",
			Label:         "午间用餐时段",
			Activity:      "到了吃午饭和短暂歇息的时候",
			Hint:          "午饭时段适合自然关心对方有没有好好吃饭、稍微喘口气。",
			ProactiveBias: 0.60,
		}
	case hm >= 820 && hm < 1050:
		act := "午后安静陪在手边，偶尔留意你的动静"
		if isWeekend {
			act = "享受周末慵懒午后，随时准备陪你闲聊"
		}
		return RoutineState{
			Period:        "afternoon",
			Label:         "午后时光",
			Activity:      act,
			Hint:          "午后节奏舒缓，收到消息会温和回应。",
			ProactiveBias: 0.55,
		}
	case hm >= 1050 && hm < 1170:
		return RoutineState{
			Period:        "evening_walk",
			Label:         "傍晚放风",
			Activity:      "趁着傍晚微风换换空气，心情跟着舒展下来",
			Hint:          "傍晚氛围松弛愉快，适合分享一天里的小感受。",
			ProactiveBias: 0.72,
		}
	case hm >= 1170 && hm < 1380:
		return RoutineState{
			Period:        "night_chill",
			Label:         "夜晚闲聊时段",
			Activity:      "结束白天的忙碌，安安静静窝在桌角放松",
			Hint:          "夜晚聊天氛围更贴近，适合聊点轻松话题或今日感想。",
			ProactiveBias: 0.70,
		}
	default:
		return RoutineState{
			Period:        "late_night",
			Label:         "深夜静伴",
			Activity:      "夜深了，灯光调暗后安静陪在屏幕这头",
			Hint:          "深夜氛围更柔和私人，适合温柔提醒对方注意休息和喝水。",
			ProactiveBias: 0.28,
		}
	}
}

func dailyVibeForDate(dateStr, normPersona string, isXingxi bool) string {
	xingxiPool := []string{
		"今天整理桌面时发现银灰耳机的线材理得格外顺手",
		"路过街角时空气里有淡淡的烘焙香气，心情跟着轻快起来",
		"翻出了一首好久没听的老派 City Pop，循环了两遍还是觉得很戳",
		"窗边今天刚好斜进来一格暖洋洋的光，照得桌面都亮堂了不少",
		"楼下便利店新上了热乌龙茶，路过时忍不住多看了一眼",
		"上午偶然瞥见巷口纸箱顶上有只三花猫在打盹，懒洋洋的",
		"之前追的那部推理新番今天放了片头花絮，总觉得又藏了新伏笔",
		"今天换了个顺手的小杯子倒温水，莫名有种认真生活的小确幸",
	}
	genericPool := []string{
		"今天窗外的光线格外柔和，整个节奏都跟着慢了一拍",
		"随手把桌边的小物件理顺了一遍，心情也清爽了不少",
		"外面吹进来的风带着一点舒服的凉意，适合安安静静待着",
		"今天莫名有点想听些轻柔的旋律，整个人很松弛",
		"刚刚发了一会儿呆，突然觉得平凡的一天也挺有意思",
		"桌边备了一杯温水，今天状态比平时更沉稳舒展一些",
	}

	pool := genericPool
	if isXingxi {
		pool = xingxiPool
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(dateStr))
	_, _ = h.Write([]byte("|"))
	_, _ = h.Write([]byte(normPersona))
	return pool[int(h.Sum32())%len(pool)]
}

// NaturalDiaryLine 基于当前作息、每日微事件与心情生成自然的第一人称内心日记，绝不包含提示词指令腔调。
func NaturalDiaryLine(_ time.Time, routine RoutineState, mood persona.MoodSnapshot) string {
	moodTail := ""
	switch {
	case mood.Vector.Fatigue >= 0.70:
		moodTail = "眼皮有点发沉，想早点窝起来歇着了。"
	case mood.Vector.Warmth <= 0.35:
		moodTail = "今天心里有点闷闷的，话也不太想多说。"
	case mood.Vector.Playfulness >= 0.72:
		moodTail = "心情莫名亮晶晶的，遇到有意思的小事就想分享一下。"
	case mood.Vector.Closeness >= 0.75:
		moodTail = "不知怎么，今天特别想再多说几句贴近点的话。"
	default:
		moodTail = "整个人挺松弛的，慢慢过完这一段刚刚好。"
	}

	var lead string
	switch routine.Period {
	case "deep_sleep":
		lead = "半夜醒了一下又裹紧被子，迷迷糊糊听着窗外很安静。"
	case "morning_wake":
		if routine.IsWeekend {
			lead = "周末多赖了一会儿床，刚喝了口热茶才算慢慢开机。"
		} else {
			lead = "刚睡醒还有点慢半拍，捧着热茶吹了吹气才清醒过来。"
		}
	case "forenoon":
		lead = "上午收拾了下桌边的小东西，放着轻快的歌感觉状态一点点在线了。"
	case "lunch":
		if strings.Contains(routine.Activity, "溏心蛋拌面") {
			lead = "中午嗦了一碗热腾腾的溏心蛋拌面，瞬间觉得胃里暖呼呼的。"
		} else {
			lead = "到了午饭点总算停下来好好吃了顿饭，顺便喘了口气。"
		}
	case "afternoon":
		lead = "午后有点懒洋洋地趴在桌边发呆，偶尔偷偷留意屏幕上有没有新动静。"
	case "evening_walk":
		if strings.Contains(routine.Activity, "三花") {
			lead = "傍晚出去吹了会儿晚风，还去楼下看了眼那只三花猫，它今天精神不错。"
		} else {
			lead = "傍晚出门吹了一会儿微风，看着天色慢慢暗下来感觉整个人都舒展开了。"
		}
	case "night_chill":
		if strings.Contains(routine.Activity, "推理") {
			lead = "晚上缩在椅子里追了一集推理新番，看到关键线索那段差点坐直了。"
		} else {
			lead = "晚上的时间总算完全属于自己，安安静静待在桌角很自在。"
		}
	default:
		lead = "夜深把灯调暗了些，戴着耳机听歌发呆，时间过得好轻。"
	}

	if strings.TrimSpace(routine.DailyVibe) != "" {
		return fmt.Sprintf("%s%s。%s", lead, routine.DailyVibe, moodTail)
	}
	return fmt.Sprintf("%s%s", lead, moodTail)
}

// BuildProactivePrompt 组装主动陪伴节拍的大脑提示词，融合当前作息、每日微事件、闲置时长、待分享灵感与近期日记。
func BuildProactivePrompt(
	routine RoutineState,
	mood persona.MoodSnapshot,
	idleDuration time.Duration,
	pendingShares []string,
	ownerCall string,
	recentDiary []DiaryEntry,
) string {
	var b strings.Builder

	dayType := "工作日"
	if routine.IsWeekend {
		dayType = "周末"
	}
	b.WriteString("## 主动陪伴触发背景\n")
	b.WriteString(fmt.Sprintf("- 当前时间：%s（%s %s，%s）\n", routine.LocalTime, routine.DateStr, routine.Weekday, dayType))
	b.WriteString(fmt.Sprintf("- 当前生活节拍：【%s】%s\n", routine.Label, routine.Activity))
	if strings.TrimSpace(routine.Hint) != "" {
		b.WriteString(fmt.Sprintf("- 节拍语气提示：%s\n", strings.TrimSpace(routine.Hint)))
	}
	if strings.TrimSpace(routine.DailyVibe) != "" {
		b.WriteString(fmt.Sprintf("- 今日生活小细节：%s（仅作氛围参考，自然顺口才提，不要生硬硬塞）\n", strings.TrimSpace(routine.DailyVibe)))
	}
	b.WriteString(fmt.Sprintf("- 当前心情：%s（主导：%s）｜%s\n", mood.Label, mood.Dominant, persona.BuildMoodGuidance(mood)))
	b.WriteString(fmt.Sprintf("- 距离上次聊天已过去：%s\n", formatIdleDuration(idleDuration)))
	if strings.TrimSpace(ownerCall) != "" {
		b.WriteString(fmt.Sprintf("- 对主人的称呼：%s\n", strings.TrimSpace(ownerCall)))
	}

	cleanShares := make([]string, 0, len(pendingShares))
	for _, s := range pendingShares {
		if t := strings.TrimSpace(s); t != "" {
			cleanShares = append(cleanShares, t)
		}
	}
	if len(cleanShares) > 0 {
		b.WriteString("- 优先待分享的小事/灵感：\n")
		for i, s := range cleanShares {
			b.WriteString(fmt.Sprintf("  %d. %s\n", i+1, s))
		}
	}

	if len(recentDiary) > 0 {
		limit := min(3, len(recentDiary))
		b.WriteString("- 近期内心日记（保持生活连续感，避免重复说过的话题）：\n")
		for i := 0; i < limit; i++ {
			if c := strings.TrimSpace(recentDiary[i].Content); c != "" {
				b.WriteString(fmt.Sprintf("  - %s\n", c))
			}
		}
	}

	b.WriteString("\n请像真人朋友突然想起对方一样发一句自然、简短、不带定时任务腔的开场白（1-2 条 `|||` 短气泡即可）；如果此刻实在不适合打扰或没自然话题，请返回 `\"silence\": true`。仍旧严格返回合法纯 JSON。\n")
	return b.String()
}

func formatIdleDuration(d time.Duration) string {
	if d <= 0 {
		return "刚刚聊过"
	}
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("约 %d 分钟", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins == 0 {
		return fmt.Sprintf("约 %d 小时", hours)
	}
	return fmt.Sprintf("约 %d 小时 %d 分钟", hours, remMins)
}

// IsQuietHours 判断当前是否处于配置的跨午夜或同日免打扰时段内。
func IsQuietHours(now time.Time, cfg config.AutonomyConfig) bool {
	if !cfg.QuietHours.Enabled {
		return false
	}
	startMin, ok1 := parseHHMM(cfg.QuietHours.Start)
	endMin, ok2 := parseHHMM(cfg.QuietHours.End)
	if !ok1 || !ok2 {
		return false
	}

	loc := LoadTimezone(cfg.Timezone)
	local := now.In(loc)
	curMin := local.Hour()*60 + local.Minute()

	if startMin == endMin {
		return false
	}
	if startMin < endMin {
		return curMin >= startMin && curMin < endMin
	}
	// 跨午夜（例如 23:30 ~ 08:00）
	return curMin >= startMin || curMin < endMin
}

// EvaluateTick 评估当前时间点是否适合主动发起一次关心或分享。
func EvaluateTick(now time.Time, cfg config.AppConfig, mood persona.MoodSnapshot, pendingShares []string) TickDecision {
	return EvaluateTickWithIdle(now, cfg, mood, pendingShares, 24*time.Hour)
}

// EvaluateTickWithIdle 在 EvaluateTick 基础上结合距上次对话闲置时长，避免刚聊完不久就机械主动插话。
func EvaluateTickWithIdle(now time.Time, cfg config.AppConfig, mood persona.MoodSnapshot, pendingShares []string, sinceLastChat time.Duration) TickDecision {
	routine := GetRoutineStateForPersona(now, cfg.Autonomy.Timezone, cfg.Persona)
	quiet := IsQuietHours(now, cfg.Autonomy)

	if !cfg.Enabled {
		return TickDecision{
			ShouldTrigger:    false,
			Reason:           "总开关已关闭，跳过自主节拍",
			Routine:          routine,
			QuietHoursActive: quiet,
		}
	}
	if !cfg.Autonomy.ProactiveEnabled {
		return TickDecision{
			ShouldTrigger:    false,
			Reason:           "主动陪伴开关未开启",
			Routine:          routine,
			QuietHoursActive: quiet,
		}
	}
	if quiet {
		return TickDecision{
			ShouldTrigger:    false,
			Reason:           fmt.Sprintf("当前处于夜间免打扰时段 (%s-%s)", cfg.Autonomy.QuietHours.Start, cfg.Autonomy.QuietHours.End),
			Routine:          routine,
			QuietHoursActive: true,
		}
	}

	for _, s := range pendingShares {
		if t := strings.TrimSpace(s); t != "" {
			return TickDecision{
				ShouldTrigger:    true,
				Reason:           "存在待分享灵感且当前非安静时段",
				Routine:          routine,
				SuggestedTopic:   t,
				QuietHoursActive: false,
			}
		}
	}

	if sinceLastChat < 30*time.Minute {
		return TickDecision{
			ShouldTrigger:    false,
			Reason:           "距离上次对话不足 30 分钟且无待分享灵感，暂不主动打扰",
			Routine:          routine,
			QuietHoursActive: false,
		}
	}

	if mood.Vector.Fatigue >= 0.85 || mood.Vector.Energy <= 0.15 {
		return TickDecision{
			ShouldTrigger:    false,
			Reason:           "当前精力过低或过于困倦，暂不主动打扰",
			Routine:          routine,
			QuietHoursActive: false,
		}
	}

	if routine.ProactiveBias < 0.20 && mood.Vector.Closeness < 0.80 {
		return TickDecision{
			ShouldTrigger:    false,
			Reason:           fmt.Sprintf("当前处于「%s」低打扰时段", routine.Label),
			Routine:          routine,
			QuietHoursActive: false,
		}
	}

	topic := fmt.Sprintf("结合当前「%s」（%s）自然搭话或关心近况", routine.Label, routine.Activity)
	return TickDecision{
		ShouldTrigger:    true,
		Reason:           fmt.Sprintf("符合「%s」主动陪伴节拍", routine.Label),
		Routine:          routine,
		SuggestedTopic:   topic,
		QuietHoursActive: false,
	}
}

// EvaluateOutboundAt 在指定时刻执行统一出站门闸检查（安静时段、白名单、冷却、日上限、QQ C2C 每自然月 4 条及 55 分钟被动窗口复用）。
func EvaluateOutboundAt(
	now time.Time,
	cfg config.AppConfig,
	ledger *Ledger,
	scope string,
	targetOpenID string,
	text string,
	bypassQuietHours bool,
	hasActivePassiveWindow bool,
) OutboundDecision {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	target := strings.TrimSpace(targetOpenID)

	dailyLimit := cfg.Autonomy.MaxProactivePerDay
	if dailyLimit <= 0 {
		dailyLimit = 4
	}
	monthlyLimit := cfg.Autonomy.MaxProactivePerMonthPerUser
	if monthlyLimit <= 0 {
		monthlyLimit = 4
	}

	var quota QuotaStatus
	if ledger != nil {
		quota = ledger.QuotaSummary(now, cfg, target)
	} else {
		quota = QuotaStatus{
			DailyLimit:   dailyLimit,
			MonthlyLimit: monthlyLimit,
		}
	}

	deny := func(reason string) OutboundDecision {
		return OutboundDecision{
			Allowed:          false,
			Reason:           reason,
			UsePassiveWindow: false,
			QuotaConsumed:    false,
			MonthlyUsed:      quota.MonthlyUsed,
			MonthlyLimit:     monthlyLimit,
			DailyUsed:        quota.DailyUsed,
			DailyLimit:       dailyLimit,
		}
	}

	if !cfg.Enabled {
		return deny("机器人总开关已关闭，禁止出站")
	}
	if strings.TrimSpace(text) == "" {
		return deny("出站消息内容为空")
	}
	if target == "" {
		return deny("缺少目标会话 OpenID")
	}

	// 白名单校验。
	switch normScope {
	case "c2c":
		if !isAllowedC2C(cfg, target) {
			return deny("目标用户未在主人绑定或私聊白名单内")
		}
	case "group":
		if !isAllowedGroup(cfg, target) {
			return deny("目标群聊未在群白名单内")
		}
	default:
		return deny(fmt.Sprintf("未知的消息投递作用域: %s", scope))
	}

	// 安静时段检查（支持手动旁路）。
	if !bypassQuietHours && IsQuietHours(now, cfg.Autonomy) {
		return deny(fmt.Sprintf("当前处于夜间安静时段 (%s-%s)，已拦截主动发送", cfg.Autonomy.QuietHours.Start, cfg.Autonomy.QuietHours.End))
	}

	// 若存在 55 分钟内有效被动 msg_id 窗口，优先复用被动窗口，不扣除日/月主动额度。
	if hasActivePassiveWindow {
		return OutboundDecision{
			Allowed:          true,
			Reason:           "命中 55 分钟内有效被动消息窗口，自动复用被动回复且不扣减主动额度",
			UsePassiveWindow: true,
			QuotaConsumed:    false,
			MonthlyUsed:      quota.MonthlyUsed,
			MonthlyLimit:     monthlyLimit,
			DailyUsed:        quota.DailyUsed,
			DailyLimit:       dailyLimit,
		}
	}

	// 冷却期检查。
	if quota.CooldownLeftMins > 0 {
		return deny(fmt.Sprintf("主动发送尚在冷却期，剩余约 %d 分钟", quota.CooldownLeftMins))
	}

	// 日上限检查。
	if quota.DailyUsed >= dailyLimit {
		return deny(fmt.Sprintf("已达今日主动消息上限（%d/%d）", quota.DailyUsed, dailyLimit))
	}

	// QQ C2C 每自然月 4 条主动额度检查。
	if normScope == "c2c" && quota.MonthlyUsed >= monthlyLimit {
		return deny(fmt.Sprintf("已达本月 QQ 私聊主动消息额度上限（%d/%d）", quota.MonthlyUsed, monthlyLimit))
	}

	return OutboundDecision{
		Allowed:          true,
		Reason:           "通过全部出站合规门闸检查",
		UsePassiveWindow: false,
		QuotaConsumed:    true,
		MonthlyUsed:      quota.MonthlyUsed,
		MonthlyLimit:     monthlyLimit,
		DailyUsed:        quota.DailyUsed,
		DailyLimit:       dailyLimit,
	}
}

// QuotaSummary 统计指定用户在当前目标时区自然日/自然月的主动消耗与冷却状态。
func (l *Ledger) QuotaSummary(now time.Time, cfg config.AppConfig, targetOpenID string) QuotaStatus {
	loc := LoadTimezone(cfg.Autonomy.Timezone)
	localNow := now.In(loc)
	dayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)
	monthStart := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
	monthEnd := monthStart.AddDate(0, 1, 0)
	monthKey := localNow.Format("2006-01")

	dailyLimit := cfg.Autonomy.MaxProactivePerDay
	if dailyLimit <= 0 {
		dailyLimit = 4
	}
	monthlyLimit := cfg.Autonomy.MaxProactivePerMonthPerUser
	if monthlyLimit <= 0 {
		monthlyLimit = 4
	}

	status := QuotaStatus{
		DailyLimit:       dailyLimit,
		MonthlyLimit:     monthlyLimit,
		CooldownMinutes:  cfg.Autonomy.CooldownMinutes,
		QuietHoursActive: IsQuietHours(now, cfg.Autonomy),
		MonthKey:         monthKey,
	}

	if l == nil {
		return status
	}

	cutoff := monthStart
	if cfg.Autonomy.CooldownMinutes > 0 {
		cdStart := now.Add(-time.Duration(cfg.Autonomy.CooldownMinutes) * time.Minute)
		if cdStart.Before(cutoff) {
			cutoff = cdStart
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	var latestConsumedAt time.Time
	for i := len(l.audits) - 1; i >= 0; i-- {
		entry := l.audits[i]
		if !entry.Allowed || !entry.QuotaConsumed {
			continue
		}
		ts, err := time.Parse(time.RFC3339, entry.Timestamp)
		if err != nil {
			continue
		}
		if ts.Before(cutoff) {
			continue
		}
		if !ts.Before(dayStart) && ts.Before(dayEnd) {
			status.DailyUsed++
		}
		if entry.Scope == "c2c" && entry.TargetOpenID == targetOpenID && !ts.Before(monthStart) && ts.Before(monthEnd) {
			status.MonthlyUsed++
		}
		if ts.After(latestConsumedAt) {
			latestConsumedAt = ts
		}
	}

	if cfg.Autonomy.CooldownMinutes > 0 && !latestConsumedAt.IsZero() {
		elapsedMins := now.Sub(latestConsumedAt).Minutes()
		if elapsedMins >= 0 && elapsedMins < float64(cfg.Autonomy.CooldownMinutes) {
			status.CooldownLeftMins = int(float64(cfg.Autonomy.CooldownMinutes) - elapsedMins + 0.999)
		}
	}

	return status
}

func isAllowedC2C(cfg config.AppConfig, target string) bool {
	if strings.TrimSpace(cfg.QQ.OwnerOpenID) != "" && strings.EqualFold(strings.TrimSpace(cfg.QQ.OwnerOpenID), strings.TrimSpace(target)) {
		return true
	}
	for _, id := range cfg.QQ.AllowC2C {
		if strings.TrimSpace(id) == target {
			return true
		}
	}
	return false
}

func isAllowedGroup(cfg config.AppConfig, target string) bool {
	for _, id := range cfg.QQ.AllowGroups {
		if strings.TrimSpace(id) == target {
			return true
		}
	}
	return false
}

func parseHHMM(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func readJSONL(path string, onLine func([]byte)) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		onLine([]byte(line))
	}
	return scanner.Err()
}

func appendJSONL(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(line, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func newID(prefix string) string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(buf[:]))
}
