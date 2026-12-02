package humanizer

import (
	"strings"
	"testing"
)

func TestParseBrainOutput(t *testing.T) {
	// 1. 直接 JSON 解析。
	direct := `{"reply":"唔，刚喝完冰美式|||你今天忙完了吗","silence":false,"moodDelta":{"warmth":0.06},"newMemories":[{"kind":"event","content":"用户刚忙完项目","keywords":["项目"],"importance":0.7}],"diary":"晚上一起聊了会"}`
	out1 := ParseBrainOutput(direct)
	if out1.Silence || out1.UsedFallback || !strings.Contains(out1.Reply, "|||") {
		t.Fatalf("直接 JSON 解析异常: %+v", out1)
	}
	if len(out1.NewMemories) != 1 || out1.MoodDelta["warmth"] != 0.06 || out1.Diary == "" {
		t.Fatalf("结构化字段解析异常: %+v", out1)
	}

	// 2. 前后夹杂解释文本 + ```json 代码块。
	wrapped := "思考如下：\n```json\n{\"reply\":\"好家伙，真的假的\",\"silence\":false,\"moodDelta\":{\"playfulness\":0.05}}\n```\n以上。"
	out2 := ParseBrainOutput(wrapped)
	if out2.UsedFallback || out2.Silence || out2.Reply != "好家伙，真的假的" {
		t.Fatalf("代码块 JSON 提取异常: %+v", out2)
	}

	// 3. 明确 silence。
	outSilence := ParseBrainOutput(`{"reply":"","silence":true}`)
	if !outSilence.Silence || outSilence.Reply != "" {
		t.Fatalf("期望 silence=true: %+v", outSilence)
	}
	if !ParseBrainOutput("<silence>").Silence {
		t.Fatalf("期望 <silence> 解析为沉默")
	}
	plainSilenceWord := ParseBrainOutput("silence")
	if plainSilenceWord.Silence || plainSilenceWord.Reply != "silence" {
		t.Fatalf("裸英文单词 silence 不应被误判为沉默指令: %+v", plainSilenceWord)
	}

	// 4. 非 JSON 纯文本绝不吞成 silence。
	plain := "今天晚霞超好看的，我顺便还喂了楼下那只三花猫！"
	outPlain := ParseBrainOutput(plain)
	if outPlain.Silence || !outPlain.UsedFallback || outPlain.Reply != plain {
		t.Fatalf("纯文本降级不应被吞成 silence: %+v", outPlain)
	}

	// 5. JSON 中同时给出非空 reply 与异常 silence:true 时保住有效回复。
	contradictory := `{"reply":"我在呢，别慌","silence":true}`
	outFix := ParseBrainOutput(contradictory)
	if outFix.Silence || outFix.Reply != "我在呢，别慌" {
		t.Fatalf("非空有效回复不应被吞成 silence: %+v", outFix)
	}
}

func TestHumanizeReplyMarkdownAIClicheAndBubbles(t *testing.T) {
	raw := "## 小提醒\n作为AI，根据我的记忆，你今天还没喝水||| - **记得倒杯温水**|||- 别吃冷的|||第四段|||第五段"
	bubbles := HumanizeReply(raw, false, 3, 350, 1800)

	if len(bubbles) != 3 {
		t.Fatalf("期望上限合并为 3 个气泡，实际 %d: %+v", len(bubbles), bubbles)
	}

	joined := bubbles[0].Text + "\n" + bubbles[1].Text + "\n" + bubbles[2].Text
	for _, forbidden := range []string{"##", "**", "作为AI", "根据我的记忆"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("清洗后仍残留禁止内容 %q: %s", forbidden, joined)
		}
	}
	if strings.HasPrefix(bubbles[1].Text, "- ") || strings.HasPrefix(bubbles[2].Text, "- ") {
		t.Fatalf("后段列表前缀未被剥离: %+v", bubbles)
	}
	if !strings.Contains(bubbles[2].Text, "第四段") || !strings.Contains(bubbles[2].Text, "第五段") {
		t.Fatalf("超出气泡上限的尾部段落未被正确合并: %+v", bubbles[2])
	}
	for _, b := range bubbles {
		if b.TypingDelayMs < 350 || b.TypingDelayMs > 1800 {
			t.Fatalf("打字延迟超出范围 [350, 1800]: %+v", b)
		}
	}

	// silence=true 应返回空气泡列表。
	empty := HumanizeReply("随便写点啥", true, 4, 350, 1800)
	if len(empty) != 0 {
		t.Fatalf("silence=true 时应返回 0 条气泡，实际: %+v", empty)
	}
}

func TestParseBrainOutputStickerAndDrawPrompt(t *testing.T) {
	parsedStickerOnly := ParseBrainOutput(`{"reply":"","stickerId":"happy"}`)
	if parsedStickerOnly.Silence || parsedStickerOnly.StickerID != "happy" {
		t.Fatalf("仅发表情包不应误判为沉默: %+v", parsedStickerOnly)
	}

	parsedDraw := ParseBrainOutput(`{"reply":"等我画一张给你看看~","drawPrompt":"anime girl under starry night sky, cozy watercolor","drawSize":"1536x1024","stickerId":"curious"}`)
	if parsedDraw.Silence || parsedDraw.DrawPrompt == "" || parsedDraw.DrawSize != "1536x1024" || parsedDraw.StickerID != "curious" {
		t.Fatalf("未能正确提取 drawPrompt / drawSize / stickerId: %+v", parsedDraw)
	}

	parsedPos := ParseBrainOutput(`{"reply":"好开心！","affinityDelta":8,"affinityReason":"主动分享了喜欢的新番"}`)
	if parsedPos.AffinityDelta != 8 || parsedPos.AffinityReason != "主动分享了喜欢的新番" {
		t.Fatalf("正向好感解析失败: %+v", parsedPos)
	}

	parsedNeg := ParseBrainOutput(`{"reply":"别这样说话了。","affinityDelta":-14.5,"affinityReason":"连续敷衍且语气冒犯"}`)
	if parsedNeg.AffinityDelta != -14.5 || parsedNeg.AffinityReason != "连续敷衍且语气冒犯" {
		t.Fatalf("负向好感解析失败: %+v", parsedNeg)
	}
}

func TestParseBrainOutputProfileUpdateAndPendingShare(t *testing.T) {
	raw := `{"reply":"记下啦|||回头再聊","profileUpdate":{"nickname":"阿辰","addTraits":["熬夜党"," 冰美式爱好者 ",""],"notes":"近期在赶方案"},"pendingShare":"刚发现一首老 City Pop 很适合深夜听"}`
	out := ParseBrainOutput(raw)
	if out.ProfileUpdate == nil {
		t.Fatal("ProfileUpdate 不应为 nil")
	}
	if out.ProfileUpdate.Nickname != "阿辰" || len(out.ProfileUpdate.AddTraits) != 2 || out.ProfileUpdate.AddTraits[1] != "冰美式爱好者" || out.ProfileUpdate.Notes != "近期在赶方案" {
		t.Fatalf("ProfileUpdate 解析异常: %+v", out.ProfileUpdate)
	}
	if out.PendingShare != "刚发现一首老 City Pop 很适合深夜听" {
		t.Fatalf("PendingShare 解析异常: %q", out.PendingShare)
	}

	// 空 profileUpdate 不应产生无效结构体。
	emptyUpdate := ParseBrainOutput(`{"reply":"嗯嗯","profileUpdate":{"nickname":"","addTraits":[],"notes":""},"pendingShare":""}`)
	if emptyUpdate.ProfileUpdate != nil {
		t.Fatalf("全空 profileUpdate 应归一化为 nil: %+v", emptyUpdate.ProfileUpdate)
	}
}

func TestSanitizeAntiLeakAndGracefulBubbleMerge(t *testing.T) {
	raw := `*歪头笑*（轻轻笑了一声）首先，记得去买奶茶（三分糖去冰）。其次，别忘带伞|||（叹气）另外，需要注意的是，明天早点睡。总的来说，今天还不错(smiles)`
	bubbles := HumanizeReply(raw, false, 4, 350, 1800)
	if len(bubbles) != 2 {
		t.Fatalf("期望清洗后得到 2 条气泡，实际 %d: %+v", len(bubbles), bubbles)
	}
	joined := bubbles[0].Text + "\n" + bubbles[1].Text
	for _, leaked := range []string{"*歪头笑*", "轻轻笑了一声", "首先，", "其次，", "叹气", "另外，", "需要注意的是，", "总的来说，", "(smiles)"} {
		if strings.Contains(joined, leaked) {
			t.Fatalf("仍残留防穿帮违和文本 %q: %s", leaked, joined)
		}
	}
	if !strings.Contains(bubbles[0].Text, "（三分糖去冰）") {
		t.Fatalf("正常括号补充说明不应被误删: %q", bubbles[0].Text)
	}

	// 验证超出气泡上限时，短气泡平滑合并且不生成大段换行墙。
	many := "好的|||等下|||我去倒杯水|||顺便拿橘子|||马上回来"
	merged := HumanizeReply(many, false, 3, 350, 1800)
	if len(merged) != 3 {
		t.Fatalf("期望合并为 3 个气泡，实际 %d: %+v", len(merged), merged)
	}
	for _, b := range merged {
		if strings.Contains(b.Text, "\n") {
			t.Fatalf("短气泡合并应避免生成多余换行墙: %+v", merged)
		}
	}
}

func TestHumanizeReplyDeterminismAndWithMood(t *testing.T) {
	msg := "好家伙|||这波操作我是真服了"
	b1 := HumanizeReply(msg, false, 4, 350, 1800)
	b2 := HumanizeReply(msg, false, 4, 350, 1800)
	if len(b1) != len(b2) || b1[0].TypingDelayMs != b2[0].TypingDelayMs || b1[1].TypingDelayMs != b2[1].TypingDelayMs {
		t.Fatalf("HumanizeReply 应保持确定性: %+v vs %+v", b1, b2)
	}

	// 验证极端精力/困倦调制下延迟仍严格在合法边界内。
	for i := 0; i < 20; i++ {
		tired := HumanizeReplyWithMood(msg, false, 4, 350, 1800, 0.1, 0.95)
		energetic := HumanizeReplyWithMood(msg, false, 4, 350, 1800, 0.95, 0.05)
		for _, b := range append(tired, energetic...) {
			if b.TypingDelayMs < 350 || b.TypingDelayMs > 1800 {
				t.Fatalf("HumanizeReplyWithMood 延迟越界: %+v", b)
			}
		}
	}
}

func TestStripItalicOrRPStarsPreservesMathAndEmphasis(t *testing.T) {
	bubbles := HumanizeReply("算一下 2*3*4 还有 a*b*c，我*真的*不是故意的*歪头笑*", false, 4, 350, 1800)
	if len(bubbles) != 1 {
		t.Fatalf("期望 1 条气泡，实际 %+v", bubbles)
	}
	got := bubbles[0].Text
	if !strings.Contains(got, "2*3*4") || !strings.Contains(got, "a*b*c") {
		t.Fatalf("数学/通配符星号被误删: %q", got)
	}
	if !strings.Contains(got, "我真的不是故意的") {
		t.Fatalf("普通斜体强调正文不应被误删: %q", got)
	}
	if strings.Contains(got, "歪头笑") {
		t.Fatalf("星号舞台动作应被剥离: %q", got)
	}
}

func TestParseBrainOutputSilenceReason(t *testing.T) {
	silent := ParseBrainOutput("{\"reply\":\"\",\"silence\":true,\"silenceReason\":\"  裹着被子睡熟了，\\n没听见手机响  \"}")
	if !silent.Silence || silent.SilenceReason != "裹着被子睡熟了， 没听见手机响" {
		t.Fatalf("沉默原因解析或单行规整失败: %+v", silent)
	}

	// 有正文回复时必须强制非沉默且清空 silenceReason。
	nonSilent := ParseBrainOutput(`{"reply":"嗯在呢","silence":true,"silenceReason":"误填的原因"}`)
	if nonSilent.Silence || nonSilent.SilenceReason != "" {
		t.Fatalf("非沉默回复不应携带 silenceReason: %+v", nonSilent)
	}
}
