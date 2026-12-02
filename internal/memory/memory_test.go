package memory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTokenizeChineseAndEnglish(t *testing.T) {
	toks := Tokenize("深夜听 City Pop 和溏心蛋")
	for _, want := range []string{"深", "夜", "深夜", "听", "city", "pop", "溏", "心", "蛋", "溏心", "心蛋"} {
		if !slices.Contains(toks, want) {
			t.Fatalf("分词结果缺少 %q，实际: %v", want, toks)
		}
	}
}

func TestRememberConflictSupersedeForgetRestore(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	f1, err := store.Remember(RememberInput{
		Kind:       "preference",
		Content:    "用户每天早上喝热美式咖啡",
		Keywords:   []string{"咖啡", "美式"},
		Importance: 0.8,
	})
	if err != nil {
		t.Fatalf("Remember f1 失败: %v", err)
	}

	// 同类别但主题无关，不应触发覆盖。
	fOther, err := store.Remember(RememberInput{
		Kind:       "preference",
		Content:    "用户晚上喜欢听 City Pop 黑胶",
		Keywords:   []string{"音乐", "City Pop"},
		Importance: 0.7,
	})
	if err != nil {
		t.Fatalf("Remember fOther 失败: %v", err)
	}

	// 同类别且主题冲突（咖啡/美式），应将 f1 标为 obsolete 并填 SupersededBy。
	f2, err := store.Remember(RememberInput{
		Kind:       "preference",
		Content:    "用户改喝冰乌龙茶，已经戒掉美式咖啡了",
		Keywords:   []string{"乌龙茶", "美式"},
		Importance: 0.9,
	})
	if err != nil {
		t.Fatalf("Remember f2 失败: %v", err)
	}

	obsoleteList, err := store.List(StatusObsolete, "", 10)
	if err != nil {
		t.Fatalf("List obsolete 失败: %v", err)
	}
	if len(obsoleteList) != 1 || obsoleteList[0].ID != f1.ID || obsoleteList[0].SupersededBy != f2.ID {
		t.Fatalf("期望 f1 被 f2 取代，实际 obsoleteList=%+v", obsoleteList)
	}

	activeList, err := store.List(StatusActive, "", 10)
	if err != nil || len(activeList) != 2 {
		t.Fatalf("期望 2 条 active 记忆（fOther 与 f2），实际: %+v, err=%v", activeList, err)
	}

	// 软遗忘与恢复。
	forgotten, err := store.Forget(fOther.ID)
	if err != nil || forgotten.Status != StatusForgotten {
		t.Fatalf("Forget 失败: %+v, err=%v", forgotten, err)
	}
	restored, err := store.Restore(fOther.ID)
	if err != nil || restored.Status != StatusActive {
		t.Fatalf("Restore 失败: %+v, err=%v", restored, err)
	}
}

func TestRecallBM25AndEbbinghaus(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	tOld := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	fOld, err := store.RememberAt(tOld, RememberInput{
		Kind:       "event",
		Content:    "楼下花坛里那只三花猫很喜欢吃冻干",
		Keywords:   []string{"三花猫", "冻干"},
		Importance: 0.7,
	})
	if err != nil {
		t.Fatalf("RememberAt fOld 失败: %v", err)
	}
	fNew, err := store.RememberAt(tNew, RememberInput{
		Kind:       "event",
		Content:    "昨晚在巷口又遇到一只粘人的三花猫",
		Keywords:   []string{"三花猫", "巷口"},
		Importance: 0.7,
	})
	if err != nil {
		t.Fatalf("RememberAt fNew 失败: %v", err)
	}

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	recalled, err := store.RecallAt(now, "三花猫", 2)
	if err != nil {
		t.Fatalf("RecallAt 失败: %v", err)
	}
	if len(recalled) != 2 {
		t.Fatalf("期望召回 2 条，实际 %d", len(recalled))
	}
	// 更近的记忆保留度更高，应排在前面。
	if recalled[0].ID != fNew.ID || recalled[1].ID != fOld.ID {
		t.Fatalf("艾宾浩斯排序异常，期望 [%s, %s]，实际 [%s, %s]", fNew.ID, fOld.ID, recalled[0].ID, recalled[1].ID)
	}
	if recalled[0].RecallCount != 1 {
		t.Fatalf("召回次数应递增为 1，实际 %d", recalled[0].RecallCount)
	}

	// 持久化验证：重新打开 Store 检查 RecallCount 已落盘。
	reloaded, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("重载 Store 失败: %v", err)
	}
	list, _ := reloaded.List(StatusActive, "巷口", 5)
	if len(list) == 0 || list[0].RecallCount != 1 {
		t.Fatalf("重载后 RecallCount 未持久化: %+v", list)
	}
}

func TestConversationShortContextAndConsolidate(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	msgs := []ConversationMessage{
		{Channel: "qq_c2c", PeerID: "u100", SenderID: "u100", SenderName: "阿辰", Direction: "in", Text: "我喜欢吃溏心蛋拌面，最近加班好累"},
		{Channel: "qq_c2c", PeerID: "u100", SenderID: "xingxi", SenderName: "星汐", Direction: "out", Text: "那今晚早点收工呀"},
		{Channel: "qq_c2c", PeerID: "u100", SenderID: "u100", SenderName: "阿辰", Direction: "in", Text: "而且我不吃香菜，以后叫我辰哥就好"},
	}
	for _, m := range msgs {
		if _, err := store.AppendMessage(m); err != nil {
			t.Fatalf("AppendMessage 失败: %v", err)
		}
	}

	peerKey := "qq_c2c__u100"
	expanded := store.ContextForShortReply(peerKey, "嗯嗯")
	if !strings.Contains(expanded, "香菜") || !strings.Contains(expanded, "嗯嗯") {
		t.Fatalf("短句上下文展开异常: %q", expanded)
	}

	longQuery := store.ContextForShortReply(peerKey, "今天晚上我们去吃刚出锅的拉面好不好")
	if strings.Contains(longQuery, "嗯嗯") || !strings.Contains(longQuery, "拉面") {
		t.Fatalf("长句不应被无关上下文篡改: %q", longQuery)
	}

	prof, ok := store.GetProfile("u100")
	if !ok || prof.MessageCount != 2 || prof.DisplayName != "阿辰" {
		t.Fatalf("人物画像更新异常: ok=%v, prof=%+v", ok, prof)
	}

	// 阈值未达到时跳过巩固。
	skipRes, err := store.Consolidate(peerKey, 10)
	if err != nil || skipRes.ProcessedMessages != 0 {
		t.Fatalf("未达阈值不应巩固: %+v, err=%v", skipRes, err)
	}

	// 达到阈值执行巩固。
	conRes, err := store.Consolidate(peerKey, 3)
	if err != nil {
		t.Fatalf("Consolidate 失败: %v", err)
	}
	if conRes.ProcessedMessages != 3 || conRes.CreatedFacts < 2 {
		t.Fatalf("巩固提取事实数量不足: %+v", conRes)
	}

	// 再次调用不应重复处理同一批消息。
	conRes2, err := store.Consolidate(peerKey, 1)
	if err != nil || conRes2.ProcessedMessages != 0 {
		t.Fatalf("游标未生效导致重复巩固: %+v, err=%v", conRes2, err)
	}

	profAfter, _ := store.GetProfile("u100")
	if len(profAfter.Preferences) == 0 {
		t.Fatalf("巩固后人物偏好列表应被丰富: %+v", profAfter)
	}
}

func TestAppendMessageNormalizeTimestampAndListProfilesOrder(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	appended, err := store.AppendMessage(ConversationMessage{
		Channel:    "qq_c2c",
		PeerID:     "u-tz",
		SenderID:   "u-tz",
		SenderName: "QQ好友",
		Direction:  "in",
		Text:       "晚安",
		Timestamp:  "2026-12-01T21:43:43+08:00",
	})
	if err != nil {
		t.Fatalf("AppendMessage 失败: %v", err)
	}
	if appended.Timestamp != "2026-12-01T13:43:43Z" {
		t.Fatalf("AppendMessage 应将 +08:00 标准化为 UTC，实际 %q", appended.Timestamp)
	}

	// 写入混合时区的时间戳验证 ListProfiles 按真实时间降序排序
	if _, err := store.UpsertProfile(PersonProfile{
		PersonID:          "qq_old_tz",
		DisplayName:       "旧互动QQ",
		LastInteractionAt: "2026-12-01T21:43:43+08:00",
	}); err != nil {
		t.Fatalf("UpsertProfile 失败: %v", err)
	}
	if _, err := store.UpsertProfile(PersonProfile{
		PersonID:          "desktop_new_utc",
		DisplayName:       "新互动桌面",
		LastInteractionAt: "2026-12-01T13:46:47Z",
	}); err != nil {
		t.Fatalf("UpsertProfile 失败: %v", err)
	}

	profiles := store.ListProfiles()
	if len(profiles) < 2 {
		t.Fatalf("预期至少 2 个档案，实际 %d", len(profiles))
	}
	if profiles[0].PersonID != "desktop_new_utc" {
		t.Fatalf("期望真实时间更晚的 desktop_new_utc (13:46Z / 21:46+08) 排第一，实际 %+v", profiles)
	}
}

func TestPerPersonMemoryIsolationAndAffinity(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	now := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)

	// 用户 A 喜欢喝冰美式，用户 B 讨厌咖啡只喝奶茶：互不触发冲突取代。
	fA, err := store.RememberAt(now, RememberInput{
		PersonID:   "qq:userA",
		Kind:       "preference",
		Content:    "用户A超喜欢喝冰美式咖啡",
		Keywords:   []string{"咖啡", "美式"},
		Importance: 0.85,
	})
	if err != nil {
		t.Fatalf("写入用户 A 记忆失败: %v", err)
	}
	fB, err := store.RememberAt(now, RememberInput{
		PersonID:   "qq:userB",
		Kind:       "preference",
		Content:    "用户B完全不喝咖啡只喝生椰奶茶",
		Keywords:   []string{"咖啡", "奶茶"},
		Importance: 0.85,
	})
	if err != nil {
		t.Fatalf("写入用户 B 记忆失败: %v", err)
	}

	listActive, err := store.List(StatusActive, "", 20)
	if err != nil || len(listActive) != 2 {
		t.Fatalf("不同用户的相反偏好不应互相淘汰，期望 2 条 active，实际 %d (a=%s b=%s)", len(listActive), fA.ID, fB.ID)
	}

	// 按人召回隔离：查用户 A 看不到 B；查用户 B 看不到 A。
	resA, err := store.RecallForPersonAt(now, "qq:userA", "咖啡 奶茶", 5)
	if err != nil || len(resA) != 1 || resA[0].PersonID != "qq:userA" {
		t.Fatalf("RecallForPersonAt(qq:userA) 隔离失败: %+v err=%v", resA, err)
	}
	resB, err := store.RecallForPersonAt(now, "qq:userB", "咖啡 奶茶", 5)
	if err != nil || len(resB) != 1 || resB[0].PersonID != "qq:userB" {
		t.Fatalf("RecallForPersonAt(qq:userB) 隔离失败: %+v err=%v", resB, err)
	}

	// 验证每个人独立好感：主人初始 +60，userA 上升至很喜欢，userB 降至有点反感/非常讨厌。
	pOwner, err := store.EnsureProfile("owner", "owner", "主人", "主人")
	if err != nil || pOwner.Affinity != 60 || pOwner.AttitudeLabel != "很喜欢" {
		t.Fatalf("主人初始好感异常: %+v err=%v", pOwner, err)
	}
	pA, err := store.AdjustAffinityAt(now, "qq:userA", 52, "夸了星汐还投喂抹茶千层")
	if err != nil || pA.Affinity != 52 || pA.AttitudeLabel != "很喜欢" {
		t.Fatalf("userA 好感上升异常: %+v err=%v", pA, err)
	}
	pB, err := store.AdjustAffinityAt(now, "qq:userB", -65, "反复发敷衍句号并语气很冲")
	if err != nil || pB.Affinity != -65 || pB.AttitudeLabel != "非常讨厌" {
		t.Fatalf("userB 好感下降异常: %+v err=%v", pB, err)
	}

	// 确认持久化后重载依然严格隔离。
	reloaded, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("重载 NewStore 失败: %v", err)
	}
	pA2, okA := reloaded.GetProfile("qq:userA")
	pB2, okB := reloaded.GetProfile("qq:userB")
	if !okA || !okB || pA2.AttitudeLabel != "很喜欢" || pB2.AttitudeLabel != "非常讨厌" {
		t.Fatalf("重载后好感状态丢失: A=%+v B=%+v", pA2, pB2)
	}
}

func TestSingleBroadKeywordDoesNotConflictAndStableProfileSort(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	// 1. 同一人的两条同分类喜好仅共享一个泛关键词“周末”，但无变更语义且核心主题不同，不得互相覆写
	f1, err := store.Remember(RememberInput{
		PersonID: "owner",
		Kind:     "preference",
		Content:  "周末喜欢去湖边公园晒太阳散步",
		Keywords: []string{"周末", "公园"},
	})
	if err != nil {
		t.Fatalf("Remember f1 失败: %v", err)
	}
	f2, err := store.Remember(RememberInput{
		PersonID: "owner",
		Kind:     "preference",
		Content:  "周末喜欢在家里看悬疑推理电影",
		Keywords: []string{"周末", "电影"},
	})
	if err != nil {
		t.Fatalf("Remember f2 失败: %v", err)
	}
	active, err := store.List(StatusActive, "", 10)
	if err != nil || len(active) != 2 {
		t.Fatalf("两条不冲突的周末喜好不应互相淘汰 (f1=%s f2=%s): %+v err=%v", f1.ID, f2.ID, active, err)
	}

	// 2. LastInteractionAt 相同时，ListProfiles 应按 PersonID 稳定升序排序，每次调用结果一致
	sameTS := "2026-12-01T14:00:00Z"
	_, _ = store.UpsertProfile(PersonProfile{PersonID: "qq:z", LastInteractionAt: sameTS})
	_, _ = store.UpsertProfile(PersonProfile{PersonID: "qq:a", LastInteractionAt: sameTS})
	_, _ = store.UpsertProfile(PersonProfile{PersonID: "qq:m", LastInteractionAt: sameTS})

	for i := 0; i < 10; i++ {
		profs := store.ListProfiles()
		if len(profs) != 3 || profs[0].PersonID != "qq:a" || profs[1].PersonID != "qq:m" || profs[2].PersonID != "qq:z" {
			t.Fatalf("相同互动时间下 ListProfiles 排序不稳定: %+v", profs)
		}
	}
}

func TestMergeIntoOwnerMergesProfilesFactsAndConversations(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	openID := "5E70AE94095C64C1054742E3DB260906"

	// 场景 A：同时存在 owner、裸 openId、小写 qq:<openId> 与无关好友 qq:other-friend
	_, _ = store.UpsertProfile(PersonProfile{
		PersonID:          "owner",
		Role:              "owner",
		DisplayName:       "主人",
		Relationship:      "主人",
		Traits:            []string{"桌面常见"},
		Preferences:       []string{"热茶"},
		Affinity:          50,
		AttitudeLabel:     AffinityToLabel(50),
		AffinityReason:    "面板手动降低好感",
		AffinityUpdatedAt: "2026-12-01T15:05:59Z",
		LastInteractionAt: "2026-12-01T15:10:48Z",
		MessageCount:      3,
	})
	_, _ = store.UpsertProfile(PersonProfile{
		PersonID:          openID,
		Role:              "friend",
		DisplayName:       "KongHen02",
		Relationship:      "朋友",
		Traits:            []string{"爱拍照"},
		Preferences:       []string{"黑咖啡"},
		Notes:             "QQ 绑前旧档案",
		Affinity:          100,
		AttitudeLabel:     AffinityToLabel(100),
		AffinityReason:    "面板手动增进好感",
		AffinityUpdatedAt: "2026-12-01T15:06:08Z",
		LastInteractionAt: "2026-12-01T21:44:55+08:00",
		MessageCount:      3,
	})
	_, _ = store.UpsertProfile(PersonProfile{
		PersonID:          "qq:" + strings.ToLower(openID),
		Role:              "friend",
		DisplayName:       "KongHen02",
		Relationship:      "朋友",
		Preferences:       []string{"热茶", "散步"},
		Affinity:          20,
		AttitudeLabel:     AffinityToLabel(20),
		AffinityReason:    "较早记录",
		AffinityUpdatedAt: "2026-12-01T14:00:00Z",
		LastInteractionAt: "2026-12-01T14:00:00Z",
		MessageCount:      2,
	})
	_, _ = store.UpsertProfile(PersonProfile{
		PersonID:          "qq:other-friend",
		Role:              "friend",
		DisplayName:       "路人甲",
		Relationship:      "朋友",
		Affinity:          10,
		LastInteractionAt: "2026-12-01T12:00:00Z",
		MessageCount:      1,
	})

	if _, err := store.Remember(RememberInput{
		PersonID: openID,
		Kind:     "preference",
		Content:  "主人喜欢晚间喝热可可",
		Keywords: []string{"可可"},
	}); err != nil {
		t.Fatalf("Remember openID 失败: %v", err)
	}
	if _, err := store.Remember(RememberInput{
		PersonID: "qq:" + strings.ToLower(openID),
		Kind:     "fact",
		Content:  "主人养了一只三花猫",
		Keywords: []string{"三花猫"},
	}); err != nil {
		t.Fatalf("Remember qq:lower 失败: %v", err)
	}
	if _, err := store.Remember(RememberInput{
		PersonID: "qq:other-friend",
		Kind:     "fact",
		Content:  "路人甲喜欢打羽毛球",
		Keywords: []string{"羽毛球"},
	}); err != nil {
		t.Fatalf("Remember other-friend 失败: %v", err)
	}

	// 在对话流水中预埋历史旧 senderId（含可被 Consolidate 提取的喜好句子）
	convPath := filepath.Join(dir, "conversations", "qq_c2c__"+openID+".jsonl")
	rawConv := strings.Join([]string{
		`{"id":"m1","channel":"qq_c2c","peerId":"` + openID + `","senderId":"` + openID + `","senderName":"KongHen02","direction":"in","text":"我最近喜欢吃草莓蛋糕","timestamp":"2026-12-01T10:00:00Z"}`,
		`{"id":"m2","channel":"qq_c2c","peerId":"` + openID + `","senderId":"pet","senderName":"星汐","direction":"out","text":"记下来啦","timestamp":"2026-12-01T10:00:05Z"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(convPath, []byte(rawConv), 0o644); err != nil {
		t.Fatalf("写入测试对话流水失败: %v", err)
	}

	res, err := store.MergeIntoOwner(openID, "")
	if err != nil {
		t.Fatalf("MergeIntoOwner 失败: %v", err)
	}
	if res.MergedProfiles != 2 || res.RewrittenFacts != 2 || res.RewrittenConversations != 1 {
		t.Fatalf("合并计数不符合预期: %+v", res)
	}

	profs := store.ListProfiles()
	if len(profs) != 2 {
		t.Fatalf("合并后应只剩 owner 与 qq:other-friend 两个档案，实际: %+v", profs)
	}
	ownerProf, ok := store.GetProfile("owner")
	if !ok {
		t.Fatalf("未找到合并后的 owner 档案")
	}
	if ownerProf.MessageCount != 8 {
		t.Fatalf("互动数合并异常，期望 8，实际 %d", ownerProf.MessageCount)
	}
	if ownerProf.DisplayName != "KongHen02" || ownerProf.Affinity != 100 || ownerProf.AttitudeLabel != "超级喜欢" {
		t.Fatalf("owner 昵称或最新好感度合并异常: %+v", ownerProf)
	}
	if ownerProf.LastInteractionAt != "2026-12-01T15:10:48Z" {
		t.Fatalf("跨时区 LastInteractionAt 比较异常，期望 2026-12-01T15:10:48Z，实际 %q", ownerProf.LastInteractionAt)
	}

	// 验证记忆归属已全部切换至 owner，且仍与 other-friend 隔离
	recalledOwner, err := store.RecallForPersonAt(time.Now().UTC(), "owner", "可可 三花猫 羽毛球", 10)
	if err != nil {
		t.Fatalf("Recall owner 失败: %v", err)
	}
	if len(recalledOwner) != 2 {
		t.Fatalf("期望 owner 召回 2 条专属记忆且不混入路人记忆，实际: %+v", recalledOwner)
	}

	// 合并后再执行 Consolidate 不得复活旧 openId 档案，且新提炼记忆归属 owner
	cRes, err := store.Consolidate(BuildPeerKey("qq_c2c", openID), 1)
	if err != nil {
		t.Fatalf("Consolidate 失败: %v", err)
	}
	if cRes.CreatedFacts == 0 {
		t.Fatalf("期望从改写后的历史对话提炼出新记忆")
	}
	if _, dup := store.GetProfile(openID); dup {
		t.Fatalf("Consolidate 复活了旧 openId 档案")
	}
	if len(store.ListProfiles()) != 2 {
		t.Fatalf("Consolidate 后档案数量异常: %+v", store.ListProfiles())
	}

	// 重载磁盘确认全部持久化一致
	reloaded, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("重载 Store 失败: %v", err)
	}
	if len(reloaded.ListProfiles()) != 2 {
		t.Fatalf("重载后档案数量异常: %+v", reloaded.ListProfiles())
	}

	// 场景 B：尚无 owner 档案，仅存在未调整过好感的 qq:user-solo，应直接晋升并获得默认 60 好感
	dir2 := t.TempDir()
	store2, err := NewStore(dir2, 14.0)
	if err != nil {
		t.Fatalf("NewStore dir2 失败: %v", err)
	}
	_, _ = store2.EnsureProfile("qq:user-solo", "friend", "小羽", "朋友")
	res2, err := store2.MergeIntoOwner("user-solo", "")
	if err != nil || res2.MergedProfiles != 1 {
		t.Fatalf("晋升合并失败: res=%+v err=%v", res2, err)
	}
	promoted, ok := store2.GetProfile("owner")
	if !ok || promoted.Affinity != 60 || promoted.DisplayName != "小羽" || promoted.Role != "owner" {
		t.Fatalf("晋升结果不符合预期: ok=%v prof=%+v", ok, promoted)
	}
}

func TestConversationTailBufferCacheAndConsolidateEarlyReturn(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	peerKey := BuildPeerKey("desktop", "owner")
	baseTime := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 135; i++ {
		_, err := store.AppendMessage(ConversationMessage{
			Channel:   "desktop",
			PeerID:    "owner",
			SenderID:  "pet",
			Direction: "out",
			Text:      "消息内容_" + string(rune('A'+i%26)) + "_" + time.Unix(int64(i), 0).UTC().Format("150405"),
			Timestamp: baseTime.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("AppendMessage 第 %d 条失败: %v", i, err)
		}
	}

	recent5, err := store.RecentMessages(peerKey, 5)
	if err != nil || len(recent5) != 5 {
		t.Fatalf("RecentMessages(5) 异常: len=%d err=%v", len(recent5), err)
	}
	recent120, err := store.RecentMessages(peerKey, 120)
	if err != nil || len(recent120) != 120 {
		t.Fatalf("RecentMessages(120) 异常: len=%d err=%v", len(recent120), err)
	}

	// 验证内存缓存已截断为 120 且总行数为 135
	entry := store.convCache[sanitizeKey(peerKey)]
	if !entry.loaded || entry.lineCount != 135 || len(entry.tail) != 120 {
		t.Fatalf("对话尾部缓存状态异常: loaded=%v lineCount=%d tailLen=%d", entry.loaded, entry.lineCount, len(entry.tail))
	}

	// 暂时删除磁盘文件，验证命中缓存的 RecentMessages / ContextForShortReply / Consolidate 早退均不再读盘
	convPath := store.conversationPath(peerKey)
	if err := os.Remove(convPath); err != nil {
		t.Fatalf("删除测试对话文件失败: %v", err)
	}

	cachedRecent, err := store.RecentMessages(peerKey, 3)
	if err != nil || len(cachedRecent) != 3 || cachedRecent[2].Text != recent5[4].Text {
		t.Fatalf("缓存命中 RecentMessages 失败: %+v err=%v", cachedRecent, err)
	}
	ctxText := store.ContextForShortReply(peerKey, "嗯")
	if !strings.Contains(ctxText, recent5[4].Text) {
		t.Fatalf("缓存命中 ContextForShortReply 失败: %q", ctxText)
	}
	earlyRes, err := store.Consolidate(peerKey, 200)
	if err != nil || earlyRes.ProcessedMessages != 0 {
		t.Fatalf("缓存命中 Consolidate 早退失败: %+v err=%v", earlyRes, err)
	}

	// 验证超过 120 条的读取与重载一致性
	reloaded, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("重载 Store 失败: %v", err)
	}
	emptyAfterDelete, err := reloaded.RecentMessages(peerKey, 10)
	if err != nil || len(emptyAfterDelete) != 0 {
		t.Fatalf("磁盘文件不存在时重载后应返回空切片: %+v err=%v", emptyAfterDelete, err)
	}
}

func TestRecentMessagesForPeersMergeAndDeterministicTieBreak(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	// 同秒时间戳 + 跨通道交错时间戳
	inputs := []ConversationMessage{
		{ID: "d1", Channel: "desktop", PeerID: "owner", SenderID: "owner", Direction: "in", Text: "桌面第1条", Timestamp: "2026-12-01T10:00:00Z"},
		{ID: "q1", Channel: "qq_c2c", PeerID: "u1", SenderID: "u1", Direction: "in", Text: "QQ第1条", Timestamp: "2026-12-01T10:00:00Z"},
		{ID: "d2", Channel: "desktop", PeerID: "owner", SenderID: "pet", Direction: "out", Text: "桌面第2条", Timestamp: "2026-12-01T10:00:05Z"},
		{ID: "q2", Channel: "qq_group", PeerID: "g1", SenderID: "u2", Direction: "in", Text: "群聊第1条", Timestamp: "2026-12-01T10:00:02Z"},
	}
	for _, m := range inputs {
		if _, err := store.AppendMessage(m); err != nil {
			t.Fatalf("AppendMessage 失败: %v", err)
		}
	}

	peers := []string{"qq_c2c__u1", "desktop__owner", "qq_group__g1", "desktop__owner"}
	merged, err := store.RecentMessagesForPeers(peers, 3)
	if err != nil {
		t.Fatalf("RecentMessagesForPeers 失败: %v", err)
	}
	if len(merged) != 3 {
		t.Fatalf("期望返回最新 3 条，实际 %d: %+v", len(merged), merged)
	}
	// 10:00:00Z 中 desktop__owner < qq_c2c__u1，因此丢弃 d1，保留 q1, q2, d2
	if merged[0].ID != "q1" || merged[1].ID != "q2" || merged[2].ID != "d2" {
		t.Fatalf("跨通道归并排序不符合预期: %+v", merged)
	}

	// 传入不同顺序的 peerKeys，确定性平局决胜结果应完全一致
	allA, err := store.RecentMessagesForPeers([]string{"qq_c2c__u1", "desktop__owner", "qq_group__g1"}, 10)
	if err != nil {
		t.Fatalf("RecentMessagesForPeers allA 失败: %v", err)
	}
	allB, err := store.RecentMessagesForPeers([]string{"qq_group__g1", "desktop__owner", "qq_c2c__u1"}, 10)
	if err != nil {
		t.Fatalf("RecentMessagesForPeers allB 失败: %v", err)
	}
	if len(allA) != 4 || len(allB) != 4 {
		t.Fatalf("期望 4 条去重后消息，实际 %d / %d", len(allA), len(allB))
	}
	for i := range allA {
		if allA[i].ID != allB[i].ID {
			t.Fatalf("不同 peerKeys 顺序导致排序不稳定: %+v vs %+v", allA, allB)
		}
	}
}

func TestRememberBatchAtAndListForPersonAndProfiles(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	now := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	batch, err := store.RememberBatchAt(now, []RememberInput{
		{PersonID: "owner", Kind: "preference", Content: "喜欢加冰的无糖乌龙茶", Keywords: []string{"乌龙茶"}, Importance: 0.9},
		{PersonID: "owner", Kind: "preference", Content: "喜欢加冰的无糖乌龙茶", Keywords: []string{"无糖"}, Importance: 0.8},
		{PersonID: "qq:f1", Kind: "fact", Content: "在杭州做前端开发", Keywords: []string{"杭州", "前端"}, Importance: 0.7},
		{PersonID: "", Kind: "event", Content: "一起看过冬日海边烟花", Keywords: []string{"烟花"}, Importance: 0.8},
	})
	if err != nil {
		t.Fatalf("RememberBatchAt 失败: %v", err)
	}
	if len(batch) != 4 {
		t.Fatalf("期望返回 4 条结果，实际 %d", len(batch))
	}

	// 验证 preference 同步并去重写入 owner 档案 Preferences
	ownerProf, ok := store.GetProfile("owner")
	if !ok {
		t.Fatalf("RememberBatchAt 应创建或更新 owner 档案")
	}
	if len(ownerProf.Preferences) != 1 || ownerProf.Preferences[0] != "喜欢加冰的无糖乌龙茶" {
		t.Fatalf("owner 偏好同步去重异常: %+v", ownerProf.Preferences)
	}

	// 验证 ListForPerson 三种过滤语义
	anyList, err := store.ListForPerson(StatusActive, "", "", 20)
	if err != nil || len(anyList) != 3 {
		t.Fatalf("ListForPerson(\"\") 期望 3 条去重后 active 记忆，实际 %+v err=%v", anyList, err)
	}
	globalList, err := store.ListForPerson(StatusActive, "__global__", "", 20)
	if err != nil || len(globalList) != 1 || globalList[0].PersonID != "" {
		t.Fatalf("ListForPerson(\"__global__\") 异常: %+v err=%v", globalList, err)
	}
	friendList, err := store.ListForPerson(StatusActive, "qq:f1", "杭州", 20)
	if err != nil || len(friendList) != 1 || friendList[0].PersonID != "qq:f1" {
		t.Fatalf("ListForPerson(\"qq:f1\") 异常: %+v err=%v", friendList, err)
	}

	// 验证 UpdateProfile 与 EnrichProfile
	updated, err := store.UpdateProfile("owner", "阿衡", "阿衡哥", "常熬夜写代码", []string{"细心", "熬夜", "细心"})
	if err != nil {
		t.Fatalf("UpdateProfile 失败: %v", err)
	}
	if updated.DisplayName != "阿衡" || updated.Nickname != "阿衡哥" || updated.Notes != "常熬夜写代码" || len(updated.Traits) != 2 {
		t.Fatalf("UpdateProfile 结果不符合预期: %+v", updated)
	}
	if len(updated.Preferences) != 1 || updated.Affinity != 60 {
		t.Fatalf("UpdateProfile 不应覆盖 Preferences 与 Affinity: %+v", updated)
	}

	enriched, err := store.EnrichProfile("owner", "", []string{"熬夜", "爱喝茶"}, "喜欢安静听歌")
	if err != nil {
		t.Fatalf("EnrichProfile 失败: %v", err)
	}
	if enriched.Nickname != "阿衡哥" || len(enriched.Traits) != 3 || !strings.Contains(enriched.Notes, "常熬夜写代码") || !strings.Contains(enriched.Notes, "喜欢安静听歌") {
		t.Fatalf("EnrichProfile 结果不符合预期: %+v", enriched)
	}
	// 重复追加相同备注不应产生重复行
	enriched2, err := store.EnrichProfile("owner", "", []string{"爱喝茶"}, "喜欢安静听歌")
	if err != nil || enriched2.Notes != enriched.Notes || len(enriched2.Traits) != 3 {
		t.Fatalf("EnrichProfile 幂等性异常: %+v", enriched2)
	}

	// 验证磁盘重载一致性
	reloaded, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("重载 Store 失败: %v", err)
	}
	pReloaded, ok := reloaded.GetProfile("owner")
	if !ok || pReloaded.Nickname != "阿衡哥" || len(pReloaded.Preferences) != 1 {
		t.Fatalf("重载后档案异常: ok=%v prof=%+v", ok, pReloaded)
	}
}

func TestRecallForPersonAtZeroHitFallbackAndTokenCache(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	now := time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	_, _ = store.RememberBatchAt(now, []RememberInput{
		{PersonID: "owner", Kind: "fact", Content: "普通客观事实不应进入零命中兜底", Importance: 0.99},
		{PersonID: "owner", Kind: "preference", Content: "最喜欢喝手冲耶加雪菲", Importance: 0.9},
		{PersonID: "owner", Kind: "boundary", Content: "绝对不吃香菜和折耳根", Importance: 0.85},
		{PersonID: "", Kind: "event", Content: "去年冬天一起去看了雪", Importance: 0.8},
		{PersonID: "owner", Kind: "relation", Content: "养了一只叫团子的橘猫", Importance: 0.4},
		{PersonID: "qq:other", Kind: "preference", Content: "别人的偏好不能混入兜底", Importance: 1.0},
	})

	// 查询完全不命中的关键词，应触发前 3 条最高 importance*retention 兜底（含全局，排除 fact 与他人记忆）
	fallback, err := store.RecallForPersonAt(now, "owner", "xylophone_unrelated_token", 8)
	if err != nil {
		t.Fatalf("RecallForPersonAt 兜底失败: %v", err)
	}
	if len(fallback) != 3 {
		t.Fatalf("期望 0 命中兜底返回 3 条，实际 %d: %+v", len(fallback), fallback)
	}
	for _, f := range fallback {
		if f.Kind == "fact" || f.PersonID == "qq:other" {
			t.Fatalf("兜底结果包含了不应出现的条目: %+v", f)
		}
	}
	if fallback[0].Content != "最喜欢喝手冲耶加雪菲" {
		t.Fatalf("兜底排序应按 importance*retention 降序，第一条实际: %+v", fallback[0])
	}

	// 验证分词缓存已建立，且在 Forget 后被失效清除
	if len(store.factTokens) == 0 {
		t.Fatalf("期望 RecallForPersonAt 后建立 factTokens 缓存")
	}
	targetID := fallback[0].ID
	if _, err := store.Forget(targetID); err != nil {
		t.Fatalf("Forget 失败: %v", err)
	}
	if _, exists := store.factTokens[targetID]; exists {
		t.Fatalf("Forget 后应使对应条目的 factTokens 缓存失效")
	}
}

func TestFallbackRecallIsReadOnlyAndSupersededPreferenceCleaned(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	_, err = store.RememberBatchAt(now, []RememberInput{
		{PersonID: "owner", Kind: "preference", Content: "平时喜欢喝冰美式咖啡", Keywords: []string{"冰美式", "咖啡"}, Importance: 0.85},
	})
	if err != nil {
		t.Fatalf("RememberBatchAt 失败: %v", err)
	}

	// 1. 零命中兜底召回应为只读，不得递增 RecallCount 或放大 StabilityDays
	fb1, err := store.RecallForPersonAt(now, "owner", "哈哈哈哈无关闲聊", 5)
	if err != nil || len(fb1) != 1 {
		t.Fatalf("兜底召回异常: %+v err=%v", fb1, err)
	}
	if fb1[0].RecallCount != 0 {
		t.Fatalf("兜底召回不应递增 RecallCount，实际=%d", fb1[0].RecallCount)
	}
	origStability := fb1[0].StabilityDays
	fb2, _ := store.RecallForPersonAt(now.Add(time.Minute), "owner", "嗯嗯哦哦", 5)
	if len(fb2) != 1 || fb2[0].RecallCount != 0 || fb2[0].StabilityDays != origStability {
		t.Fatalf("重复兜底召回不应改变记忆状态: %+v", fb2)
	}

	// 2. 冲突新偏好替代旧偏好时，应从人物档案 Preferences 中同步移除旧条目
	_, err = store.RememberAt(now.Add(2*time.Minute), RememberInput{
		PersonID:   "owner",
		Kind:       "preference",
		Content:    "现在改喝热乌龙茶，不喝冰美式咖啡了",
		Keywords:   []string{"冰美式", "咖啡", "乌龙茶"},
		Importance: 0.9,
	})
	if err != nil {
		t.Fatalf("RememberAt 失败: %v", err)
	}
	prof, ok := store.GetProfile("owner")
	if !ok {
		t.Fatal("预期存在 owner 档案")
	}
	for _, p := range prof.Preferences {
		if p == "平时喜欢喝冰美式咖啡" {
			t.Fatalf("已被替代的旧偏好应从档案 Preferences 移除，实际=%+v", prof.Preferences)
		}
	}
	if len(prof.Preferences) != 1 || !strings.Contains(prof.Preferences[0], "热乌龙茶") {
		t.Fatalf("新偏好未同步到档案 Preferences: %+v", prof.Preferences)
	}

	// 3. AdjustAffinityAt 应持久化记录最近一次好感变动 lastAffinityDelta
	updated, err := store.AdjustAffinityAt(now.Add(5*time.Minute), "owner", -10, "故意敷衍")
	if err != nil {
		t.Fatalf("AdjustAffinityAt 失败: %v", err)
	}
	if updated.LastAffinityDelta != -10 {
		t.Fatalf("期望 LastAffinityDelta=-10，实际 %.2f", updated.LastAffinityDelta)
	}
	reloaded, err := NewStore(dir, 14.0)
	if err != nil {
		t.Fatalf("重载 Store 失败: %v", err)
	}
	reProf, ok := reloaded.GetProfile("owner")
	if !ok || reProf.LastAffinityDelta != -10 {
		t.Fatalf("重载后 LastAffinityDelta 丢失: %+v", reProf)
	}
}
