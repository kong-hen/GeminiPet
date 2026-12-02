package humanizer

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NewMemoryInput 表示模型在回复中顺带提炼的新长期记忆。
type NewMemoryInput struct {
	Kind       string   `json:"kind"`
	Content    string   `json:"content"`
	Keywords   []string `json:"keywords"`
	Importance float64  `json:"importance"`
}

// ProfileUpdateInput 表示模型在对话中顺带识别到的对话对象画像增量更新。
type ProfileUpdateInput struct {
	Nickname  string   `json:"nickname"`
	AddTraits []string `json:"addTraits"`
	Notes     string   `json:"notes"`
}

// BrainParsedOutput 为解析大脑原始输出后的结构化结果。
type BrainParsedOutput struct {
	Reply          string              `json:"reply"`
	Silence        bool                `json:"silence"`
	SilenceReason  string              `json:"silenceReason,omitempty"`
	MoodDelta      map[string]float64  `json:"moodDelta"`
	AffinityDelta  float64             `json:"affinityDelta"`
	AffinityReason string              `json:"affinityReason"`
	NewMemories    []NewMemoryInput    `json:"newMemories"`
	Diary          string              `json:"diary"`
	StickerID      string              `json:"stickerId"`
	DrawPrompt     string              `json:"drawPrompt"`
	DrawSize       string              `json:"drawSize"`
	ProfileUpdate  *ProfileUpdateInput `json:"profileUpdate,omitempty"`
	PendingShare   string              `json:"pendingShare"`
	UsedFallback   bool                `json:"usedFallback"`
}

// ReplyBubble 表示拟人拆分后的单条发送气泡及打字延迟。
type ReplyBubble struct {
	Text          string `json:"text"`
	TypingDelayMs int    `json:"typingDelayMs"`
}

type rawBrainJSON struct {
	Reply          string              `json:"reply"`
	Silence        *bool               `json:"silence"`
	SilenceReason  string              `json:"silenceReason"`
	MoodDelta      map[string]float64  `json:"moodDelta"`
	AffinityDelta  float64             `json:"affinityDelta"`
	AffinityReason string              `json:"affinityReason"`
	NewMemories    []NewMemoryInput    `json:"newMemories"`
	Diary          string              `json:"diary"`
	StickerID      string              `json:"stickerId"`
	DrawPrompt     string              `json:"drawPrompt"`
	DrawSize       string              `json:"drawSize"`
	ProfileUpdate  *ProfileUpdateInput `json:"profileUpdate,omitempty"`
	PendingShare   string              `json:"pendingShare"`
}

var (
	codeFenceBlockRe         = regexp.MustCompile("(?s)```(?:json|JSON)?\\s*(.*?)\\s*```")
	codeFenceMarkerRe        = regexp.MustCompile("(?m)^\\s*```[a-zA-Z0-9_-]*\\s*$")
	headingPrefixRe          = regexp.MustCompile(`^\s{0,3}#{1,6}\s+`)
	unorderedListRe          = regexp.MustCompile(`^\s*[-*•]\s+`)
	orderedListRe            = regexp.MustCompile(`^\s*\d+[.)]\s+`)
	blockquotePrefixRe       = regexp.MustCompile(`^\s*>\s?`)
	boldDoubleStarRe         = regexp.MustCompile(`\*\*(.+?)\*\*`)
	boldDoubleUnderRe        = regexp.MustCompile(`__(.+?)__`)
	italicActionRe           = regexp.MustCompile(`\*([^\s*\n](?:[^*\n]*[^\s*\n])?)\*`)
	strikeThroughRe          = regexp.MustCompile(`~~(.+?)~~`)
	inlineCodeRe             = regexp.MustCompile("`([^`]+)`")
	markdownLinkRe           = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	parenSegmentRe           = regexp.MustCompile(`[（(]([^（）()\n]{1,40})[）)]`)
	rpActionInnerRe          = regexp.MustCompile(`^(?:轻轻|默默|悄悄|微微|无奈地?|小声地?|轻声地?|低声地?|忍不住|突然|缓缓|慢慢|假装|一边|稍微)?(?:笑了一声|笑了笑|轻笑|偷笑|苦笑|干笑|微笑|浅笑|抿嘴笑|咧嘴笑|歪头笑|歪头一笑|低头笑|抬头笑|笑|叹气|叹了口气|叹息|点头|点点头|摇头|摇摇头|歪头|歪了歪头|低头|抬头|挠头|挠了挠头|摸头|眨眼|眨了眨眼|揉眼|揉了揉眼(?:睛)?|眯眼|托腮|托着腮|撇嘴|鼓嘴|鼓起腮|捂脸|脸红|红了脸|红着脸|打哈欠|打了个哈欠|伸懒腰|挥手|摆手|招手|伸手|抱住|抱了抱|蹭了蹭|拍了拍|晃了晃脚|晃脚|沉默|沉默片刻|愣了一下|愣住|一顿|挑眉|挑了挑眉|噗嗤|咳了一声|咳咳|耸肩|耸了耸肩|转过头|凑近|小声|轻声|低声|心虚|无语|擦汗|喃喃|自言自语|小声嘀咕|嘟囔)$|(?i)^(?:sighs?|smiles?|laughs?|chuckles?|nods?|shakes? head|yawns?|blushes?|waves?|shrugs?|winks?|pouts?|tilts? head|whispers?|gently .+)$`)
	formalTransitionPrefixRe = regexp.MustCompile(`(?:^|([。！？!?，,]\s*))(?:(?:首先|其次|再次|最后|另外|此外|需要注意的是|值得注意的是|总的来说)[，,：:\s]+)+`)
	multiSpaceRe             = regexp.MustCompile(` {2,}`)
)

// aiClichéPatterns 匹配需要剥离的常见 AI 客服腔或机械过渡语。
var aiClichéPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)作为(?:一个|一名)?\s*AI(?:助手|语言模型|伙伴)?[，,：:\s]*`),
	regexp.MustCompile(`(?i)我是(?:一个)?(?:AI|人工智能|大型?语言模型)[，,。.\s]*`),
	regexp.MustCompile(`根据(?:我的|之前的)?记忆(?:库)?(?:显示)?[，,：:\s]*`),
	regexp.MustCompile(`我在记忆库里(?:查到|看到)[，,：:\s]*`),
	regexp.MustCompile(`系统提示我(?:你曾说过)?[，,：:\s]*`),
	regexp.MustCompile(`综上所述[，,：:\s]*`),
	regexp.MustCompile(`总而言之[，,：:\s]*`),
	regexp.MustCompile(`[，,。.]?\s*希望(?:以上信息)?对你有帮助[！!。.\s]*`),
	regexp.MustCompile(`[，,。.]?\s*很高兴为您服务[！!。.\s]*`),
	regexp.MustCompile(`[，,。.]?\s*如果还有其他问题[，,]?请随时告诉我[！!。.\s]*`),
}

// ParseBrainOutput 健壮解析大脑返回的原始文本，优先提取结构化 JSON，失败时安全降级为纯文本回复。
func ParseBrainOutput(raw string) BrainParsedOutput {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || isSilenceToken(trimmed) {
		return BrainParsedOutput{
			Silence:     true,
			MoodDelta:   map[string]float64{},
			NewMemories: []NewMemoryInput{},
		}
	}

	// 1. 尝试直接解析整个字符串为 JSON。
	if parsed, ok := tryUnmarshalBrainJSON(trimmed); ok {
		return finalizeParsedJSON(parsed)
	}

	// 2. 尝试提取 ```json ... ``` 代码块内文本解析。
	if matches := codeFenceBlockRe.FindAllStringSubmatch(trimmed, -1); len(matches) > 0 {
		for _, m := range matches {
			if len(m) >= 2 {
				if parsed, ok := tryUnmarshalBrainJSON(strings.TrimSpace(m[1])); ok {
					return finalizeParsedJSON(parsed)
				}
			}
		}
	}

	// 3. 扫描并尝试解析文本中夹带的所有平衡大括号 JSON 对象。
	for _, candidate := range extractJSONObjectCandidates(trimmed) {
		if parsed, ok := tryUnmarshalBrainJSON(candidate); ok {
			return finalizeParsedJSON(parsed)
		}
	}

	// 4. 全部未命中 JSON：清理围栏与噪音后，只要有非空纯文本且非沉默标记，绝不吞成 silence。
	cleaned := cleanFallbackPlainText(trimmed)
	if cleaned == "" || isSilenceToken(cleaned) {
		return BrainParsedOutput{
			Silence:      true,
			MoodDelta:    map[string]float64{},
			NewMemories:  []NewMemoryInput{},
			UsedFallback: true,
		}
	}

	return BrainParsedOutput{
		Reply:        cleaned,
		Silence:      false,
		MoodDelta:    map[string]float64{},
		NewMemories:  []NewMemoryInput{},
		UsedFallback: true,
	}
}

func tryUnmarshalBrainJSON(candidate string) (rawBrainJSON, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(candidate), &obj); err != nil || obj == nil {
		return rawBrainJSON{}, false
	}
	// 至少要命中一个预期协议键，避免误把正文里的普通 JSON 片段当成输出协议。
	_, hasReply := obj["reply"]
	_, hasSilence := obj["silence"]
	_, hasSilenceReason := obj["silenceReason"]
	_, hasMood := obj["moodDelta"]
	_, hasAffinity := obj["affinityDelta"]
	_, hasMem := obj["newMemories"]
	_, hasDiary := obj["diary"]
	_, hasSticker := obj["stickerId"]
	_, hasDraw := obj["drawPrompt"]
	_, hasProfile := obj["profileUpdate"]
	_, hasShare := obj["pendingShare"]
	if !hasReply && !hasSilence && !hasSilenceReason && !hasMood && !hasAffinity && !hasMem && !hasDiary && !hasSticker && !hasDraw && !hasProfile && !hasShare {
		return rawBrainJSON{}, false
	}

	var parsed rawBrainJSON
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		return rawBrainJSON{}, false
	}
	return parsed, true
}

func finalizeParsedJSON(p rawBrainJSON) BrainParsedOutput {
	reply := strings.TrimSpace(p.Reply)
	stickerID := strings.TrimSpace(p.StickerID)
	drawPrompt := strings.TrimSpace(p.DrawPrompt)
	silence := false
	if p.Silence != nil {
		silence = *p.Silence
	}

	if isSilenceToken(reply) {
		reply = ""
		if stickerID == "" && drawPrompt == "" {
			silence = true
		} else {
			silence = false
		}
	} else if reply != "" || stickerID != "" || drawPrompt != "" {
		// 绝不把非空有效回复、表情包或现画指令吞成 silence。
		silence = false
	} else if p.Silence == nil {
		silence = true
	}

	moodDelta := p.MoodDelta
	if moodDelta == nil {
		moodDelta = map[string]float64{}
	}
	mems := p.NewMemories
	if mems == nil {
		mems = []NewMemoryInput{}
	}
	for i := range mems {
		if mems[i].Keywords == nil {
			mems[i].Keywords = []string{}
		}
	}

	var profileUpdate *ProfileUpdateInput
	if p.ProfileUpdate != nil {
		nick := strings.TrimSpace(p.ProfileUpdate.Nickname)
		notes := strings.TrimSpace(p.ProfileUpdate.Notes)
		traits := make([]string, 0, len(p.ProfileUpdate.AddTraits))
		for _, t := range p.ProfileUpdate.AddTraits {
			if tt := strings.TrimSpace(t); tt != "" {
				traits = append(traits, tt)
			}
		}
		if nick != "" || len(traits) > 0 || notes != "" {
			profileUpdate = &ProfileUpdateInput{
				Nickname:  nick,
				AddTraits: traits,
				Notes:     notes,
			}
		}
	}

	silenceReason := strings.Join(strings.Fields(strings.TrimSpace(p.SilenceReason)), " ")
	if !silence {
		silenceReason = ""
	}

	return BrainParsedOutput{
		Reply:          reply,
		Silence:        silence,
		SilenceReason:  silenceReason,
		MoodDelta:      moodDelta,
		AffinityDelta:  p.AffinityDelta,
		AffinityReason: strings.TrimSpace(p.AffinityReason),
		NewMemories:    mems,
		Diary:          strings.TrimSpace(p.Diary),
		StickerID:      stickerID,
		DrawPrompt:     drawPrompt,
		DrawSize:       strings.TrimSpace(p.DrawSize),
		ProfileUpdate:  profileUpdate,
		PendingShare:   strings.TrimSpace(p.PendingShare),
		UsedFallback:   false,
	}
}

func extractJSONObjectCandidates(text string) []string {
	var candidates []string
	n := len(text)
	for i := 0; i < n; i++ {
		if text[i] != '{' {
			continue
		}
		depth := 0
		inString := false
		escaped := false
		for j := i; j < n; j++ {
			ch := text[j]
			if inString {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == '"' {
					inString = false
				}
				continue
			}
			switch ch {
			case '"':
				inString = true
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					candidates = append(candidates, text[i:j+1])
					i = j
					goto nextOuter
				}
			}
		}
	nextOuter:
	}
	return candidates
}

func cleanFallbackPlainText(text string) string {
	s := codeFenceMarkerRe.ReplaceAllString(text, "")
	s = strings.ReplaceAll(s, "<silence>", "")
	return strings.TrimSpace(s)
}

func isSilenceToken(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return lower == "<silence>" || lower == "[silence]"
}

// HumanizeReply 清洗 Markdown 与 AI 套话，按 ||| 拆分为有限气泡并计算确定性打字延迟。
func HumanizeReply(reply string, silence bool, maxBubbles, minDelayMs, maxDelayMs int) []ReplyBubble {
	segments := prepareBubbles(reply, silence, maxBubbles)
	if len(segments) == 0 {
		return []ReplyBubble{}
	}
	minDelay, maxDelay := normalizeDelayBounds(minDelayMs, maxDelayMs)

	bubbles := make([]ReplyBubble, 0, len(segments))
	for _, seg := range segments {
		bubbles = append(bubbles, ReplyBubble{
			Text:          seg,
			TypingDelayMs: computeTypingDelay(seg, minDelay, maxDelay),
		})
	}
	return bubbles
}

// HumanizeReplyWithMood 在气泡拆分与清洗基础上结合精力/困倦度调制并引入 ±20% 自然打字抖动。
func HumanizeReplyWithMood(reply string, silence bool, maxBubbles, minDelayMs, maxDelayMs int, energy, fatigue float64) []ReplyBubble {
	segments := prepareBubbles(reply, silence, maxBubbles)
	if len(segments) == 0 {
		return []ReplyBubble{}
	}
	minDelay, maxDelay := normalizeDelayBounds(minDelayMs, maxDelayMs)

	e := clampUnit(energy)
	f := clampUnit(fatigue)
	// 困倦拉长打字间隔，高精力略微加快节奏。
	moodFactor := 1.0 + (f-0.30)*0.35 - (e-0.60)*0.20
	if moodFactor < 0.75 {
		moodFactor = 0.75
	} else if moodFactor > 1.45 {
		moodFactor = 1.45
	}

	bubbles := make([]ReplyBubble, 0, len(segments))
	for _, seg := range segments {
		base := float64(computeTypingDelay(seg, minDelay, maxDelay))
		jitter := 0.80 + rand.Float64()*0.40 // [0.80, 1.20]，即 ±20% 自然抖动
		delay := int(math.Round(base * moodFactor * jitter))
		if delay < minDelay {
			delay = minDelay
		}
		if delay > maxDelay {
			delay = maxDelay
		}
		bubbles = append(bubbles, ReplyBubble{
			Text:          seg,
			TypingDelayMs: delay,
		})
	}
	return bubbles
}

func normalizeDelayBounds(minDelayMs, maxDelayMs int) (int, int) {
	if minDelayMs < 0 {
		minDelayMs = 350
	}
	if maxDelayMs < minDelayMs {
		maxDelayMs = max(minDelayMs, 1800)
	}
	return minDelayMs, maxDelayMs
}

func prepareBubbles(reply string, silence bool, maxBubbles int) []string {
	if silence {
		return nil
	}
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" || isSilenceToken(trimmed) {
		return nil
	}

	if maxBubbles <= 0 {
		maxBubbles = 4
	}

	// 先整体移除代码块围栏标记，再按 ||| 分段逐段清洗，避免后段列表前缀漏洗。
	withoutFences := codeFenceMarkerRe.ReplaceAllString(trimmed, "")
	rawSegments := strings.Split(withoutFences, "|||")

	segments := make([]string, 0, len(rawSegments))
	for _, seg := range rawSegments {
		cleaned := sanitizeBubbleSegment(seg)
		if cleaned != "" && !isSilenceToken(cleaned) {
			segments = append(segments, cleaned)
		}
	}

	if len(segments) == 0 {
		return nil
	}

	if len(segments) > maxBubbles {
		segments = mergeSegmentsToMax(segments, maxBubbles)
	}
	return segments
}

// mergeSegmentsToMax 迭代合并最短相邻气泡，避免尾部堆砌成超长多段文字墙。
func mergeSegmentsToMax(segments []string, maxBubbles int) []string {
	merged := append([]string(nil), segments...)
	for len(merged) > maxBubbles && len(merged) >= 2 {
		bestIdx := 0
		bestCost := math.MaxInt
		for i := 0; i < len(merged)-1; i++ {
			cost := utf8.RuneCountInString(merged[i]) + utf8.RuneCountInString(merged[i+1])
			// <= 偏向优先合并靠后的短片段，保留开头引子清晰。
			if cost <= bestCost {
				bestCost = cost
				bestIdx = i
			}
		}
		combined := joinBubblePair(merged[bestIdx], merged[bestIdx+1])
		merged[bestIdx] = combined
		merged = append(merged[:bestIdx+1], merged[bestIdx+2:]...)
	}
	return merged
}

func joinBubblePair(left, right string) string {
	l := strings.TrimSpace(left)
	r := strings.TrimSpace(right)
	if l == "" {
		return r
	}
	if r == "" {
		return l
	}
	if strings.Contains(l, "\n") || strings.Contains(r, "\n") ||
		utf8.RuneCountInString(l)+utf8.RuneCountInString(r) > 64 {
		return l + "\n" + r
	}

	lastRune, _ := utf8.DecodeLastRuneInString(l)
	switch lastRune {
	case '。', '！', '？', '…', '，', '、', '；', '：', '～':
		return l + r
	case '.', '!', '?', ',', ';', ':', '~':
		return l + " " + r
	default:
		if isCJKOrPunct(lastRune) {
			return l + "，" + r
		}
		return l + " " + r
	}
}

func isCJKOrPunct(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.IsPunct(r)
}

func sanitizeBubbleSegment(seg string) string {
	lines := strings.Split(strings.ReplaceAll(seg, "\r\n", "\n"), "\n")
	cleanedLines := make([]string, 0, len(lines))

	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		l = headingPrefixRe.ReplaceAllString(l, "")
		l = unorderedListRe.ReplaceAllString(l, "")
		l = orderedListRe.ReplaceAllString(l, "")
		l = blockquotePrefixRe.ReplaceAllString(l, "")

		l = markdownLinkRe.ReplaceAllString(l, "$1")
		l = boldDoubleStarRe.ReplaceAllString(l, "$1")
		l = boldDoubleUnderRe.ReplaceAllString(l, "$1")
		l = stripItalicOrRPStars(l)
		l = strikeThroughRe.ReplaceAllString(l, "$1")
		l = inlineCodeRe.ReplaceAllString(l, "$1")

		l = stripRPParentheticals(l)
		l = formalTransitionPrefixRe.ReplaceAllString(l, "$1")

		for _, pat := range aiClichéPatterns {
			l = pat.ReplaceAllString(l, "")
		}

		l = multiSpaceRe.ReplaceAllString(l, " ")
		l = strings.TrimSpace(l)
		if l != "" {
			cleanedLines = append(cleanedLines, l)
		}
	}

	return strings.TrimSpace(strings.Join(cleanedLines, "\n"))
}

func stripItalicOrRPStars(s string) string {
	idxs := italicActionRe.FindAllStringSubmatchIndex(s, -1)
	if len(idxs) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	last := 0
	for _, m := range idxs {
		start, end := m[0], m[1]
		innerStart, innerEnd := m[2], m[3]
		b.WriteString(s[last:start])

		// 若星号紧贴 ASCII 字母/数字/下划线（如 2*3*4、a*b*c），视为数学乘号或通配符，原样保留。
		leftASCII := start > 0 && isASCIIWordByte(s[start-1])
		rightASCII := end < len(s) && isASCIIWordByte(s[end])
		if leftASCII || rightASCII {
			b.WriteString(s[start:end])
		} else {
			inner := strings.TrimSpace(s[innerStart:innerEnd])
			if isRPStageAction(inner) {
				// 命中 RP 舞台动作描写，整段剥离。
			} else {
				// 普通斜体强调：仅剥离外层星号，保留正文。
				b.WriteString(s[innerStart:innerEnd])
			}
		}
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

func isASCIIWordByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func stripRPParentheticals(s string) string {
	return parenSegmentRe.ReplaceAllStringFunc(s, func(match string) string {
		subs := parenSegmentRe.FindStringSubmatch(match)
		if len(subs) < 2 {
			return match
		}
		inner := strings.TrimSpace(subs[1])
		if isRPStageAction(inner) {
			return ""
		}
		return match
	})
}

func isRPStageAction(inner string) bool {
	if inner == "" {
		return false
	}
	for _, guard := range []string{
		"就是", "其实", "大概", "好像", "比如", "因为", "所以", "如果",
		"顺便", "顺带", "原话", "意思", "包括", "例如", "也就是", "不过",
		"但是", "虽然", "而且", "或者", "还有", "应该", "可能", "三分糖", "去冰",
	} {
		if strings.Contains(inner, guard) {
			return false
		}
	}
	return rpActionInnerRe.MatchString(inner)
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func computeTypingDelay(text string, minDelayMs, maxDelayMs int) int {
	runeCount := len([]rune(strings.TrimSpace(text)))
	if runeCount <= 0 {
		return minDelayMs
	}
	// 按移动端自然打字速度估算：起步延迟 + 每字约 42ms。
	estimated := minDelayMs + int(math.Round(float64(runeCount)*42.0))
	if estimated < minDelayMs {
		return minDelayMs
	}
	if estimated > maxDelayMs {
		return maxDelayMs
	}
	return estimated
}
