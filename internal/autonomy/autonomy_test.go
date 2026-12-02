package autonomy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"geminipet/internal/config"
	"geminipet/internal/persona"
)

func shanghaiTime(year int, month time.Month, day, hour, min int) time.Time {
	return time.Date(year, month, day, hour, min, 0, 0, shanghaiFixedZone)
}

func TestRoutineAndEvaluateTick(t *testing.T) {
	noon := shanghaiTime(2026, 12, 1, 12, 15)
	rNoon := GetRoutineState(noon, "Asia/Shanghai")
	if rNoon.Period != "lunch" || !strings.Contains(rNoon.Activity, "溏心蛋拌面") {
		t.Fatalf("午间作息状态异常: %+v", rNoon)
	}

	night := shanghaiTime(2026, 12, 1, 23, 45)
	cfg := config.DefaultConfig()
	cfg.Autonomy.ProactiveEnabled = true
	mood := persona.MoodSnapshot{
		Vector: persona.MoodVector{Energy: 0.7, Warmth: 0.7, Closeness: 0.7},
		Label:  "温柔松弛",
	}

	// 夜间安静时段应拦截自主节拍。
	tickQuiet := EvaluateTick(night, cfg, mood, []string{"刚发现一首好听的歌"})
	if tickQuiet.ShouldTrigger || !tickQuiet.QuietHoursActive {
		t.Fatalf("夜间安静时段不应触发主动节拍: %+v", tickQuiet)
	}

	// 白天非安静时段存在待分享内容时应触发。
	afternoon := shanghaiTime(2026, 12, 1, 18, 0)
	tickDay := EvaluateTick(afternoon, cfg, mood, []string{"楼下三花猫今天居然蹭我裤脚了"})
	if !tickDay.ShouldTrigger || tickDay.SuggestedTopic == "" {
		t.Fatalf("傍晚存在待分享话题时应触发: %+v", tickDay)
	}
}

func TestOutboundGateCooldownMonthlyAndPassiveWindow(t *testing.T) {
	dir := t.TempDir()
	ledger, err := NewLedger(dir)
	if err != nil {
		t.Fatalf("NewLedger 失败: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.QQ.OwnerOpenID = "owner_01"
	cfg.Autonomy.CooldownMinutes = 60
	cfg.Autonomy.MaxProactivePerDay = 3
	cfg.Autonomy.MaxProactivePerMonthPerUser = 4

	// 1. 跨午夜安静时段拦截与旁路。
	lateNight := shanghaiTime(2026, 12, 1, 0, 30)
	dQuiet := EvaluateOutboundAt(lateNight, cfg, ledger, "c2c", "owner_01", "还没睡吗", false, false)
	if dQuiet.Allowed {
		t.Fatalf("跨午夜安静时段应拦截主动出站")
	}
	dBypass := EvaluateOutboundAt(lateNight, cfg, ledger, "c2c", "owner_01", "紧急提醒", true, false)
	if !dBypass.Allowed || !dBypass.QuotaConsumed {
		t.Fatalf("旁路安静时段应放行: %+v", dBypass)
	}

	// 2. 冷却期内拦截，但若存在 55 分钟被动窗口则自动复用放行且不扣主动额度。
	day1 := shanghaiTime(2026, 12, 2, 10, 0)
	d1 := EvaluateOutboundAt(day1, cfg, ledger, "c2c", "owner_01", "早安呀", false, false)
	if !d1.Allowed || !d1.QuotaConsumed {
		t.Fatalf("第 1 条主动消息应放行: %+v", d1)
	}
	if _, err := ledger.RecordOutbound(d1, "c2c", "owner_01", "早安呀", day1); err != nil {
		t.Fatalf("RecordOutbound 失败: %v", err)
	}

	dCooldown := EvaluateOutboundAt(day1.Add(20*time.Minute), cfg, ledger, "c2c", "owner_01", "补充一句", false, false)
	if dCooldown.Allowed {
		t.Fatalf("冷却期内应拦截主动消息: %+v", dCooldown)
	}

	dPassive := EvaluateOutboundAt(day1.Add(20*time.Minute), cfg, ledger, "c2c", "owner_01", "顺着刚才聊的说", false, true)
	if !dPassive.Allowed || !dPassive.UsePassiveWindow || dPassive.QuotaConsumed {
		t.Fatalf("命中 55 分钟被动窗口应免扣复用放行: %+v", dPassive)
	}
	if _, err := ledger.RecordOutbound(dPassive, "c2c", "owner_01", "被动窗口回复", day1.Add(20*time.Minute)); err != nil {
		t.Fatalf("RecordOutbound 被动窗口记录失败: %v", err)
	}

	// 3. 累计消耗满本月 4 条主动额度后（分不同天避免日上限干扰），第 5 条应被月额度拦截。
	for i, hourOffset := range []int{24, 48, 72} {
		ts := day1.Add(time.Duration(hourOffset) * time.Hour)
		dec := EvaluateOutboundAt(ts, cfg, ledger, "c2c", "owner_01", "日常问候", false, false)
		if !dec.Allowed {
			t.Fatalf("第 %d 次主动应放行: %+v", i+2, dec)
		}
		if _, err := ledger.RecordOutbound(dec, "c2c", "owner_01", "日常问候", ts); err != nil {
			t.Fatalf("记录第 %d 次出站失败: %v", i+2, err)
		}
	}

	ts5 := day1.Add(96 * time.Hour)
	dBlockedMonth := EvaluateOutboundAt(ts5, cfg, ledger, "c2c", "owner_01", "第5次主动", false, false)
	if dBlockedMonth.Allowed || dBlockedMonth.MonthlyUsed != 4 {
		t.Fatalf("本月已用满 4 次应拦截第 5 次主动: %+v", dBlockedMonth)
	}

	// 月额度满时若有被动窗口仍可复用回复。
	dPassiveAfterCap := EvaluateOutboundAt(ts5, cfg, ledger, "c2c", "owner_01", "回复你的消息", false, true)
	if !dPassiveAfterCap.Allowed || !dPassiveAfterCap.UsePassiveWindow || dPassiveAfterCap.QuotaConsumed {
		t.Fatalf("月额度满时命中被动窗口仍应放行: %+v", dPassiveAfterCap)
	}

	// 4. 跨自然月（2027-01）额度自动重置。
	nextMonth := shanghaiTime(2027, 1, 1, 10, 0)
	dNextMonth := EvaluateOutboundAt(nextMonth, cfg, ledger, "c2c", "owner_01", "新年快乐", false, false)
	if !dNextMonth.Allowed || dNextMonth.MonthlyUsed != 0 {
		t.Fatalf("跨自然月应重置本月配额: %+v", dNextMonth)
	}
}

func TestDiaryAndAuditStrictFileSeparation(t *testing.T) {
	dir := t.TempDir()
	ledger, err := NewLedger(dir)
	if err != nil {
		t.Fatalf("NewLedger 失败: %v", err)
	}

	if _, err := ledger.AddDiary("今天傍晚看到超漂亮的晚霞", []string{"晚霞", "日常"}, "温柔松弛"); err != nil {
		t.Fatalf("AddDiary 失败: %v", err)
	}
	if _, err := ledger.RecordAudit(AuditEntry{
		Kind:    "outbound",
		Detail:  "发送检查",
		Allowed: false,
		Reason:  "测试审计记录",
	}); err != nil {
		t.Fatalf("RecordAudit 失败: %v", err)
	}

	diaryRaw, err := os.ReadFile(filepath.Join(dir, diaryFileName))
	if err != nil {
		t.Fatalf("读取 diary.jsonl 失败: %v", err)
	}
	auditRaw, err := os.ReadFile(filepath.Join(dir, auditFileName))
	if err != nil {
		t.Fatalf("读取 autonomy_audit.jsonl 失败: %v", err)
	}

	if !strings.Contains(string(diaryRaw), "晚霞") || strings.Contains(string(diaryRaw), "测试审计记录") {
		t.Fatalf("diary.jsonl 文件内容隔离异常: %s", string(diaryRaw))
	}
	if !strings.Contains(string(auditRaw), "测试审计记录") || strings.Contains(string(auditRaw), "晚霞") {
		t.Fatalf("autonomy_audit.jsonl 文件内容隔离异常: %s", string(auditRaw))
	}

	// 验证持久化重载。
	reloaded, err := NewLedger(dir)
	if err != nil {
		t.Fatalf("重载 Ledger 失败: %v", err)
	}
	if len(reloaded.ListDiaries(10)) != 1 || len(reloaded.ListAudits(10)) != 1 {
		t.Fatalf("重载后日记或审计数量异常")
	}
}

func TestHasDiaryForDayPeriod(t *testing.T) {
	ledger, err := NewLedger(t.TempDir())
	if err != nil {
		t.Fatalf("NewLedger 失败: %v", err)
	}
	loc := LoadTimezone("Asia/Shanghai")
	t1 := time.Date(2026, 12, 1, 18, 10, 0, 0, loc)
	if ledger.HasDiaryForDayPeriod(t1, "Asia/Shanghai", "evening_walk") {
		t.Fatal("写入前不应存在当日期间日记")
	}
	if _, err := ledger.AddDiaryAt(t1, "出门喂小猫了", []string{"evening_walk"}, "温柔松弛"); err != nil {
		t.Fatalf("AddDiaryAt 失败: %v", err)
	}
	if !ledger.HasDiaryForDayPeriod(t1.Add(15*time.Minute), "Asia/Shanghai", "evening_walk") {
		t.Fatal("同日同时段应判定已写过日记")
	}
	if ledger.HasDiaryForDayPeriod(t1.Add(2*time.Hour), "Asia/Shanghai", "night_chill") {
		t.Fatal("不同作息时段不应被误判为已写过")
	}
	if ledger.HasDiaryForDayPeriod(t1.Add(24*time.Hour), "Asia/Shanghai", "evening_walk") {
		t.Fatal("次日同时段应允许重新记录")
	}
}

func TestListDiariesPage(t *testing.T) {
	ledger, err := NewLedger(t.TempDir())
	if err != nil {
		t.Fatalf("NewLedger 失败: %v", err)
	}

	// 空账本校验
	empty := ledger.ListDiariesPage(1, 10)
	if empty.Total != 0 || empty.TotalPages != 0 || empty.Page != 1 || empty.PageSize != 10 || empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("空账本分页结果异常: %+v", empty)
	}

	// 写入 25 条日记（1..25）
	base := shanghaiTime(2026, 12, 1, 9, 0)
	for i := 1; i <= 25; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		if _, err := ledger.AddDiaryAt(ts, fmt.Sprintf("第%02d条日记", i), []string{"日常"}, "温柔松弛"); err != nil {
			t.Fatalf("AddDiaryAt #%d 失败: %v", i, err)
		}
	}

	// 第 1 页（应为 25..16）
	p1 := ledger.ListDiariesPage(1, 10)
	if p1.Total != 25 || p1.TotalPages != 3 || p1.Page != 1 || len(p1.Items) != 10 {
		t.Fatalf("第 1 页元数据异常: %+v", p1)
	}
	if p1.Items[0].Content != "第25条日记" || p1.Items[9].Content != "第16条日记" {
		t.Fatalf("第 1 页内容顺序异常: first=%q last=%q", p1.Items[0].Content, p1.Items[9].Content)
	}

	// 第 2 页（应为 15..6）
	p2 := ledger.ListDiariesPage(2, 10)
	if p2.Page != 2 || len(p2.Items) != 10 || p2.Items[0].Content != "第15条日记" || p2.Items[9].Content != "第06条日记" {
		t.Fatalf("第 2 页内容异常: %+v", p2)
	}

	// 第 3 页（应为 5..1）
	p3 := ledger.ListDiariesPage(3, 10)
	if p3.Page != 3 || len(p3.Items) != 5 || p3.Items[0].Content != "第05条日记" || p3.Items[4].Content != "第01条日记" {
		t.Fatalf("第 3 页内容异常: %+v", p3)
	}

	// 页码越界自动夹紧
	clampedLow := ledger.ListDiariesPage(0, 10)
	if clampedLow.Page != 1 || clampedLow.Items[0].Content != "第25条日记" {
		t.Fatalf("page=0 未正确夹紧到第 1 页: %+v", clampedLow)
	}
	clampedHigh := ledger.ListDiariesPage(99, 10)
	if clampedHigh.Page != 3 || len(clampedHigh.Items) != 5 || clampedHigh.Items[0].Content != "第05条日记" {
		t.Fatalf("page=99 未正确夹紧到末页: %+v", clampedHigh)
	}

	// pageSize 归一化校验
	defaultSize := ledger.ListDiariesPage(1, 0)
	if defaultSize.PageSize != 20 || len(defaultSize.Items) != 20 || defaultSize.TotalPages != 2 {
		t.Fatalf("pageSize=0 未回退到 20: %+v", defaultSize)
	}
	cappedSize := ledger.ListDiariesPage(1, 500)
	if cappedSize.PageSize != 100 || len(cappedSize.Items) != 25 || cappedSize.TotalPages != 1 {
		t.Fatalf("pageSize=500 未截断到 100: %+v", cappedSize)
	}
}

func TestRoutineForPersonaWeekdayWeekendAndDailyVibe(t *testing.T) {
	// 2026-12-01 是周二（工作日），2026-12-05 是周六（周末）。
	tue := shanghaiTime(2026, 12, 1, 15, 0)
	sat := shanghaiTime(2026, 12, 5, 15, 0)

	rTue := GetRoutineStateForPersona(tue, "Asia/Shanghai", "xingxi")
	rTueAgain := GetRoutineStateForPersona(tue.Add(2*time.Hour), "Asia/Shanghai", "xingxi")
	rSat := GetRoutineStateForPersona(sat, "Asia/Shanghai", "xingxi")

	if rTue.DateStr != "2026-12-01" || rTue.Weekday != "周二" || rTue.IsWeekend {
		t.Fatalf("工作日作息元信息异常: %+v", rTue)
	}
	if rSat.DateStr != "2026-12-05" || rSat.Weekday != "周六" || !rSat.IsWeekend {
		t.Fatalf("周末作息元信息异常: %+v", rSat)
	}
	if rTue.DailyVibe == "" || rTue.DailyVibe != rTueAgain.DailyVibe {
		t.Fatalf("同日 DailyVibe 应确定性保持一致: %q vs %q", rTue.DailyVibe, rTueAgain.DailyVibe)
	}
	if rTue.Activity == rSat.Activity {
		t.Fatalf("工作日与周末午后活动应有所区分: %q", rTue.Activity)
	}

	// 非星汐角色应使用中性通用作息，不硬编码星汐专属物品。
	customNoon := GetRoutineStateForPersona(shanghaiTime(2026, 12, 5, 12, 10), "Asia/Shanghai", "luna")
	if customNoon.Period != "lunch" || customNoon.DailyVibe == "" {
		t.Fatalf("自定义角色午间作息异常: %+v", customNoon)
	}
	for _, leak := range []string{"溏心蛋拌面", "三花", "复古耳机", "City Pop", "推理"} {
		if strings.Contains(customNoon.Activity+customNoon.Hint+customNoon.DailyVibe, leak) {
			t.Fatalf("非星汐角色作息不应混入星汐专属设定 %q: %+v", leak, customNoon)
		}
	}
}

func TestNaturalDiaryLineAndBuildProactivePrompt(t *testing.T) {
	noon := shanghaiTime(2026, 12, 1, 12, 20)
	routine := GetRoutineState(noon, "Asia/Shanghai")
	mood := persona.MoodSnapshot{
		Vector:   persona.MoodVector{Energy: 0.72, Warmth: 0.80, Playfulness: 0.75, Closeness: 0.72},
		Label:    "元气满满",
		Dominant: "温柔",
	}

	diary := NaturalDiaryLine(noon, routine, mood)
	if diary == "" {
		t.Fatal("NaturalDiaryLine 不应为空")
	}
	for _, forbidden := range []string{"现在是", "说话会", "若被叫醒", "禁止", "必须返回", "JSON"} {
		if strings.Contains(diary, forbidden) {
			t.Fatalf("日记不应包含提示词指令腔 %q: %s", forbidden, diary)
		}
	}

	recent := []DiaryEntry{{Content: "昨晚听了老歌才睡"}}
	prompt := BuildProactivePrompt(routine, mood, 95*time.Minute, []string{"刚看到一只超圆的橘猫"}, "阿辰", recent)
	for _, needle := range []string{"2026-12-01", "周二", "工作日", "约 1 小时 35 分钟", "阿辰", "刚看到一只超圆的橘猫", "昨晚听了老歌才睡", routine.DailyVibe} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("BuildProactivePrompt 缺少关键内容 %q:\n%s", needle, prompt)
		}
	}
}

func TestEvaluateTickWithIdleAndCrossMonthQuota(t *testing.T) {
	afternoon := shanghaiTime(2026, 12, 1, 18, 0)
	cfg := config.DefaultConfig()
	cfg.Autonomy.ProactiveEnabled = true
	mood := persona.MoodSnapshot{
		Vector: persona.MoodVector{Energy: 0.72, Warmth: 0.75, Closeness: 0.72},
		Label:  "温柔松弛",
	}

	// 距离上次对话不足 30 分钟且无待分享时跳过。
	tooSoon := EvaluateTickWithIdle(afternoon, cfg, mood, nil, 15*time.Minute)
	if tooSoon.ShouldTrigger {
		t.Fatalf("闲置不足 30 分钟且无待分享时不应触发: %+v", tooSoon)
	}

	// 存在待分享时即使刚聊完不久也可触发（非安静时段）。
	hasShare := EvaluateTickWithIdle(afternoon, cfg, mood, []string{"刚好想起一件事"}, 10*time.Minute)
	if !hasShare.ShouldTrigger || hasShare.SuggestedTopic != "刚好想起一件事" {
		t.Fatalf("有待分享时应放行触发: %+v", hasShare)
	}

	// 闲置超过 30 分钟正常触发。
	idleOK := EvaluateTickWithIdle(afternoon, cfg, mood, nil, 45*time.Minute)
	if !idleOK.ShouldTrigger {
		t.Fatalf("闲置超过 30 分钟应触发: %+v", idleOK)
	}

	// 验证跨天日记提前终止扫描与跨月配额过滤准确性。
	ledger, err := NewLedger(t.TempDir())
	if err != nil {
		t.Fatalf("NewLedger 失败: %v", err)
	}
	dayPrev := shanghaiTime(2026, 11, 30, 18, 10)
	dayCurr := shanghaiTime(2026, 12, 1, 18, 10)
	if _, err := ledger.AddDiaryAt(dayPrev, "昨天的傍晚", []string{"evening_walk"}, "温柔松弛"); err != nil {
		t.Fatalf("AddDiaryAt 失败: %v", err)
	}
	if ledger.HasDiaryForDayPeriod(dayCurr, "Asia/Shanghai", "evening_walk") {
		t.Fatal("跨天旧日记不应命中当日查询")
	}

	cfg.QQ.OwnerOpenID = "owner_01"
	decPrev := OutboundDecision{Allowed: true, QuotaConsumed: true}
	if _, err := ledger.RecordOutbound(decPrev, "c2c", "owner_01", "11月消息", dayPrev); err != nil {
		t.Fatalf("RecordOutbound 失败: %v", err)
	}
	if _, err := ledger.RecordOutbound(decPrev, "c2c", "owner_01", "12月消息", dayCurr); err != nil {
		t.Fatalf("RecordOutbound 失败: %v", err)
	}
	q := ledger.QuotaSummary(dayCurr.Add(10*time.Minute), cfg, "owner_01")
	if q.DailyUsed != 1 || q.MonthlyUsed != 1 {
		t.Fatalf("跨月跨日配额统计异常: %+v", q)
	}

	// 即使账本末尾出现更早时间戳的乱序/回拨记录，也不得提前 break 漏计当日与当月配额和日记去重
	if _, err := ledger.AddDiaryAt(dayCurr.Add(5*time.Minute), "今日记录", []string{"forenoon"}, "平稳"); err != nil {
		t.Fatalf("AddDiaryAt 今日失败: %v", err)
	}
	if _, err := ledger.AddDiaryAt(dayPrev, "乱序旧日记", []string{"forenoon"}, "平稳"); err != nil {
		t.Fatalf("AddDiaryAt 旧日失败: %v", err)
	}
	if !ledger.HasDiaryForDayPeriod(dayCurr.Add(20*time.Minute), "Asia/Shanghai", "forenoon") {
		t.Fatal("乱序旧日记不应破坏 HasDiaryForDayPeriod 当日去重")
	}
	if _, err := ledger.RecordOutbound(decPrev, "c2c", "owner_01", "时钟回拨旧记录", dayPrev); err != nil {
		t.Fatalf("RecordOutbound 乱序旧记录失败: %v", err)
	}
	q2 := ledger.QuotaSummary(dayCurr.Add(15*time.Minute), cfg, "owner_01")
	if q2.DailyUsed != 1 || q2.MonthlyUsed != 1 {
		t.Fatalf("乱序旧记录不应漏计当日/当月配额: %+v", q2)
	}
}
