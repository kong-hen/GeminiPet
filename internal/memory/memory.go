package memory

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"geminipet/internal/fsutil"
)

const (
	StatusActive    = "active"
	StatusObsolete  = "obsolete"
	StatusForgotten = "forgotten"

	defaultHalfLifeDays = 14.0
)

// MemoryFact 表示一条结构化长期记忆条目。
type MemoryFact struct {
	ID             string   `json:"id"`
	PersonID       string   `json:"personId,omitempty"`
	Kind           string   `json:"kind"`
	Content        string   `json:"content"`
	Keywords       []string `json:"keywords"`
	Importance     float64  `json:"importance"`
	StabilityDays  float64  `json:"stabilityDays"`
	RecallCount    int      `json:"recallCount"`
	Status         string   `json:"status"`
	SupersededBy   string   `json:"supersededBy"`
	CreatedAt      string   `json:"createdAt"`
	LastRecalledAt string   `json:"lastRecalledAt"`
	UpdatedAt      string   `json:"updatedAt"`
	Source         string   `json:"source"`
}

// RememberInput 为新增记忆的输入参数。
type RememberInput struct {
	PersonID     string   `json:"personId,omitempty"`
	Kind         string   `json:"kind"`
	Content      string   `json:"content"`
	Keywords     []string `json:"keywords"`
	Importance   float64  `json:"importance"`
	Source       string   `json:"source"`
	SupersedesID string   `json:"supersedesId,omitempty"`
}

// PersonProfile 表示对话对象的人物关系档案与独立好恶情绪。
type PersonProfile struct {
	PersonID          string   `json:"personId"`
	Role              string   `json:"role"`
	DisplayName       string   `json:"displayName"`
	Nickname          string   `json:"nickname"`
	Relationship      string   `json:"relationship"`
	Traits            []string `json:"traits"`
	Preferences       []string `json:"preferences"`
	Notes             string   `json:"notes"`
	Affinity          float64  `json:"affinity"`
	AttitudeLabel     string   `json:"attitudeLabel"`
	AffinityReason    string   `json:"affinityReason"`
	AffinityUpdatedAt string   `json:"affinityUpdatedAt"`
	LastAffinityDelta float64  `json:"lastAffinityDelta,omitempty"`
	LastInteractionAt string   `json:"lastInteractionAt"`
	MessageCount      int      `json:"messageCount"`
}

// MessageAttachment 描述单条对话消息附带的图片、表情包或 AI 现画插画。
type MessageAttachment struct {
	Kind      string `json:"kind"` // "image" | "sticker" | "generated"
	URL       string `json:"url"`
	LocalPath string `json:"localPath,omitempty"`
	Name      string `json:"name,omitempty"`
	MimeType  string `json:"mimeType,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
}

// ConversationMessage 表示单条对话流水记录。
type ConversationMessage struct {
	ID          string              `json:"id"`
	Channel     string              `json:"channel"`
	PeerID      string              `json:"peerId"`
	SenderID    string              `json:"senderId"`
	SenderName  string              `json:"senderName"`
	Direction   string              `json:"direction"` // "in" / "out"
	Text        string              `json:"text"`
	Attachments []MessageAttachment `json:"attachments,omitempty"`
	Timestamp   string              `json:"timestamp"`
	MoodLabel   string              `json:"moodLabel"`
}

// ConsolidateResult 描述一次记忆巩固的执行结果。
type ConsolidateResult struct {
	PeerKey           string   `json:"peerKey"`
	ProcessedMessages int      `json:"processedMessages"`
	CreatedFacts      int      `json:"createdFacts"`
	UpdatedProfiles   int      `json:"updatedProfiles"`
	FactIDs           []string `json:"factIds"`
}

// MergeOwnerResult 描述将历史或绑定前 QQ 档案合并入统一 owner 档案的结果。
type MergeOwnerResult struct {
	MergedProfiles         int `json:"mergedProfiles"`
	RewrittenFacts         int `json:"rewrittenFacts"`
	RewrittenConversations int `json:"rewrittenConversations"`
}

type checkpointsState struct {
	Lines map[string]int `json:"lines"`
}

const convTailCacheCap = 120

type convCacheEntry struct {
	tail      []ConversationMessage
	lineCount int
	loaded    bool
}

type factTokenStats struct {
	docLen int
	tf     map[string]int
}

// Store 管理记忆条目、人物画像与对话流水的持久化与检索。
type Store struct {
	mu               sync.Mutex
	consolidateMu    sync.Mutex
	baseDir          string
	baseHalfLifeDays float64
	facts            []MemoryFact
	profiles         map[string]PersonProfile
	checkpoints      map[string]int
	convCache        map[string]convCacheEntry
	factTokens       map[string]factTokenStats
}

// NewStore 初始化记忆存储（目录为 memoriesDir，内部维护 memories.jsonl、profiles.json、conversations/*.jsonl）。
func NewStore(memoriesDir string, baseHalfLifeDays ...float64) (*Store, error) {
	if strings.TrimSpace(memoriesDir) == "" {
		return nil, errors.New("记忆存储目录不能为空")
	}
	halfLife := defaultHalfLifeDays
	if len(baseHalfLifeDays) > 0 && baseHalfLifeDays[0] > 0 {
		halfLife = baseHalfLifeDays[0]
	}

	if err := os.MkdirAll(filepath.Join(memoriesDir, "conversations"), 0o755); err != nil {
		return nil, fmt.Errorf("创建记忆子目录失败: %w", err)
	}

	s := &Store{
		baseDir:          memoriesDir,
		baseHalfLifeDays: halfLife,
		facts:            []MemoryFact{},
		profiles:         make(map[string]PersonProfile),
		checkpoints:      make(map[string]int),
		convCache:        make(map[string]convCacheEntry),
		factTokens:       make(map[string]factTokenStats),
	}
	if err := s.loadAll(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) memoriesPath() string {
	return filepath.Join(s.baseDir, "memories.jsonl")
}

func (s *Store) profilesPath() string {
	return filepath.Join(s.baseDir, "profiles.json")
}

func (s *Store) checkpointsPath() string {
	return filepath.Join(s.baseDir, "checkpoints.json")
}

func (s *Store) conversationPath(peerKey string) string {
	return filepath.Join(s.baseDir, "conversations", sanitizeKey(peerKey)+".jsonl")
}

func (s *Store) loadAll() error {
	// 加载 memories.jsonl
	if f, err := os.Open(s.memoriesPath()); err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var fact MemoryFact
			if err := json.Unmarshal([]byte(line), &fact); err == nil && fact.ID != "" {
				fact.Keywords = nonNilSlice(fact.Keywords)
				if fact.Status == "" {
					fact.Status = StatusActive
				}
				s.facts = append(s.facts, fact)
			}
		}
		if err := scanner.Err(); err != nil {
			return fmt.Errorf("读取 memories.jsonl 失败: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("打开 memories.jsonl 失败: %w", err)
	}

	// 加载 profiles.json
	if raw, err := os.ReadFile(s.profilesPath()); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		var list []PersonProfile
		if err := json.Unmarshal(raw, &list); err == nil {
			for _, p := range list {
				if p.PersonID != "" {
					p = normalizeLoadedProfile(p)
					s.profiles[p.PersonID] = p
				}
			}
		} else {
			var mp map[string]PersonProfile
			if err2 := json.Unmarshal(raw, &mp); err2 == nil {
				for k, p := range mp {
					p = normalizeLoadedProfile(p)
					s.profiles[k] = p
				}
			}
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("读取 profiles.json 失败: %w", err)
	}

	// 加载 checkpoints.json
	if raw, err := os.ReadFile(s.checkpointsPath()); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		var cp checkpointsState
		if err := json.Unmarshal(raw, &cp); err == nil && cp.Lines != nil {
			s.checkpoints = cp.Lines
		}
	}

	s.convCache = make(map[string]convCacheEntry)
	s.factTokens = make(map[string]factTokenStats, len(s.facts))

	return nil
}

func (s *Store) saveMemoriesLocked() error {
	var b strings.Builder
	for _, fact := range s.facts {
		line, err := json.Marshal(fact)
		if err != nil {
			return fmt.Errorf("序列化记忆条目失败: %w", err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return fsutil.AtomicWriteFile(s.memoriesPath(), []byte(b.String()), 0o644)
}

func (s *Store) saveProfilesLocked() error {
	list := make([]PersonProfile, 0, len(s.profiles))
	for _, p := range s.profiles {
		p.Traits = nonNilSlice(p.Traits)
		p.Preferences = nonNilSlice(p.Preferences)
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].PersonID < list[j].PersonID
	})
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化人物档案失败: %w", err)
	}
	raw = append(raw, '\n')
	return fsutil.AtomicWriteFile(s.profilesPath(), raw, 0o644)
}

func (s *Store) saveCheckpointsLocked() error {
	raw, err := json.MarshalIndent(checkpointsState{Lines: s.checkpoints}, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化巩固游标失败: %w", err)
	}
	raw = append(raw, '\n')
	return fsutil.AtomicWriteFile(s.checkpointsPath(), raw, 0o644)
}

// Remember 写入一条新记忆；若发现同主题冲突旧记忆，自动将其标为 obsolete 并填写 SupersededBy。
func (s *Store) Remember(input RememberInput) (MemoryFact, error) {
	return s.RememberAt(time.Now().UTC(), input)
}

// RememberAt 在指定时间戳写入记忆（便于单元测试），并同步更新人物档案偏好列表。
func (s *Store) RememberAt(now time.Time, input RememberInput) (MemoryFact, error) {
	if strings.TrimSpace(input.Content) == "" {
		return MemoryFact{}, errors.New("记忆内容不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	fact, superseded := s.upsertMemoryFactLocked(now, input)
	profilesChanged := s.syncPreferenceToProfileLocked(fact, superseded, false)
	if err := s.saveMemoriesLocked(); err != nil {
		return MemoryFact{}, err
	}
	if profilesChanged {
		if err := s.saveProfilesLocked(); err != nil {
			return MemoryFact{}, err
		}
	}
	return fact, nil
}

// RememberBatchAt 在指定时间戳批量写入多条记忆，仅执行一次 memories.jsonl 落盘，
// 并将 preference 类型记忆同步去重写入对应人物档案的 Preferences（若有变更则落盘一次）。
func (s *Store) RememberBatchAt(now time.Time, inputs []RememberInput) ([]MemoryFact, error) {
	if len(inputs) == 0 {
		return []MemoryFact{}, nil
	}
	for _, input := range inputs {
		if strings.TrimSpace(input.Content) == "" {
			return nil, errors.New("记忆内容不能为空")
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	results := make([]MemoryFact, 0, len(inputs))
	profilesChanged := false

	for _, input := range inputs {
		fact, superseded := s.upsertMemoryFactLocked(now, input)
		results = append(results, fact)
		if s.syncPreferenceToProfileLocked(fact, superseded, true) {
			profilesChanged = true
		}
	}

	if err := s.saveMemoriesLocked(); err != nil {
		return nil, err
	}
	if profilesChanged {
		if err := s.saveProfilesLocked(); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (s *Store) syncPreferenceToProfileLocked(fact MemoryFact, superseded []string, createIfMissing bool) bool {
	if fact.Kind != "preference" || fact.PersonID == "" {
		return false
	}
	changed := false
	prof, ok := s.profiles[fact.PersonID]
	if !ok {
		if !createIfMissing {
			return false
		}
		prof = newDefaultProfile(fact.PersonID)
		changed = true
	} else {
		prof = normalizeLoadedProfile(prof)
	}
	if len(superseded) > 0 && len(prof.Preferences) > 0 {
		obsoleteSet := make(map[string]struct{}, len(superseded))
		for _, oldText := range superseded {
			if norm := normalizeCompareText(oldText); norm != "" {
				obsoleteSet[norm] = struct{}{}
			}
		}
		kept := make([]string, 0, len(prof.Preferences))
		for _, pref := range prof.Preferences {
			if _, drop := obsoleteSet[normalizeCompareText(pref)]; drop {
				changed = true
				continue
			}
			kept = append(kept, pref)
		}
		prof.Preferences = kept
	}
	merged := mergeUniqueStrings(prof.Preferences, []string{fact.Content})
	if len(merged) != len(prof.Preferences) {
		prof.Preferences = merged
		changed = true
	}
	s.profiles[fact.PersonID] = prof
	return changed
}

func (s *Store) upsertMemoryFactLocked(now time.Time, input RememberInput) (MemoryFact, []string) {
	content := strings.TrimSpace(input.Content)
	kind := normalizeKind(input.Kind)
	importance := input.Importance
	if importance <= 0 {
		importance = 0.6
	}
	if importance > 1.0 {
		importance = 1.0
	}
	if importance < 0.1 {
		importance = 0.1
	}

	keywords := cleanKeywords(input.Keywords)
	if len(keywords) == 0 {
		keywords = extractAutoKeywords(content)
	}

	nowStr := now.UTC().Format(time.RFC3339)
	personID := strings.TrimSpace(input.PersonID)

	// 仅在同一人物域内去重：相同内容的记忆刷新权重与时间。
	normNew := normalizeCompareText(content)
	for i := range s.facts {
		if s.facts[i].Status == StatusActive &&
			strings.TrimSpace(s.facts[i].PersonID) == personID &&
			normalizeCompareText(s.facts[i].Content) == normNew {
			s.facts[i].Importance = math.Max(s.facts[i].Importance, importance)
			s.facts[i].Keywords = mergeUniqueStrings(s.facts[i].Keywords, keywords)
			s.facts[i].UpdatedAt = nowStr
			delete(s.factTokens, s.facts[i].ID)
			return s.facts[i], nil
		}
	}

	newFact := MemoryFact{
		ID:             newID("mem"),
		PersonID:       personID,
		Kind:           kind,
		Content:        content,
		Keywords:       keywords,
		Importance:     math.Round(importance*1000) / 1000,
		StabilityDays:  math.Round(s.baseHalfLifeDays*(0.8+0.4*importance)*100) / 100,
		RecallCount:    0,
		Status:         StatusActive,
		SupersededBy:   "",
		CreatedAt:      nowStr,
		LastRecalledAt: "",
		UpdatedAt:      nowStr,
		Source:         defaultString(strings.TrimSpace(input.Source), "manual"),
	}

	var superseded []string
	// 处理显式或同类冲突取代（仅限同一人物域内部）。
	for i := range s.facts {
		old := &s.facts[i]
		if old.Status != StatusActive {
			continue
		}
		if input.SupersedesID != "" && old.ID == input.SupersedesID {
			old.Status = StatusObsolete
			old.SupersededBy = newFact.ID
			old.UpdatedAt = nowStr
			delete(s.factTokens, old.ID)
			if old.Kind == "preference" {
				superseded = append(superseded, old.Content)
			}
			continue
		}
		if isConflictingMemory(*old, newFact) {
			old.Status = StatusObsolete
			old.SupersededBy = newFact.ID
			old.UpdatedAt = nowStr
			delete(s.factTokens, old.ID)
			if old.Kind == "preference" {
				superseded = append(superseded, old.Content)
			}
		}
	}

	s.facts = append(s.facts, newFact)
	delete(s.factTokens, newFact.ID)
	return newFact, superseded
}

// Forget 将指定 ID 记忆软标记为 forgotten。
func (s *Store) Forget(id string) (MemoryFact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.facts {
		if s.facts[i].ID == id {
			s.facts[i].Status = StatusForgotten
			s.facts[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			delete(s.factTokens, id)
			if err := s.saveMemoriesLocked(); err != nil {
				return MemoryFact{}, err
			}
			return s.facts[i], nil
		}
	}
	return MemoryFact{}, fmt.Errorf("未找到记忆条目: %s", id)
}

// Restore 将 forgotten 或 obsolete 记忆恢复为 active 状态。
func (s *Store) Restore(id string) (MemoryFact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.facts {
		if s.facts[i].ID == id {
			s.facts[i].Status = StatusActive
			s.facts[i].SupersededBy = ""
			s.facts[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			delete(s.factTokens, id)
			if err := s.saveMemoriesLocked(); err != nil {
				return MemoryFact{}, err
			}
			return s.facts[i], nil
		}
	}
	return MemoryFact{}, fmt.Errorf("未找到记忆条目: %s", id)
}

// List 按状态与关键词检索记忆列表（不触发召回计数增长）。
func (s *Store) List(status, query string, limit int) ([]MemoryFact, error) {
	return s.ListForPerson(status, "", query, limit)
}

// ListForPerson 按状态、人物归属与关键词检索记忆列表（不触发召回计数增长）。
// personID 为空字符串表示不限人物；"__global__" 表示仅无归属的通用记忆；其余值精确匹配 PersonID。
func (s *Store) ListForPerson(status, personID, query string, limit int) ([]MemoryFact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	targetStatus := strings.TrimSpace(strings.ToLower(status))
	targetPerson := strings.TrimSpace(personID)

	filtered := make([]MemoryFact, 0, len(s.facts))
	for _, f := range s.facts {
		if targetStatus != "" && targetStatus != "all" && strings.ToLower(f.Status) != targetStatus {
			continue
		}
		switch targetPerson {
		case "":
		case "__global__":
			if strings.TrimSpace(f.PersonID) != "" {
				continue
			}
		default:
			if strings.TrimSpace(f.PersonID) != targetPerson {
				continue
			}
		}
		filtered = append(filtered, f)
	}

	q := strings.TrimSpace(query)
	if q == "" {
		sort.Slice(filtered, func(i, j int) bool {
			return filtered[i].UpdatedAt > filtered[j].UpdatedAt
		})
	} else {
		scores := s.scoreBM25CachedLocked(filtered, q)
		type scored struct {
			fact  MemoryFact
			score float64
		}
		ranked := make([]scored, 0, len(filtered))
		qLower := strings.ToLower(q)
		for i, f := range filtered {
			sc := scores[i]
			if sc == 0 && (strings.Contains(strings.ToLower(f.Content), qLower) || containsKeywordFold(f.Keywords, qLower)) {
				sc = 0.05
			}
			if sc > 0 {
				ranked = append(ranked, scored{fact: f, score: sc})
			}
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].score == ranked[j].score {
				return ranked[i].fact.UpdatedAt > ranked[j].fact.UpdatedAt
			}
			return ranked[i].score > ranked[j].score
		})
		filtered = filtered[:0]
		for _, r := range ranked {
			filtered = append(filtered, r.fact)
		}
	}

	if limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

// RecallAt 在指定时间点执行 BM25 + 艾宾浩斯遗忘曲线检索（全局池，便于兼容调用）。
func (s *Store) RecallAt(now time.Time, query string, limit int) ([]MemoryFact, error) {
	return s.RecallForPersonAt(now, "", query, limit)
}

// RecallForPersonAt 仅检索归属指定 personID（含无归属通用记忆）的有效记忆，严防不同用户串记忆。
func (s *Store) RecallForPersonAt(now time.Time, personID, query string, limit int) ([]MemoryFact, error) {
	if limit <= 0 {
		limit = 8
	}
	targetPerson := strings.TrimSpace(personID)

	s.mu.Lock()
	defer s.mu.Unlock()

	activeIdx := make([]int, 0, len(s.facts))
	activeFacts := make([]MemoryFact, 0, len(s.facts))
	for i, f := range s.facts {
		if f.Status != StatusActive {
			continue
		}
		if targetPerson != "" {
			fPerson := strings.TrimSpace(f.PersonID)
			if fPerson != "" && fPerson != targetPerson {
				continue
			}
		}
		activeIdx = append(activeIdx, i)
		activeFacts = append(activeFacts, f)
	}
	if len(activeFacts) == 0 {
		return []MemoryFact{}, nil
	}

	q := strings.TrimSpace(query)
	var bm25 []float64
	if q != "" {
		bm25 = s.scoreBM25CachedLocked(activeFacts, q)
	}

	type candidate struct {
		storeIdx int
		score    float64
	}
	cands := make([]candidate, 0, len(activeFacts))
	for i, f := range activeFacts {
		retention := ebbinghausRetention(f, now, s.baseHalfLifeDays)
		imp := f.Importance
		if imp <= 0 {
			imp = 0.5
		}
		var score float64
		if q == "" {
			score = imp * retention
		} else {
			if bm25[i] <= 0 {
				continue
			}
			score = bm25[i] * (0.5 + 0.5*imp) * (0.2 + 0.8*retention)
		}
		cands = append(cands, candidate{storeIdx: activeIdx[i], score: score})
	}

	// 当非空查询未命中任何 BM25 词项时，只读兜底返回该人物（含通用）权重最高的前 2~3 条偏好/边界/事件/关系记忆，
	// 不递增 RecallCount、不放大 StabilityDays 也不写盘，避免日常闲聊引发马太效应锁死与高频 fsync。
	isFallback := false
	if q != "" && len(cands) == 0 {
		isFallback = true
		for i, f := range activeFacts {
			switch f.Kind {
			case "preference", "boundary", "event", "relation":
			default:
				continue
			}
			retention := ebbinghausRetention(f, now, s.baseHalfLifeDays)
			imp := f.Importance
			if imp <= 0 {
				imp = 0.5
			}
			cands = append(cands, candidate{storeIdx: activeIdx[i], score: imp * retention})
		}
		fallbackLimit := 3
		if limit < fallbackLimit {
			fallbackLimit = limit
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].score == cands[j].score {
				return s.facts[cands[i].storeIdx].UpdatedAt > s.facts[cands[j].storeIdx].UpdatedAt
			}
			return cands[i].score > cands[j].score
		})
		if len(cands) > fallbackLimit {
			cands = cands[:fallbackLimit]
		}
	} else {
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].score == cands[j].score {
				return s.facts[cands[i].storeIdx].UpdatedAt > s.facts[cands[j].storeIdx].UpdatedAt
			}
			return cands[i].score > cands[j].score
		})
		if len(cands) > limit {
			cands = cands[:limit]
		}
	}

	if isFallback {
		results := make([]MemoryFact, 0, len(cands))
		for _, c := range cands {
			results = append(results, s.facts[c.storeIdx])
		}
		return results, nil
	}

	nowStr := now.UTC().Format(time.RFC3339)
	results := make([]MemoryFact, 0, len(cands))
	for _, c := range cands {
		f := &s.facts[c.storeIdx]
		f.RecallCount++
		f.LastRecalledAt = nowStr
		f.UpdatedAt = nowStr
		if f.StabilityDays <= 0 {
			f.StabilityDays = s.baseHalfLifeDays
		}
		f.StabilityDays = math.Min(365.0, math.Round(f.StabilityDays*1.15*100)/100)
		results = append(results, *f)
	}

	if len(results) > 0 {
		if err := s.saveMemoriesLocked(); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// AppendMessage 将对话记录追加到 conversations/<key>.jsonl，并同步更新人物画像计数。
func (s *Store) AppendMessage(msg ConversationMessage) (ConversationMessage, error) {
	if strings.TrimSpace(msg.Text) == "" && len(msg.Attachments) == 0 {
		return ConversationMessage{}, errors.New("对话消息内容不能为空")
	}
	if strings.TrimSpace(msg.ID) == "" {
		msg.ID = newID("msg")
	}
	if strings.TrimSpace(msg.Channel) == "" {
		msg.Channel = "desktop"
	}
	if strings.TrimSpace(msg.PeerID) == "" {
		msg.PeerID = "owner"
	}
	if strings.TrimSpace(msg.Direction) == "" {
		msg.Direction = "in"
	}
	msg.Timestamp = fsutil.NormalizeTimestampUTC(msg.Timestamp, time.Now().UTC())

	peerKey := buildPeerKey(msg.Channel, msg.PeerID)
	safeKey := sanitizeKey(peerKey)

	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.conversationPath(peerKey)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ConversationMessage{}, fmt.Errorf("创建对话记录目录失败: %w", err)
	}
	_, cacheLoaded := s.convCache[safeKey]
	fileDidNotExist := false
	if !cacheLoaded {
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			fileDidNotExist = true
		}
	}

	line, err := json.Marshal(msg)
	if err != nil {
		return ConversationMessage{}, fmt.Errorf("序列化对话消息失败: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return ConversationMessage{}, fmt.Errorf("打开对话流水文件失败: %w", err)
	}
	_, writeErr := f.Write(append(line, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return ConversationMessage{}, fmt.Errorf("写入对话流水失败: %w", writeErr)
	}
	if closeErr != nil {
		return ConversationMessage{}, fmt.Errorf("关闭对话流水文件失败: %w", closeErr)
	}

	// 同步维护对话尾部缓冲与行计数缓存。
	if entry, ok := s.convCache[safeKey]; ok && entry.loaded {
		if len(entry.tail) >= convTailCacheCap {
			copy(entry.tail, entry.tail[1:])
			entry.tail[len(entry.tail)-1] = msg
		} else {
			entry.tail = append(entry.tail, msg)
		}
		entry.lineCount++
		s.convCache[safeKey] = entry
	} else if fileDidNotExist {
		s.convCache[safeKey] = convCacheEntry{
			tail:      []ConversationMessage{msg},
			lineCount: 1,
			loaded:    true,
		}
	}

	// 当对方发来消息或存在明确 SenderID（非自身）时同步更新人物画像。
	if msg.Direction == "in" && strings.TrimSpace(msg.SenderID) != "" {
		profile := s.profiles[msg.SenderID]
		if profile.PersonID == "" {
			role := "friend"
			rel := "朋友"
			initAffinity := 0.0
			if msg.SenderID == "owner" {
				role = "owner"
				rel = "主人"
				initAffinity = 60.0
			}
			profile = PersonProfile{
				PersonID:      msg.SenderID,
				Role:          role,
				DisplayName:   defaultString(msg.SenderName, msg.SenderID),
				Relationship:  rel,
				Traits:        []string{},
				Preferences:   []string{},
				Affinity:      initAffinity,
				AttitudeLabel: AffinityToLabel(initAffinity),
			}
		} else if trimmedName := strings.TrimSpace(msg.SenderName); trimmedName != "" {
			if msg.SenderID != "owner" || strings.TrimSpace(profile.DisplayName) == "" || profile.DisplayName == "owner" || profile.DisplayName == "主人" || trimmedName != "主人" {
				profile.DisplayName = trimmedName
			}
		}
		if profile.AttitudeLabel == "" {
			profile.AttitudeLabel = AffinityToLabel(profile.Affinity)
		}
		profile.MessageCount++
		profile.LastInteractionAt = msg.Timestamp
		s.profiles[msg.SenderID] = profile
		if err := s.saveProfilesLocked(); err != nil {
			return ConversationMessage{}, err
		}
	}

	return msg, nil
}

// RecentMessages 读取指定会话最近 limit 条对话记录（按时间从旧到新排序）。
func (s *Store) RecentMessages(peerKey string, limit int) ([]ConversationMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.recentMessagesLocked(peerKey, limit)
}

func (s *Store) recentMessagesLocked(peerKey string, limit int) ([]ConversationMessage, error) {
	if limit > 0 && limit <= convTailCacheCap {
		entry, err := s.ensureConvCacheLocked(peerKey)
		if err != nil {
			return nil, err
		}
		if len(entry.tail) == 0 {
			return []ConversationMessage{}, nil
		}
		start := 0
		if len(entry.tail) > limit {
			start = len(entry.tail) - limit
		}
		out := make([]ConversationMessage, len(entry.tail)-start)
		copy(out, entry.tail[start:])
		return out, nil
	}
	if limit > 0 {
		return s.readRecentConversationLocked(peerKey, limit)
	}
	return s.readConversationLocked(peerKey)
}

// RecentMessagesForPeers 跨多个会话合并读取最近对话记录，按时间戳升序排列并支持确定性平局决胜。
func (s *Store) RecentMessagesForPeers(peerKeys []string, limit int) ([]ConversationMessage, error) {
	if len(peerKeys) == 0 {
		return []ConversationMessage{}, nil
	}

	seen := make(map[string]struct{}, len(peerKeys))
	uniqueKeys := make([]string, 0, len(peerKeys))
	for _, pk := range peerKeys {
		trimmed := strings.TrimSpace(pk)
		if trimmed == "" {
			continue
		}
		safe := sanitizeKey(trimmed)
		if _, ok := seen[safe]; ok {
			continue
		}
		seen[safe] = struct{}{}
		uniqueKeys = append(uniqueKeys, safe)
	}
	if len(uniqueKeys) == 0 {
		return []ConversationMessage{}, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	type taggedMsg struct {
		msg     ConversationMessage
		ts      time.Time
		hasTS   bool
		safeKey string
		idx     int
	}

	merged := make([]taggedMsg, 0)
	for _, safeKey := range uniqueKeys {
		msgs, err := s.recentMessagesLocked(safeKey, limit)
		if err != nil {
			return nil, err
		}
		for i, m := range msgs {
			ts, ok := fsutil.ParseTimestamp(m.Timestamp)
			merged = append(merged, taggedMsg{
				msg:     m,
				ts:      ts,
				hasTS:   ok,
				safeKey: safeKey,
				idx:     i,
			})
		}
	}

	if len(merged) == 0 {
		return []ConversationMessage{}, nil
	}

	sort.Slice(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		if a.hasTS && b.hasTS && !a.ts.Equal(b.ts) {
			return a.ts.Before(b.ts)
		}
		if a.hasTS != b.hasTS {
			return a.hasTS
		}
		if a.msg.Timestamp != b.msg.Timestamp {
			return a.msg.Timestamp < b.msg.Timestamp
		}
		if a.safeKey != b.safeKey {
			return a.safeKey < b.safeKey
		}
		return a.idx < b.idx
	})

	if limit > 0 && len(merged) > limit {
		merged = merged[len(merged)-limit:]
	}

	out := make([]ConversationMessage, len(merged))
	for i, item := range merged {
		out[i] = item.msg
	}
	return out, nil
}

// SetBaseHalfLifeDays 支持运行时热更新记忆艾宾浩斯衰退半衰期（天）。
func (s *Store) SetBaseHalfLifeDays(days float64) {
	if days <= 0 {
		return
	}
	s.mu.Lock()
	s.baseHalfLifeDays = days
	s.mu.Unlock()
}

// ContextForShortReply 当输入文本过短（如「嗯嗯」「后来呢」）时拼接最近几条对话上下文，提升召回准确度。
func (s *Store) ContextForShortReply(peerKey string, incomingText string) string {
	trimmed := strings.TrimSpace(incomingText)
	if trimmed == "" {
		return ""
	}
	stripped := stripPunctAndSpace(trimmed)
	if len([]rune(stripped)) >= 8 {
		return trimmed
	}

	msgs, err := s.RecentMessages(peerKey, 4)
	if err != nil || len(msgs) == 0 {
		return trimmed
	}

	parts := make([]string, 0, 4)
	start := max(0, len(msgs)-2)
	for _, m := range msgs[start:] {
		if t := strings.TrimSpace(m.Text); t != "" {
			parts = append(parts, t)
		}
	}
	parts = append(parts, trimmed)
	return strings.Join(parts, " ")
}

// Consolidate 将指定会话中未巩固的连续对话提炼为长期记忆，并更新人物画像计数与偏好（串行互斥防并发重复提取）。
func (s *Store) Consolidate(peerKey string, threshold int) (ConsolidateResult, error) {
	s.consolidateMu.Lock()
	defer s.consolidateMu.Unlock()

	safeKey := sanitizeKey(peerKey)
	res := ConsolidateResult{
		PeerKey: safeKey,
		FactIDs: []string{},
	}

	s.mu.Lock()
	entry, err := s.ensureConvCacheLocked(peerKey)
	if err != nil {
		s.mu.Unlock()
		return ConsolidateResult{}, err
	}
	totalLines := entry.lineCount
	lastLine := s.checkpoints[safeKey]
	if lastLine < 0 || lastLine > totalLines {
		lastLine = 0
	}
	unconsolidatedCount := totalLines - lastLine
	if unconsolidatedCount == 0 || (threshold > 0 && unconsolidatedCount < threshold) {
		s.mu.Unlock()
		return res, nil
	}

	var unconsolidated []ConversationMessage
	if unconsolidatedCount <= len(entry.tail) {
		start := len(entry.tail) - unconsolidatedCount
		unconsolidated = make([]ConversationMessage, unconsolidatedCount)
		copy(unconsolidated, entry.tail[start:])
	} else {
		msgs, readErr := s.readConversationLocked(peerKey)
		if readErr != nil {
			s.mu.Unlock()
			return ConsolidateResult{}, readErr
		}
		totalLines = len(msgs)
		if lastLine > totalLines {
			lastLine = 0
		}
		unconsolidated = msgs[lastLine:]
	}
	s.mu.Unlock()

	if len(unconsolidated) == 0 {
		return res, nil
	}
	if threshold > 0 && len(unconsolidated) < threshold {
		return res, nil
	}

	type candidateFact struct {
		kind     string
		content  string
		keywords []string
		senderID string
		prefText string
	}
	extracted := make([]candidateFact, 0)
	profileChanged := make(map[string]struct{})

	for _, m := range unconsolidated {
		if m.Direction != "in" {
			continue
		}
		if facts := extractFactsFromUtterance(m.Text); len(facts) > 0 {
			for _, cf := range facts {
				extracted = append(extracted, candidateFact{
					kind:     cf.kind,
					content:  cf.content,
					keywords: cf.keywords,
					senderID: m.SenderID,
					prefText: cf.prefText,
				})
			}
		}
	}

	if len(extracted) > 0 {
		batchInputs := make([]RememberInput, 0, len(extracted))
		for _, item := range extracted {
			if strings.TrimSpace(item.content) == "" {
				continue
			}
			batchInputs = append(batchInputs, RememberInput{
				PersonID:   item.senderID,
				Kind:       item.kind,
				Content:    item.content,
				Keywords:   item.keywords,
				Importance: 0.72,
				Source:     "consolidation:" + safeKey,
			})
		}
		if len(batchInputs) > 0 {
			createdFacts, batchErr := s.RememberBatchAt(time.Now().UTC(), batchInputs)
			if batchErr != nil {
				return res, batchErr
			}
			for _, fact := range createdFacts {
				res.CreatedFacts++
				res.FactIDs = append(res.FactIDs, fact.ID)
			}
		}

		s.mu.Lock()
		for _, item := range extracted {
			if item.senderID != "" && item.prefText != "" {
				prof, exists := s.profiles[item.senderID]
				if !exists || prof.PersonID == "" {
					prof = newDefaultProfile(item.senderID)
				} else {
					prof = normalizeLoadedProfile(prof)
				}
				prof.Preferences = mergeUniqueStrings(prof.Preferences, []string{item.prefText})
				s.profiles[item.senderID] = prof
				profileChanged[item.senderID] = struct{}{}
			}
		}
		if len(profileChanged) > 0 {
			if err := s.saveProfilesLocked(); err != nil {
				s.mu.Unlock()
				return res, err
			}
		}
		s.checkpoints[safeKey] = totalLines
		if err := s.saveCheckpointsLocked(); err != nil {
			s.mu.Unlock()
			return res, err
		}
		s.mu.Unlock()
	} else {
		s.mu.Lock()
		s.checkpoints[safeKey] = totalLines
		if err := s.saveCheckpointsLocked(); err != nil {
			s.mu.Unlock()
			return res, err
		}
		s.mu.Unlock()
	}

	res.ProcessedMessages = len(unconsolidated)
	res.UpdatedProfiles = len(profileChanged)
	return res, nil
}

// GetProfile 获取指定人物档案。
func (s *Store) GetProfile(personID string) (PersonProfile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.profiles[personID]
	return p, ok
}

// UpsertProfile 新增或更新人物档案并落盘。
func (s *Store) UpsertProfile(profile PersonProfile) (PersonProfile, error) {
	if strings.TrimSpace(profile.PersonID) == "" {
		return PersonProfile{}, errors.New("personId 不能为空")
	}
	profile = normalizeLoadedProfile(profile)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.profiles[profile.PersonID] = profile
	if err := s.saveProfilesLocked(); err != nil {
		return PersonProfile{}, err
	}
	return profile, nil
}

// UpdateProfile 显式更新人物档案的显示名、昵称、备注与特征标签并落盘。
func (s *Store) UpdateProfile(personID, displayName, nickname, notes string, traits []string) (PersonProfile, error) {
	id := strings.TrimSpace(personID)
	if id == "" {
		return PersonProfile{}, errors.New("personId 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.profiles[id]
	if !ok {
		p = newDefaultProfile(id)
	} else {
		p = normalizeLoadedProfile(p)
	}

	if trimmedName := strings.TrimSpace(displayName); trimmedName != "" {
		p.DisplayName = trimmedName
	}
	p.Nickname = strings.TrimSpace(nickname)
	p.Notes = strings.TrimSpace(notes)
	p.Traits = mergeUniqueStrings(nil, traits)
	p = normalizeLoadedProfile(p)

	s.profiles[id] = p
	if err := s.saveProfilesLocked(); err != nil {
		return PersonProfile{}, err
	}
	return p, nil
}

// EnrichProfile 在不覆盖已有信息的前提下增量补充人物昵称、特征标签与备注。
func (s *Store) EnrichProfile(personID, nickname string, addTraits []string, appendNote string) (PersonProfile, error) {
	id := strings.TrimSpace(personID)
	if id == "" {
		return PersonProfile{}, errors.New("personId 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.profiles[id]
	changed := false
	if !ok {
		p = newDefaultProfile(id)
		changed = true
	} else {
		norm := normalizeLoadedProfile(p)
		if norm.AttitudeLabel != p.AttitudeLabel {
			changed = true
		}
		p = norm
	}

	if trimmedNick := strings.TrimSpace(nickname); trimmedNick != "" && p.Nickname != trimmedNick {
		p.Nickname = trimmedNick
		changed = true
	}
	if len(addTraits) > 0 {
		mergedTraits := mergeUniqueStrings(p.Traits, addTraits)
		if len(mergedTraits) != len(p.Traits) {
			p.Traits = mergedTraits
			changed = true
		}
	}
	if trimmedNote := strings.TrimSpace(appendNote); trimmedNote != "" {
		baseNotes := strings.TrimSpace(p.Notes)
		if baseNotes == "" {
			p.Notes = trimmedNote
			changed = true
		} else if !strings.Contains(baseNotes, trimmedNote) {
			p.Notes = baseNotes + "\n" + trimmedNote
			changed = true
		}
	}

	if changed {
		s.profiles[id] = p
		if err := s.saveProfilesLocked(); err != nil {
			return PersonProfile{}, err
		}
	}
	return p, nil
}

func newDefaultProfile(personID string) PersonProfile {
	role := "friend"
	rel := "朋友"
	initAffinity := 0.0
	display := personID
	if personID == "owner" {
		role = "owner"
		rel = "主人"
		initAffinity = 60.0
		display = "主人"
	}
	return PersonProfile{
		PersonID:      personID,
		Role:          role,
		DisplayName:   display,
		Relationship:  rel,
		Traits:        []string{},
		Preferences:   []string{},
		Affinity:      initAffinity,
		AttitudeLabel: AffinityToLabel(initAffinity),
	}
}

// AffinityToLabel 将 [-100, +100] 好感度分值映射为明确态度标签。
func AffinityToLabel(score float64) string {
	switch {
	case score <= -60:
		return "非常讨厌"
	case score <= -25:
		return "有点反感"
	case score < -5:
		return "保持距离"
	case score <= 15:
		return "平淡礼貌"
	case score <= 45:
		return "挺有好感"
	case score <= 75:
		return "很喜欢"
	default:
		return "超级喜欢"
	}
}

// EnsureProfile 确保指定人物存在档案并在首次建立时赋予合理初始好感，后续仅补充空字段。
func (s *Store) EnsureProfile(personID, role, displayName, relationship string) (PersonProfile, error) {
	id := strings.TrimSpace(personID)
	if id == "" {
		return PersonProfile{}, errors.New("personId 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.profiles[id]
	changed := false
	if !ok {
		initAffinity := 0.0
		fallbackName := id
		if role == "owner" || id == "owner" {
			initAffinity = 60.0
			fallbackName = "主人"
		}
		p = PersonProfile{
			PersonID:      id,
			Role:          defaultString(role, "friend"),
			DisplayName:   defaultString(strings.TrimSpace(displayName), fallbackName),
			Relationship:  defaultString(relationship, "朋友"),
			Traits:        []string{},
			Preferences:   []string{},
			Affinity:      initAffinity,
			AttitudeLabel: AffinityToLabel(initAffinity),
		}
		changed = true
	} else {
		if trimmedName := strings.TrimSpace(displayName); trimmedName != "" && p.DisplayName != trimmedName {
			if id != "owner" || strings.TrimSpace(p.DisplayName) == "" || p.DisplayName == "owner" || p.DisplayName == "主人" || trimmedName != "主人" {
				p.DisplayName = trimmedName
				changed = true
			}
		}
		if strings.TrimSpace(role) != "" && (p.Role == "" || role == "owner") && p.Role != role {
			p.Role = role
			changed = true
		}
		if strings.TrimSpace(relationship) != "" && (p.Relationship == "" || relationship == "主人") && p.Relationship != relationship {
			p.Relationship = relationship
			changed = true
		}
		norm := normalizeLoadedProfile(p)
		if norm.AttitudeLabel != p.AttitudeLabel {
			changed = true
		}
		p = norm
	}

	if changed {
		s.profiles[id] = p
		if err := s.saveProfilesLocked(); err != nil {
			return PersonProfile{}, err
		}
	}
	return p, nil
}

// AdjustAffinityAt 动态增减指定人物的好感度分值（超过 7 天未互动自动微弱向中立缓和），并更新态度标签与原因。
func (s *Store) AdjustAffinityAt(now time.Time, personID string, delta float64, reason string) (PersonProfile, error) {
	id := strings.TrimSpace(personID)
	if id == "" {
		return PersonProfile{}, errors.New("personId 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.profiles[id]
	if !ok {
		initAffinity := 0.0
		role := "friend"
		rel := "朋友"
		if id == "owner" {
			initAffinity = 60.0
			role = "owner"
			rel = "主人"
		}
		p = PersonProfile{
			PersonID:      id,
			Role:          role,
			DisplayName:   id,
			Relationship:  rel,
			Traits:        []string{},
			Preferences:   []string{},
			Affinity:      initAffinity,
			AttitudeLabel: AffinityToLabel(initAffinity),
		}
	} else {
		p = normalizeLoadedProfile(p)
	}

	score := p.Affinity
	if lastTs, okTs := fsutil.ParseTimestamp(p.AffinityUpdatedAt); okTs {
		if gapDays := now.Sub(lastTs).Hours() / 24.0; gapDays > 7 {
			relax := math.Min(10.0, (gapDays-7.0)*0.5)
			if score > 15 {
				score = math.Max(15, score-relax)
			} else if score < -5 {
				score = math.Min(-5, score+relax)
			}
		}
	}

	score = clampAffinity(score + delta)
	p.Affinity = score
	p.AttitudeLabel = AffinityToLabel(score)
	p.LastAffinityDelta = delta
	if trimmedReason := strings.TrimSpace(reason); trimmedReason != "" {
		p.AffinityReason = trimmedReason
	}
	p.AffinityUpdatedAt = now.UTC().Format(time.RFC3339)

	s.profiles[id] = p
	if err := s.saveProfilesLocked(); err != nil {
		return PersonProfile{}, err
	}
	return p, nil
}

// ListProfiles 返回所有已记录的人物档案列表。
func (s *Store) ListProfiles() []PersonProfile {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]PersonProfile, 0, len(s.profiles))
	for _, p := range s.profiles {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		ti, okI := fsutil.ParseTimestamp(out[i].LastInteractionAt)
		tj, okJ := fsutil.ParseTimestamp(out[j].LastInteractionAt)
		if okI && okJ && !ti.Equal(tj) {
			return ti.After(tj)
		}
		if out[i].LastInteractionAt != out[j].LastInteractionAt {
			return out[i].LastInteractionAt > out[j].LastInteractionAt
		}
		return out[i].PersonID < out[j].PersonID
	})
	return out
}

// NormalizeQQOpenID 规范化 QQ OpenID（去除首尾空白及可选的 qq: 前缀）。
func NormalizeQQOpenID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 3 && strings.EqualFold(trimmed[:3], "qq:") {
		trimmed = strings.TrimSpace(trimmed[3:])
	}
	return trimmed
}

// MatchesOwnerOpenID 判断候选 personId 是否指向已绑定的主人 QQ OpenID（兼容 raw openId、qq:<openId> 与大小写差异）。
func MatchesOwnerOpenID(candidatePersonID, ownerOpenID string) bool {
	normOwner := NormalizeQQOpenID(ownerOpenID)
	if normOwner == "" {
		return false
	}
	cand := strings.TrimSpace(candidatePersonID)
	if cand == "" || cand == "owner" || cand == "pet" {
		return false
	}
	normCand := NormalizeQQOpenID(cand)
	return normCand != "" && strings.EqualFold(normCand, normOwner)
}

// MergeIntoOwner 将与 ownerOpenID 匹配的历史 QQ 档案、专属记忆及对话发送者统一归并入 owner 档案。
func (s *Store) MergeIntoOwner(ownerOpenID, ownerCall string) (MergeOwnerResult, error) {
	normOwner := NormalizeQQOpenID(ownerOpenID)
	if normOwner == "" {
		return MergeOwnerResult{}, nil
	}
	callName := strings.TrimSpace(ownerCall)

	s.mu.Lock()
	defer s.mu.Unlock()

	var res MergeOwnerResult

	matchedKeys := make([]string, 0, 2)
	for k := range s.profiles {
		if MatchesOwnerOpenID(k, normOwner) {
			matchedKeys = append(matchedKeys, k)
		}
	}
	sort.Strings(matchedKeys)

	if len(matchedKeys) > 0 {
		ownerProf, hasOwner := s.profiles["owner"]
		if !hasOwner {
			promoted := normalizeLoadedProfile(s.profiles[matchedKeys[0]])
			promoted.PersonID = "owner"
			promoted.Role = "owner"
			promoted.Relationship = "主人"
			if callName != "" {
				promoted.DisplayName = callName
			} else if !isMeaningfulOwnerDisplayName(promoted.DisplayName, normOwner) {
				promoted.DisplayName = "主人"
			}
			if promoted.Affinity == 0 && strings.TrimSpace(promoted.AffinityUpdatedAt) == "" {
				promoted.Affinity = 60.0
			}
			promoted = normalizeLoadedProfile(promoted)
			for _, k := range matchedKeys[1:] {
				promoted = mergeProfileIntoOwner(promoted, normalizeLoadedProfile(s.profiles[k]), normOwner, callName)
			}
			ownerProf = promoted
		} else {
			ownerProf = normalizeLoadedProfile(ownerProf)
			ownerProf.PersonID = "owner"
			ownerProf.Role = "owner"
			ownerProf.Relationship = "主人"
			if callName != "" {
				ownerProf.DisplayName = callName
			}
			for _, k := range matchedKeys {
				ownerProf = mergeProfileIntoOwner(ownerProf, normalizeLoadedProfile(s.profiles[k]), normOwner, callName)
			}
		}

		for _, k := range matchedKeys {
			delete(s.profiles, k)
		}
		s.profiles["owner"] = ownerProf
		if err := s.saveProfilesLocked(); err != nil {
			return res, err
		}
		res.MergedProfiles = len(matchedKeys)
	}

	for i := range s.facts {
		if MatchesOwnerOpenID(s.facts[i].PersonID, normOwner) {
			s.facts[i].PersonID = "owner"
			res.RewrittenFacts++
		}
	}
	if res.RewrittenFacts > 0 {
		if err := s.saveMemoriesLocked(); err != nil {
			return res, err
		}
	}

	ownerDisplay := callName
	if ownerDisplay == "" {
		if p, ok := s.profiles["owner"]; ok && strings.TrimSpace(p.DisplayName) != "" {
			ownerDisplay = strings.TrimSpace(p.DisplayName)
		} else {
			ownerDisplay = "主人"
		}
	}
	rewrittenConvs, err := s.rewriteConversationsOwnerLocked(normOwner, ownerDisplay)
	if err != nil {
		return res, err
	}
	res.RewrittenConversations = rewrittenConvs

	return res, nil
}

func isMeaningfulOwnerDisplayName(name, normOwner string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "owner" || trimmed == "主人" {
		return false
	}
	return !strings.EqualFold(NormalizeQQOpenID(trimmed), normOwner)
}

func mergeProfileIntoOwner(base, src PersonProfile, normOwner, ownerCall string) PersonProfile {
	base.PersonID = "owner"
	base.Role = "owner"
	base.Relationship = "主人"

	if ownerCall != "" {
		base.DisplayName = ownerCall
	} else if !isMeaningfulOwnerDisplayName(base.DisplayName, normOwner) && isMeaningfulOwnerDisplayName(src.DisplayName, normOwner) {
		base.DisplayName = strings.TrimSpace(src.DisplayName)
	} else if strings.TrimSpace(base.DisplayName) == "" {
		base.DisplayName = "主人"
	}

	if strings.TrimSpace(base.Nickname) == "" && strings.TrimSpace(src.Nickname) != "" {
		base.Nickname = strings.TrimSpace(src.Nickname)
	}
	base.Traits = mergeUniqueStrings(base.Traits, src.Traits)
	base.Preferences = mergeUniqueStrings(base.Preferences, src.Preferences)

	baseNotes := strings.TrimSpace(base.Notes)
	srcNotes := strings.TrimSpace(src.Notes)
	if srcNotes != "" {
		if baseNotes == "" {
			base.Notes = srcNotes
		} else if !strings.Contains(baseNotes, srcNotes) {
			base.Notes = baseNotes + "\n" + srcNotes
		}
	}

	base.MessageCount += src.MessageCount
	base.LastInteractionAt = pickLaterTimestamp(base.LastInteractionAt, src.LastInteractionAt)

	if shouldAdoptSourceAffinity(base, src) {
		base.Affinity = src.Affinity
		base.AffinityReason = src.AffinityReason
		base.AffinityUpdatedAt = src.AffinityUpdatedAt
		base.LastAffinityDelta = src.LastAffinityDelta
	}
	base.Affinity = clampAffinity(base.Affinity)
	base.AttitudeLabel = AffinityToLabel(base.Affinity)
	return base
}

func pickLaterTimestamp(a, b string) string {
	ta, okA := fsutil.ParseTimestamp(a)
	tb, okB := fsutil.ParseTimestamp(b)
	switch {
	case okA && okB:
		if tb.After(ta) {
			return tb.UTC().Format(time.RFC3339)
		}
		return ta.UTC().Format(time.RFC3339)
	case okB:
		return tb.UTC().Format(time.RFC3339)
	case okA:
		return ta.UTC().Format(time.RFC3339)
	case strings.TrimSpace(b) > strings.TrimSpace(a):
		return strings.TrimSpace(b)
	default:
		return strings.TrimSpace(a)
	}
}

func shouldAdoptSourceAffinity(base, src PersonProfile) bool {
	tb, okB := fsutil.ParseTimestamp(base.AffinityUpdatedAt)
	ts, okS := fsutil.ParseTimestamp(src.AffinityUpdatedAt)
	switch {
	case okB && okS:
		return ts.After(tb)
	case !okB && okS:
		return true
	case okB && !okS:
		return false
	default:
		return strings.TrimSpace(base.AffinityReason) == "" && strings.TrimSpace(src.AffinityReason) != ""
	}
}

func (s *Store) rewriteConversationsOwnerLocked(normOwner, ownerDisplay string) (int, error) {
	convDir := filepath.Join(s.baseDir, "conversations")
	entries, err := os.ReadDir(convDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("扫描对话记录目录失败: %w", err)
	}

	rewrittenFiles := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(convDir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return rewrittenFiles, fmt.Errorf("读取对话流水失败 (%s): %w", entry.Name(), err)
		}

		lines := strings.Split(string(raw), "\n")
		fileChanged := false
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			var msg ConversationMessage
			if err := json.Unmarshal([]byte(trimmed), &msg); err != nil {
				continue
			}
			if msg.Direction == "in" && MatchesOwnerOpenID(msg.SenderID, normOwner) {
				origSenderID := strings.TrimSpace(msg.SenderID)
				msg.SenderID = "owner"
				trimmedName := strings.TrimSpace(msg.SenderName)
				if trimmedName == "" || trimmedName == origSenderID || strings.EqualFold(NormalizeQQOpenID(trimmedName), normOwner) {
					msg.SenderName = ownerDisplay
				}
				encoded, err := json.Marshal(msg)
				if err != nil {
					return rewrittenFiles, fmt.Errorf("序列化归并对话失败 (%s): %w", entry.Name(), err)
				}
				lines[i] = string(encoded)
				fileChanged = true
			}
		}

		if fileChanged {
			if err := fsutil.AtomicWriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
				return rewrittenFiles, err
			}
			delete(s.convCache, strings.TrimSuffix(entry.Name(), ".jsonl"))
			rewrittenFiles++
		}
	}
	return rewrittenFiles, nil
}

func (s *Store) ensureConvCacheLocked(peerKey string) (convCacheEntry, error) {
	safeKey := sanitizeKey(peerKey)
	if entry, ok := s.convCache[safeKey]; ok && entry.loaded {
		return entry, nil
	}

	path := s.conversationPath(peerKey)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			entry := convCacheEntry{
				tail:      []ConversationMessage{},
				lineCount: 0,
				loaded:    true,
			}
			s.convCache[safeKey] = entry
			return entry, nil
		}
		return convCacheEntry{}, fmt.Errorf("打开对话历史文件失败: %w", err)
	}
	defer f.Close()

	ring := make([]ConversationMessage, convTailCacheCap)
	count := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg ConversationMessage
		if err := json.Unmarshal([]byte(line), &msg); err == nil {
			ring[count%convTailCacheCap] = msg
			count++
		}
	}
	if err := scanner.Err(); err != nil {
		return convCacheEntry{}, fmt.Errorf("读取对话历史失败: %w", err)
	}

	var tail []ConversationMessage
	if count <= convTailCacheCap {
		tail = make([]ConversationMessage, count)
		copy(tail, ring[:count])
	} else {
		start := count % convTailCacheCap
		tail = make([]ConversationMessage, 0, convTailCacheCap)
		tail = append(tail, ring[start:]...)
		tail = append(tail, ring[:start]...)
	}
	entry := convCacheEntry{
		tail:      tail,
		lineCount: count,
		loaded:    true,
	}
	s.convCache[safeKey] = entry
	return entry, nil
}

func (s *Store) readRecentConversationLocked(peerKey string, limit int) ([]ConversationMessage, error) {
	path := s.conversationPath(peerKey)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []ConversationMessage{}, nil
		}
		return nil, fmt.Errorf("打开对话历史文件失败: %w", err)
	}
	defer f.Close()

	ring := make([]ConversationMessage, limit)
	count := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg ConversationMessage
		if err := json.Unmarshal([]byte(line), &msg); err == nil {
			ring[count%limit] = msg
			count++
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取对话历史失败: %w", err)
	}
	var out []ConversationMessage
	if count <= limit {
		out = make([]ConversationMessage, count)
		copy(out, ring[:count])
	} else {
		start := count % limit
		out = make([]ConversationMessage, 0, limit)
		out = append(out, ring[start:]...)
		out = append(out, ring[:start]...)
	}
	// 当 limit >= convTailCacheCap 时顺带刷新尾部缓存，避免重复全量扫描。
	if limit >= convTailCacheCap {
		tailStart := 0
		if len(out) > convTailCacheCap {
			tailStart = len(out) - convTailCacheCap
		}
		tail := make([]ConversationMessage, len(out)-tailStart)
		copy(tail, out[tailStart:])
		s.convCache[sanitizeKey(peerKey)] = convCacheEntry{
			tail:      tail,
			lineCount: count,
			loaded:    true,
		}
	}
	return out, nil
}

func (s *Store) readConversationLocked(peerKey string) ([]ConversationMessage, error) {
	path := s.conversationPath(peerKey)
	safeKey := sanitizeKey(peerKey)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.convCache[safeKey] = convCacheEntry{
				tail:      []ConversationMessage{},
				lineCount: 0,
				loaded:    true,
			}
			return []ConversationMessage{}, nil
		}
		return nil, fmt.Errorf("打开对话历史文件失败: %w", err)
	}
	defer f.Close()

	out := make([]ConversationMessage, 0)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg ConversationMessage
		if err := json.Unmarshal([]byte(line), &msg); err == nil {
			out = append(out, msg)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取对话历史失败: %w", err)
	}

	tailStart := 0
	if len(out) > convTailCacheCap {
		tailStart = len(out) - convTailCacheCap
	}
	tail := make([]ConversationMessage, len(out)-tailStart)
	copy(tail, out[tailStart:])
	s.convCache[safeKey] = convCacheEntry{
		tail:      tail,
		lineCount: len(out),
		loaded:    true,
	}
	return out, nil
}

// Tokenize 执行中文单字 + 二元 Bigram 与英文小写词项切分。
func Tokenize(text string) []string {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return []string{}
	}

	tokens := make([]string, 0, len(lower)/2)
	var asciiBuf strings.Builder
	var cjkRun []rune

	flushASCII := func() {
		if asciiBuf.Len() > 0 {
			tokens = append(tokens, asciiBuf.String())
			asciiBuf.Reset()
		}
	}
	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		for i, r := range cjkRun {
			tokens = append(tokens, string(r))
			if i+1 < len(cjkRun) {
				tokens = append(tokens, string([]rune{r, cjkRun[i+1]}))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range lower {
		switch {
		case isCJK(r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			flushCJK()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return tokens
}

func buildFactTokenStats(d MemoryFact) factTokenStats {
	full := d.Content + " " + strings.Join(d.Keywords, " ") + " " + d.Kind
	toks := Tokenize(full)
	tf := make(map[string]int, len(toks))
	for _, tok := range toks {
		tf[tok]++
	}
	return factTokenStats{
		docLen: len(toks),
		tf:     tf,
	}
}

func (s *Store) scoreBM25CachedLocked(docs []MemoryFact, query string) []float64 {
	n := len(docs)
	if n == 0 {
		return []float64{}
	}
	if s.factTokens == nil {
		s.factTokens = make(map[string]factTokenStats, n)
	}
	statsList := make([]factTokenStats, n)
	for i, d := range docs {
		if d.ID != "" {
			if cached, ok := s.factTokens[d.ID]; ok {
				statsList[i] = cached
				continue
			}
		}
		computed := buildFactTokenStats(d)
		if d.ID != "" {
			s.factTokens[d.ID] = computed
		}
		statsList[i] = computed
	}
	return scoreBM25FromStats(statsList, query)
}

func scoreBM25FromStats(statsList []factTokenStats, query string) []float64 {
	n := len(statsList)
	scores := make([]float64, n)
	if n == 0 {
		return scores
	}

	qTokens := uniqueStrings(Tokenize(query))
	if len(qTokens) == 0 {
		return scores
	}

	df := make(map[string]int, len(qTokens)*2)
	totalLen := 0

	for _, st := range statsList {
		totalLen += st.docLen
		for tok := range st.tf {
			df[tok]++
		}
	}

	avgLen := float64(totalLen) / float64(n)
	if avgLen <= 0 {
		avgLen = 1
	}

	const k1 = 1.5
	const b = 0.75

	for i, st := range statsList {
		tfMap := st.tf
		dl := float64(st.docLen)
		var sum float64
		for _, qt := range qTokens {
			tf := float64(tfMap[qt])
			if tf == 0 {
				continue
			}
			dfVal := float64(df[qt])
			idf := math.Log((float64(n)-dfVal+0.5)/(dfVal+0.5) + 1.0)
			numer := tf * (k1 + 1.0)
			denom := tf + k1*(1.0-b+b*(dl/avgLen))
			sum += idf * (numer / denom)
		}
		scores[i] = sum
	}
	return scores
}

func ebbinghausRetention(fact MemoryFact, now time.Time, defaultHalfLife float64) float64 {
	refTimeStr := fact.LastRecalledAt
	if refTimeStr == "" {
		refTimeStr = fact.UpdatedAt
	}
	if refTimeStr == "" {
		refTimeStr = fact.CreatedAt
	}
	refTime, err := time.Parse(time.RFC3339, refTimeStr)
	if err != nil {
		return 1.0
	}
	days := now.Sub(refTime).Hours() / 24.0
	if days <= 0 {
		return 1.0
	}

	base := fact.StabilityDays
	if base <= 0 {
		base = defaultHalfLife
	}
	effectiveHalfLife := base * (1.0 + math.Log2(1.0+float64(fact.RecallCount)))
	return math.Exp(-days / effectiveHalfLife)
}

func isConflictingMemory(oldFact, newFact MemoryFact) bool {
	if strings.TrimSpace(oldFact.PersonID) != strings.TrimSpace(newFact.PersonID) {
		return false
	}
	if oldFact.Kind != newFact.Kind {
		return false
	}
	// 历史事件（event）属于时间线累加记录，除非显式指定 supersedesId，否则不因关键词重合而覆写旧事件。
	if newFact.Kind == "event" {
		return false
	}
	// 普通客观事实（fact）仅在明确存在状态变更词时才允许软取代旧记忆。
	hasChangeCue := containsStateChangeCue(newFact.Content)
	if newFact.Kind == "fact" && !hasChangeCue {
		return false
	}

	// 检查关键词交集（过滤过短单字）。
	kwOverlap := 0
	oldKW := make(map[string]struct{}, len(oldFact.Keywords))
	for _, k := range oldFact.Keywords {
		lk := strings.ToLower(strings.TrimSpace(k))
		if len([]rune(lk)) >= 2 {
			oldKW[lk] = struct{}{}
		}
	}
	for _, k := range newFact.Keywords {
		lk := strings.ToLower(strings.TrimSpace(k))
		if _, ok := oldKW[lk]; ok {
			kwOverlap++
		}
	}

	// 提取实质词汇（去除高频通用动词/代词）判断主题重叠度。
	oldCore := coreBigrams(oldFact.Content)
	newCore := coreBigrams(newFact.Content)
	overlap := 0
	var jaccard float64
	if len(oldCore) > 0 && len(newCore) > 0 {
		for k := range newCore {
			if _, ok := oldCore[k]; ok {
				overlap++
			}
		}
		union := len(oldCore) + len(newCore) - overlap
		if union > 0 {
			jaccard = float64(overlap) / float64(union)
		}
	}

	if hasChangeCue {
		return kwOverlap >= 1 || (overlap >= 2 && jaccard >= 0.2)
	}
	// 无明确状态变更词时，避免仅因 1 个泛关键词（如“周末”“喜欢”）重合就误杀不相关喜好。
	if kwOverlap >= 2 {
		return true
	}
	if kwOverlap >= 1 && overlap >= 2 && jaccard >= 0.35 {
		return true
	}
	return overlap >= 3 && jaccard >= 0.45
}

func containsStateChangeCue(content string) bool {
	cues := []string{"改", "换成", "改喝", "改吃", "改为", "变成", "不再", "已经不", "戒掉", "其实", "搬到", "换了", "辞职", "入职"}
	for _, cue := range cues {
		if strings.Contains(content, cue) {
			return true
		}
	}
	return false
}

var stopWords = map[string]struct{}{
	"用户": {}, "主人": {}, "喜欢": {}, "讨厌": {}, "偏好": {}, "习惯": {},
	"现在": {}, "以后": {}, "以前": {}, "一直": {}, "其实": {}, "非常": {},
	"比较": {}, "可以": {}, "不能": {}, "不要": {}, "每天": {}, "最近": {},
}

func coreBigrams(text string) map[string]struct{} {
	toks := Tokenize(text)
	out := make(map[string]struct{})
	for _, tok := range toks {
		if len([]rune(tok)) < 2 {
			continue
		}
		if _, isStop := stopWords[tok]; isStop {
			continue
		}
		out[tok] = struct{}{}
	}
	return out
}

type extractedFact struct {
	kind     string
	content  string
	keywords []string
	prefText string
}

var (
	prefLikeRegex    = regexp.MustCompile(`(?:我|本人)?(?:最?喜欢|爱吃|爱喝|常喝|改喝|偏爱)([^，。！？\n]{2,24})`)
	prefDislikeRegex = regexp.MustCompile(`(?:我|本人)?(?:不喜欢|讨厌|不吃|忌口|过敏)([^，。！？\n]{2,24})`)
	callRegex        = regexp.MustCompile(`(?:以后)?叫我([^，。！？\n]{1,12})`)
)

func extractFactsFromUtterance(text string) []extractedFact {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return nil
	}
	var out []extractedFact

	if m := prefLikeRegex.FindStringSubmatch(cleaned); len(m) == 2 {
		obj := strings.TrimSpace(m[1])
		out = append(out, extractedFact{
			kind:     "preference",
			content:  "用户偏好：" + strings.TrimSpace(m[0]),
			keywords: extractAutoKeywords(obj),
			prefText: obj,
		})
	}
	if m := prefDislikeRegex.FindStringSubmatch(cleaned); len(m) == 2 {
		obj := strings.TrimSpace(m[1])
		out = append(out, extractedFact{
			kind:     "boundary",
			content:  "用户忌口/不喜欢：" + obj,
			keywords: extractAutoKeywords(obj),
			prefText: "忌:" + obj,
		})
	}
	if m := callRegex.FindStringSubmatch(cleaned); len(m) == 2 {
		name := strings.TrimSpace(m[1])
		out = append(out, extractedFact{
			kind:     "relation",
			content:  "用户希望被称呼为：" + name,
			keywords: []string{"称呼", name},
			prefText: "",
		})
	}
	return out
}

func extractAutoKeywords(text string) []string {
	toks := Tokenize(text)
	seen := make(map[string]struct{})
	out := make([]string, 0, 6)
	for _, tok := range toks {
		if len([]rune(tok)) < 2 {
			continue
		}
		if _, stop := stopWords[tok]; stop {
			continue
		}
		if _, ok := seen[tok]; ok {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
		if len(out) >= 6 {
			break
		}
	}
	return out
}

func normalizeKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "preference", "fact", "event", "relation", "boundary":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return "fact"
	}
}

func sanitizeKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "default"
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	res := b.String()
	if res == "" {
		return "default"
	}
	return res
}

// BuildPeerKey 统一生成对话通道与对端会话标识（双下划线分隔）。
func BuildPeerKey(channel, peerID string) string {
	return buildPeerKey(channel, peerID)
}

func normalizeLoadedProfile(p PersonProfile) PersonProfile {
	p.Traits = nonNilSlice(p.Traits)
	p.Preferences = nonNilSlice(p.Preferences)
	if p.PersonID == "owner" && p.Affinity == 0 && strings.TrimSpace(p.AffinityUpdatedAt) == "" && strings.TrimSpace(p.AttitudeLabel) == "" {
		p.Affinity = 60.0
	}
	p.Affinity = clampAffinity(p.Affinity)
	if strings.TrimSpace(p.AttitudeLabel) == "" {
		p.AttitudeLabel = AffinityToLabel(p.Affinity)
	}
	return p
}

func clampAffinity(score float64) float64 {
	if math.IsNaN(score) {
		return 0
	}
	if score < -100 {
		return -100
	}
	if score > 100 {
		return 100
	}
	return math.Round(score*10) / 10
}

func buildPeerKey(channel, peerID string) string {
	c := strings.TrimSpace(channel)
	p := strings.TrimSpace(peerID)
	if c == "" {
		return p
	}
	if strings.HasPrefix(p, c+"__") {
		return p
	}
	return c + "__" + p
}

func stripPunctAndSpace(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func normalizeCompareText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func cleanKeywords(kws []string) []string {
	out := make([]string, 0, len(kws))
	seen := make(map[string]struct{}, len(kws))
	for _, kw := range kws {
		t := strings.TrimSpace(kw)
		if t == "" {
			continue
		}
		lk := strings.ToLower(t)
		if _, ok := seen[lk]; ok {
			continue
		}
		seen[lk] = struct{}{}
		out = append(out, t)
	}
	return out
}

func mergeUniqueStrings(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, item := range list {
			t := strings.TrimSpace(item)
			if t == "" {
				continue
			}
			if _, ok := seen[t]; ok {
				continue
			}
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

func uniqueStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func containsKeywordFold(kws []string, qLower string) bool {
	for _, kw := range kws {
		if strings.Contains(strings.ToLower(kw), qLower) {
			return true
		}
	}
	return false
}

func nonNilSlice(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF)
}

func defaultString(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func newID(prefix string) string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(buf[:]))
}
