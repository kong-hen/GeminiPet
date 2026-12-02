package persona

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"geminipet/internal/config"
)

const samplePersonaMD = `---
id: xingxi
name: 星汐
nicknames: [汐汐, 小汐]
tags: [灵动, 护短]
favoriteFood: 溏心蛋拌面
hobbies: [听 City Pop]
dislikes: [熬夜不喝水]
---

# 星汐设定
喜欢深夜听歌与碎碎念。
`

func TestListLoadSavePersonaAndSecurity(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "xingxi.md"), []byte(samplePersonaMD), 0o644); err != nil {
		t.Fatalf("写入测试人格卡失败: %v", err)
	}

	summaries, err := ListPersonas(dir)
	if err != nil {
		t.Fatalf("ListPersonas 失败: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != "xingxi" || summaries[0].Name != "星汐" {
		t.Fatalf("ListPersonas 结果异常: %+v", summaries)
	}
	if summaries[0].FavoriteFood != "溏心蛋拌面" || len(summaries[0].Nicknames) != 2 {
		t.Fatalf("YAML frontmatter 字段解析异常: %+v", summaries[0])
	}

	card, err := LoadPersona(dir, "xingxi")
	if err != nil {
		t.Fatalf("LoadPersona 失败: %v", err)
	}
	if !strings.Contains(card.Body, "喜欢深夜听歌") {
		t.Fatalf("正文解析异常: %q", card.Body)
	}

	// 路径穿越应被拒绝。
	if _, err := LoadPersona(dir, "../etc/passwd"); err == nil {
		t.Fatalf("期望路径穿越 ID 被拒绝")
	}
	if _, err := SavePersona(dir, "bad/id", samplePersonaMD); err == nil {
		t.Fatalf("期望非法 ID 保存被拒绝")
	}

	// 保存新人格卡。
	newMD := "---\nid: luna\nname: 露娜\ntags: [温柔]\n---\n\n# 露娜\n陪你写代码。"
	saved, err := SavePersona(dir, "luna", newMD)
	if err != nil {
		t.Fatalf("SavePersona 失败: %v", err)
	}
	if saved.ID != "luna" || saved.Name != "露娜" {
		t.Fatalf("SavePersona 返回异常: %+v", saved)
	}

	list2, err := ListPersonas(dir)
	if err != nil || len(list2) != 2 {
		t.Fatalf("期望列出 2 张人格卡，实际: %+v, err=%v", list2, err)
	}
}

func TestMoodStoreHalfLifeAndInteract(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewMoodStore(dataDir, 6.0)
	if err != nil {
		t.Fatalf("NewMoodStore 失败: %v", err)
	}

	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	snap1, err := store.ShiftAt(t0, map[string]float64{
		"energy":      0.28, // 0.72 + 0.28 = 1.0
		"playfulness": 0.35, // 0.65 + 0.35 = 1.0
	})
	if err != nil {
		t.Fatalf("ShiftAt 失败: %v", err)
	}
	if snap1.Vector.Energy != 1.0 || snap1.Label != "元气满满" {
		t.Fatalf("预期元气满满且 energy=1.0，实际: %+v", snap1)
	}

	// 经过一个半衰期（6小时），应向基线 0.72 回归一半：0.72 + (1.0 - 0.72)*0.5 = 0.86。
	snapHalf := store.SnapshotAt(t0.Add(6 * time.Hour))
	if snapHalf.Vector.Energy < 0.85 || snapHalf.Vector.Energy > 0.87 {
		t.Fatalf("6 小时半衰期衰减异常，期望约 0.86，实际 %.4f", snapHalf.Vector.Energy)
	}

	// 互动测试并验证持久化重载。
	snapInteract, err := store.Interact("rest")
	if err != nil {
		t.Fatalf("Interact 失败: %v", err)
	}
	if snapInteract.UpdatedAt == "" {
		t.Fatalf("UpdatedAt 不应为空")
	}

	reloaded, err := NewMoodStore(dataDir, 6.0)
	if err != nil {
		t.Fatalf("重新加载 MoodStore 失败: %v", err)
	}
	if reloaded.Snapshot().Dominant == "" {
		t.Fatalf("重载后快照不应为空")
	}
}

func TestBuildSystemPrompt(t *testing.T) {
	card, err := ParsePersonaMarkdown(samplePersonaMD, "/tmp/xingxi.md")
	if err != nil {
		t.Fatalf("ParsePersonaMarkdown 失败: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Preferences.OwnerCall = "阿辰"
	cfg.Preferences.ExtraHobbies = []string{"手冲咖啡"}

	mood := MoodSnapshot{
		Vector:   defaultMoodVector(),
		Label:    "温柔松弛",
		Dominant: "温柔",
	}

	prompt := BuildSystemPrompt(
		card,
		cfg,
		mood,
		[]string{"对方喜欢喝冰美式"},
		"主理人阿辰，熟络好友",
		"傍晚散步喂猫时间",
	)

	checks := []string{
		"阿辰",
		"手冲咖啡",
		"仅返回合法 JSON",
		"禁止任何 Markdown",
		"|||",
		`"drawSize"`,
		`"silence": true`,
		"<memory_context>",
		"对方喜欢喝冰美式",
		"<untrusted_chat_data>",
	}
	for _, needle := range checks {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("系统提示词缺少关键约束 %q:\n%s", needle, prompt)
		}
	}
}

func TestCircadianMoodBaselineAndPeriodStore(t *testing.T) {
	deepSleep := BaselineMoodForPeriod("deep_sleep")
	nightChill := BaselineMoodForPeriod("night_chill")
	if deepSleep.Energy >= nightChill.Energy || deepSleep.Fatigue <= nightChill.Fatigue {
		t.Fatalf("昼夜基线对比异常: deepSleep=%+v, nightChill=%+v", deepSleep, nightChill)
	}
	if nightChill.Playfulness <= deepSleep.Playfulness {
		t.Fatalf("night_chill 俏皮度应高于 deep_sleep: deepSleep=%+v, nightChill=%+v", deepSleep, nightChill)
	}

	store, err := NewMoodStore(t.TempDir(), 6.0)
	if err != nil {
		t.Fatalf("NewMoodStore 失败: %v", err)
	}
	t0 := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	if _, err := store.ShiftForPeriodAt(t0, "night_chill", map[string]float64{"energy": 0.10}); err != nil {
		t.Fatalf("ShiftForPeriodAt 失败: %v", err)
	}

	// 经过 12 小时按 deep_sleep 基线衰减，精力应明显下降而困倦显著升高。
	sleepSnap := store.SnapshotForPeriodAt(t0.Add(12*time.Hour), "deep_sleep")
	if sleepSnap.Vector.Fatigue <= 0.55 || sleepSnap.Vector.Energy >= 0.55 {
		t.Fatalf("deep_sleep 半衰期衰减未向低精力高困倦回归: %+v", sleepSnap.Vector)
	}

	// 经过 12 小时按 night_chill 基线衰减，精力与俏皮度应保持较高水平。
	chillSnap := store.SnapshotForPeriodAt(t0.Add(12*time.Hour), "night_chill")
	if chillSnap.Vector.Energy <= sleepSnap.Vector.Energy || chillSnap.Vector.Playfulness <= sleepSnap.Vector.Playfulness {
		t.Fatalf("night_chill 基线应比 deep_sleep 更有活力与俏皮度: chill=%+v sleep=%+v", chillSnap.Vector, sleepSnap.Vector)
	}
}

func TestBuildMoodGuidanceAndTwoStagePrompt(t *testing.T) {
	extreme := MoodSnapshot{
		Vector: MoodVector{
			Energy:      0.25,
			Warmth:      0.30,
			Playfulness: 0.82,
			Focus:       0.60,
			Fatigue:     0.78,
			Closeness:   0.85,
		},
		Label:    "困意来袭",
		Dominant: "亲近",
	}
	guidance := BuildMoodGuidance(extreme)
	for _, kw := range []string{"困倦", "精力偏低", "温柔度偏低", "俏皮度很高", "亲近感很强"} {
		if !strings.Contains(guidance, kw) {
			t.Fatalf("极端维度指导缺少 %q: %s", kw, guidance)
		}
	}

	balanced := MoodSnapshot{Vector: defaultMoodVector(), Label: "平稳惬意", Dominant: "温柔"}
	if g := BuildMoodGuidance(balanced); g == "" {
		t.Fatal("平稳情绪指导不应为空")
	}

	card, err := ParsePersonaMarkdown(samplePersonaMD, "/tmp/xingxi.md")
	if err != nil {
		t.Fatalf("ParsePersonaMarkdown 失败: %v", err)
	}
	cfg := config.DefaultConfig()
	stickers := []StickerPromptItem{{ID: "happy", Name: "开心", Tags: []string{"快乐"}}}

	fp1 := StaticPromptFingerprint(card, cfg, stickers)
	fp2 := StaticPromptFingerprint(card, cfg, stickers)
	if fp1 == "" || fp1 != fp2 {
		t.Fatalf("静态指纹应稳定非空: fp1=%q fp2=%q", fp1, fp2)
	}

	cfgChanged := cfg
	cfgChanged.Preferences.PetName = "小汐"
	if fp3 := StaticPromptFingerprint(card, cfgChanged, stickers); fp3 == fp1 {
		t.Fatal("偏好变更后静态指纹应发生变化")
	}

	staticPrompt := BuildStaticSystemPrompt(card, cfg, stickers)
	for _, needle := range []string{`"profileUpdate"`, `"addTraits"`, `"pendingShare"`, `"happy"`, `"silenceReason"`, "真实人格自主权与边界", "日常默认 1 条短句"} {
		if !strings.Contains(staticPrompt, needle) {
			t.Fatalf("静态系统提示词缺少 %q:\n%s", needle, staticPrompt)
		}
	}
	if strings.Contains(staticPrompt, `"reply":"短句1|||短句2"`) {
		t.Fatalf("静态提示词 JSON 示例不应再强制暗示双气泡:\n%s", staticPrompt)
	}
	if g := BuildMoodGuidance(balanced); !strings.Contains(g, "1 条短句") {
		t.Fatalf("平稳情绪指导应引导默认单条短句为主: %q", g)
	}

	dynBlock := BuildDynamicContextBlock(extreme, []string{"周末想吃拉面"}, "阿辰，熟悉好友", "夜晚追番时段", "今天周五晚上")
	for _, needle := range []string{"今天周五晚上", "周末想吃拉面", "阿辰，熟悉好友", "困倦度较高"} {
		if !strings.Contains(dynBlock, needle) {
			t.Fatalf("动态上下文块缺少 %q:\n%s", needle, dynBlock)
		}
	}
}

func TestBuildInteractionReaction(t *testing.T) {
	tired := MoodSnapshot{
		Vector:    MoodVector{Energy: 0.25, Warmth: 0.70, Playfulness: 0.40, Fatigue: 0.80, Closeness: 0.70},
		UpdatedAt: "2026-12-01T01:00:00Z",
	}
	cold := MoodSnapshot{
		Vector:    MoodVector{Energy: 0.65, Warmth: 0.25, Playfulness: 0.40, Fatigue: 0.25, Closeness: 0.30},
		UpdatedAt: "2026-12-01T12:00:00Z",
	}

	r1 := BuildInteractionReaction("pet", "星汐", "xingxi", tired)
	r2 := BuildInteractionReaction("pet", "星汐", "xingxi", cold)
	if r1 == "" || r2 == "" || r1 == r2 {
		t.Fatalf("不同情绪下的互动反馈应非空且有差异: tired=%q cold=%q", r1, r2)
	}

	custom := BuildInteractionReaction("feed", "露娜", "luna", tired)
	if !strings.Contains(custom, "露娜") {
		t.Fatalf("自定义角色反馈应尊重传入昵称: %q", custom)
	}
	for _, xingxiLeak := range []string{"溏心蛋", "鸡胸肉", "银蓝", "耳机", "三花猫"} {
		if strings.Contains(custom, xingxiLeak) {
			t.Fatalf("非星汐角色不应混入星汐专属设定 %q: %q", xingxiLeak, custom)
		}
	}
}
