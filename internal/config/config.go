package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"geminipet/internal/fsutil"
	"geminipet/personas"
)

const (
	appDirName     = "GeminiPet"
	envDataDirName = "GEMINI_PET_DATA_DIR"
)

// AppConfig 定义 GeminiPet 全局持久化配置，JSON 字段与前端契约保持严格一致。
type AppConfig struct {
	Enabled        bool              `json:"enabled"`
	DryRun         bool              `json:"dryRun"`
	CloseToTaskbar bool              `json:"closeToTaskbar"`
	Persona        string            `json:"persona"`
	Theme          string            `json:"theme"`
	QQ             QQConfig          `json:"qq"`
	Agy            AgyConfig         `json:"agy"`
	ImageGen       ImageGenConfig    `json:"imageGen"`
	Chat           ChatConfig        `json:"chat"`
	Memory         MemoryConfig      `json:"memory"`
	Autonomy       AutonomyConfig    `json:"autonomy"`
	Preferences    PreferencesConfig `json:"preferences"`
}

// QQConfig 定义 QQ 官方机器人接入配置。
type QQConfig struct {
	AppID       string   `json:"appId"`
	AppSecret   string   `json:"appSecret"`
	Sandbox     bool     `json:"sandbox"`
	OwnerOpenID string   `json:"ownerOpenId"`
	AllowC2C    []string `json:"allowC2c"`
	AllowGroups []string `json:"allowGroups"`
}

// AgyConfig 定义 Antigravity CLI 大脑运行配置。
type AgyConfig struct {
	BinaryPath           string `json:"binaryPath"`
	Model                string `json:"model"`
	PersistentStream     bool   `json:"persistentStream"`
	MaxTurnsBeforeRotate int    `json:"maxTurnsBeforeRotate"`
	IdleRotateMinutes    int    `json:"idleRotateMinutes"`
	TurnTimeoutSecs      int    `json:"turnTimeoutSecs"`
}

// ImageGenConfig 定义外置 OpenAI 规范生图接口配置。
type ImageGenConfig struct {
	Enabled        bool   `json:"enabled"`
	BaseURL        string `json:"baseUrl"`
	APIKey         string `json:"apiKey"`
	Model          string `json:"model"`
	Quality        string `json:"quality"`
	Style          string `json:"style"`
	ResponseFormat string `json:"responseFormat"`
	TimeoutSecs    int    `json:"timeoutSecs"`
}

// IsExternalActive 判断外置 OpenAI 生图接口是否已启用且配置完整。
func (c ImageGenConfig) IsExternalActive() bool {
	return c.Enabled && isValidHTTPURL(c.BaseURL) && strings.TrimSpace(c.Model) != ""
}

// RedactedImageGenConfig 为向前端暴露的脱敏版外置生图配置，不泄露 APIKey 原文。
type RedactedImageGenConfig struct {
	Enabled          bool   `json:"enabled"`
	BaseURL          string `json:"baseUrl"`
	APIKeyConfigured bool   `json:"apiKeyConfigured"`
	APIKeyMasked     string `json:"apiKeyMasked"`
	Model            string `json:"model"`
	Quality          string `json:"quality"`
	Style            string `json:"style"`
	ResponseFormat   string `json:"responseFormat"`
	TimeoutSecs      int    `json:"timeoutSecs"`
}

// ChatConfig 定义聊天节奏与气泡拆分配置。
type ChatConfig struct {
	DebounceMs         int `json:"debounceMs"`
	MaxBubblesC2C      int `json:"maxBubblesC2c"`
	MaxBubblesGroup    int `json:"maxBubblesGroup"`
	MinTypingDelayMs   int `json:"minTypingDelayMs"`
	MaxTypingDelayMs   int `json:"maxTypingDelayMs"`
	RecentHistoryLimit int `json:"recentHistoryLimit"`
}

// MemoryConfig 定义记忆检索与巩固参数。
type MemoryConfig struct {
	RecallLimit            int     `json:"recallLimit"`
	BaseHalfLifeDays       float64 `json:"baseHalfLifeDays"`
	ConsolidationThreshold int     `json:"consolidationThreshold"`
}

// QuietHoursConfig 定义夜间免打扰时段配置。
type QuietHoursConfig struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

// AutonomyConfig 定义主动行为与配额门闸配置。
type AutonomyConfig struct {
	ProactiveEnabled           bool             `json:"proactiveEnabled"`
	TickIntervalSecs           int              `json:"tickIntervalSecs"`
	CooldownMinutes            int              `json:"cooldownMinutes"`
	MaxProactivePerDay         int              `json:"maxProactivePerDay"`
	MaxProactivePerMonthPerUser int             `json:"maxProactivePerMonthPerUser"`
	QuietHours                 QuietHoursConfig `json:"quietHours"`
	Timezone                   string           `json:"timezone"`
}

// PreferencesConfig 定义用户对角色与互动的个性化偏好。
type PreferencesConfig struct {
	PetName       string   `json:"petName"`
	OwnerCall     string   `json:"ownerCall"`
	ExtraHobbies  []string `json:"extraHobbies"`
	ExtraDislikes []string `json:"extraDislikes"`
}

// RedactedQQConfig 为向前端暴露的脱敏版 QQ 配置，不泄露 AppSecret 原文。
type RedactedQQConfig struct {
	AppID               string   `json:"appId"`
	AppSecretConfigured bool     `json:"appSecretConfigured"`
	AppSecretMasked     string   `json:"appSecretMasked"`
	Sandbox             bool     `json:"sandbox"`
	OwnerOpenID         string   `json:"ownerOpenId"`
	AllowC2C            []string `json:"allowC2c"`
	AllowGroups         []string `json:"allowGroups"`
}

// RedactedAppConfig 为向前端暴露的脱敏版全局配置。
type RedactedAppConfig struct {
	Enabled        bool              `json:"enabled"`
	DryRun         bool              `json:"dryRun"`
	CloseToTaskbar bool              `json:"closeToTaskbar"`
	Persona        string            `json:"persona"`
	Theme          string            `json:"theme"`
	QQ             RedactedQQConfig       `json:"qq"`
	Agy            AgyConfig              `json:"agy"`
	ImageGen       RedactedImageGenConfig `json:"imageGen"`
	Chat           ChatConfig             `json:"chat"`
	Memory         MemoryConfig      `json:"memory"`
	Autonomy       AutonomyConfig    `json:"autonomy"`
	Preferences    PreferencesConfig `json:"preferences"`
}

// DefaultConfig 返回带完整默认值的应用配置。
func DefaultConfig() AppConfig {
	return AppConfig{
		Enabled:        true,
		DryRun:         false,
		CloseToTaskbar: true,
		Persona:        "xingxi",
		Theme:          "system",
		QQ: QQConfig{
			AppID:       "",
			AppSecret:   "",
			Sandbox:     false,
			OwnerOpenID: "",
			AllowC2C:    []string{},
			AllowGroups: []string{},
		},
		Agy: AgyConfig{
			BinaryPath:           "",
			Model:                "gemini-4-neon-xhigh",
			PersistentStream:     true,
			MaxTurnsBeforeRotate: 40,
			IdleRotateMinutes:    120,
			TurnTimeoutSecs:      90,
		},
		ImageGen: ImageGenConfig{
			Enabled:        false,
			BaseURL:        "",
			APIKey:         "",
			Model:          "gpt-image-2.6",
			Quality:        "",
			Style:          "",
			ResponseFormat: "",
			TimeoutSecs:    120,
		},
		Chat: ChatConfig{
			DebounceMs:         2200,
			MaxBubblesC2C:      4,
			MaxBubblesGroup:    5,
			MinTypingDelayMs:   350,
			MaxTypingDelayMs:   1800,
			RecentHistoryLimit: 20,
		},
		Memory: MemoryConfig{
			RecallLimit:            8,
			BaseHalfLifeDays:       14.0,
			ConsolidationThreshold: 12,
		},
		Autonomy: AutonomyConfig{
			ProactiveEnabled:            false,
			TickIntervalSecs:            300,
			CooldownMinutes:             90,
			MaxProactivePerDay:          4,
			MaxProactivePerMonthPerUser: 4,
			QuietHours: QuietHoursConfig{
				Enabled: true,
				Start:   "23:30",
				End:     "08:00",
			},
			Timezone: "Asia/Shanghai",
		},
		Preferences: PreferencesConfig{
			PetName:       "星汐",
			OwnerCall:     "",
			ExtraHobbies:  []string{},
			ExtraDislikes: []string{},
		},
	}
}

// DataDir 返回应用数据根目录，支持环境变量 GEMINI_PET_DATA_DIR 覆盖。
func DataDir() string {
	if override := strings.TrimSpace(os.Getenv(envDataDirName)); override != "" {
		return filepath.Clean(override)
	}
	if dir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(dir) != "" {
		return filepath.Join(dir, appDirName)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".config", appDirName)
	}
	return filepath.Join(os.TempDir(), appDirName)
}

func resolveDataDir(dataDir ...string) string {
	if len(dataDir) > 0 && strings.TrimSpace(dataDir[0]) != "" {
		return filepath.Clean(dataDir[0])
	}
	return DataDir()
}

// ConfigPath 返回配置文件路径（config.json）。
func ConfigPath(dataDir ...string) string {
	return filepath.Join(resolveDataDir(dataDir...), "config.json")
}

// PersonasDir 返回人格卡目录路径。
func PersonasDir(dataDir ...string) string {
	return filepath.Join(resolveDataDir(dataDir...), "personas")
}

// MemoriesDir 返回记忆与对话持久化目录路径。
func MemoriesDir(dataDir ...string) string {
	return filepath.Join(resolveDataDir(dataDir...), "memories")
}

// SandboxDir 返回 agy 独立沙箱目录路径。
func SandboxDir(dataDir ...string) string {
	return filepath.Join(resolveDataDir(dataDir...), "sandbox")
}

// MediaDir 返回图片、表情包与 AI 现画媒体持久化目录路径。
func MediaDir(dataDir ...string) string {
	return filepath.Join(resolveDataDir(dataDir...), "media")
}

// EnsurePersonasSeeded 将内嵌的默认人格卡 Markdown 复制到目标人格目录（已存在时跳过）。
func EnsurePersonasSeeded(dataDir ...string) error {
	targetDir := PersonasDir(dataDir...)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("创建人格目录失败: %w", err)
	}

	entries, err := personas.EmbeddedFS.ReadDir(".")
	if err != nil {
		return fmt.Errorf("读取内置人格资源失败: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		destPath := filepath.Join(targetDir, entry.Name())
		if _, statErr := os.Stat(destPath); statErr == nil {
			continue
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("检查人格文件状态失败 (%s): %w", destPath, statErr)
		}

		data, readErr := personas.EmbeddedFS.ReadFile(entry.Name())
		if readErr != nil {
			return fmt.Errorf("读取内置人格文件失败 (%s): %w", entry.Name(), readErr)
		}
		if writeErr := fsutil.AtomicWriteFile(destPath, data, 0o644); writeErr != nil {
			return fmt.Errorf("写入内置人格文件失败 (%s): %w", destPath, writeErr)
		}
	}
	return nil
}

// Load 从指定数据目录加载配置；若配置文件不存在则返回默认配置。
func Load(dataDir string) (AppConfig, error) {
	cfg := DefaultConfig()
	cfgPath := ConfigPath(dataDir)

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return normalizeConfig(cfg), nil
		}
		return cfg, fmt.Errorf("读取配置文件失败: %w", err)
	}

	if len(strings.TrimSpace(string(data))) == 0 {
		return normalizeConfig(cfg), nil
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("解析配置文件 JSON 失败: %w", err)
	}
	return normalizeConfig(cfg), nil
}

// Save 将配置原子写入指定数据目录下的 config.json（权限 0600）。
func Save(dataDir string, cfg AppConfig) error {
	dir := resolveDataDir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}

	normalized := normalizeConfig(cfg)
	payload, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}
	payload = append(payload, '\n')

	if err := fsutil.AtomicWriteFile(ConfigPath(dir), payload, 0o600); err != nil {
		return fmt.Errorf("保存配置文件失败: %w", err)
	}
	return nil
}

// ApplyPatch 将部分 JSON 补丁深度合并到现有配置中，并保留留空密码等安全语义。
func ApplyPatch(cfg AppConfig, patchJSON string) (AppConfig, error) {
	trimmed := strings.TrimSpace(patchJSON)
	if trimmed == "" {
		return cfg, errors.New("配置补丁不能为空")
	}

	var patchMap map[string]any
	if err := json.Unmarshal([]byte(trimmed), &patchMap); err != nil {
		return cfg, fmt.Errorf("配置补丁 JSON 格式无效: %w", err)
	}
	if patchMap == nil {
		return cfg, errors.New("配置补丁必须是 JSON 对象")
	}

	// 若前端提交 qq.appSecret 为空字符串，视为保持原有密钥不变。
	if qqRaw, ok := patchMap["qq"].(map[string]any); ok {
		if secretVal, hasSecret := qqRaw["appSecret"]; hasSecret {
			if secretStr, isStr := secretVal.(string); isStr && strings.TrimSpace(secretStr) == "" {
				delete(qqRaw, "appSecret")
			}
		}
	}

	// 处理外置生图配置：支持 clearApiKey 显式清空、留空保留原密钥，以及 URL/响应格式校验。
	if imgRaw, ok := patchMap["imageGen"].(map[string]any); ok {
		clearKey, _ := imgRaw["clearApiKey"].(bool)
		delete(imgRaw, "clearApiKey")
		if clearKey {
			imgRaw["apiKey"] = ""
		} else if keyVal, hasKey := imgRaw["apiKey"]; hasKey {
			if keyStr, isStr := keyVal.(string); isStr && strings.TrimSpace(keyStr) == "" {
				delete(imgRaw, "apiKey")
			}
		}
		if baseVal, hasBase := imgRaw["baseUrl"]; hasBase {
			baseStr, isStr := baseVal.(string)
			if !isStr {
				return cfg, errors.New("外置生图 Base URL 必须是字符串")
			}
			if trimmedBase := strings.TrimSpace(baseStr); trimmedBase != "" && !isValidHTTPURL(trimmedBase) {
				return cfg, fmt.Errorf("外置生图 Base URL 格式无效: %q（需以 http:// 或 https:// 开头）", trimmedBase)
			}
		}
		if fmtVal, hasFmt := imgRaw["responseFormat"]; hasFmt {
			fmtStr, isStr := fmtVal.(string)
			if !isStr {
				return cfg, errors.New("外置生图响应格式必须是字符串")
			}
			trimmedFmt := strings.ToLower(strings.TrimSpace(fmtStr))
			if trimmedFmt != "" && trimmedFmt != "b64_json" && trimmedFmt != "url" {
				return cfg, fmt.Errorf("不支持的外置生图响应格式: %q（仅支持留空自动、b64_json 或 url）", fmtVal)
			}
			imgRaw["responseFormat"] = trimmedFmt
		}
	}

	if themeRaw, hasTheme := patchMap["theme"]; hasTheme {
		themeStr, ok := themeRaw.(string)
		if !ok || !isValidTheme(themeStr) {
			return cfg, fmt.Errorf("不支持的主题模式: %v（仅支持 system/light/dark）", themeRaw)
		}
	}

	baseBytes, err := json.Marshal(normalizeConfig(cfg))
	if err != nil {
		return cfg, fmt.Errorf("序列化当前配置失败: %w", err)
	}
	var baseMap map[string]any
	if err := json.Unmarshal(baseBytes, &baseMap); err != nil {
		return cfg, fmt.Errorf("解析基础配置映射失败: %w", err)
	}

	mergeMaps(baseMap, patchMap)

	mergedBytes, err := json.Marshal(baseMap)
	if err != nil {
		return cfg, fmt.Errorf("序列化合并后配置失败: %w", err)
	}

	next := DefaultConfig()
	if err := json.Unmarshal(mergedBytes, &next); err != nil {
		return cfg, fmt.Errorf("转换合并后配置失败: %w", err)
	}

	return normalizeConfig(next), nil
}

// Redact 返回剥离敏感密钥原文后的脱敏配置视图。
func Redact(cfg AppConfig) RedactedAppConfig {
	n := normalizeConfig(cfg)
	configured, masked := maskSecret(n.QQ.AppSecret)
	imgKeyConfigured, imgKeyMasked := maskSecret(n.ImageGen.APIKey)
	return RedactedAppConfig{
		Enabled:        n.Enabled,
		DryRun:         n.DryRun,
		CloseToTaskbar: n.CloseToTaskbar,
		Persona:        n.Persona,
		Theme:          n.Theme,
		QQ: RedactedQQConfig{
			AppID:               n.QQ.AppID,
			AppSecretConfigured: configured,
			AppSecretMasked:     masked,
			Sandbox:             n.QQ.Sandbox,
			OwnerOpenID:         n.QQ.OwnerOpenID,
			AllowC2C:            append([]string{}, n.QQ.AllowC2C...),
			AllowGroups:         append([]string{}, n.QQ.AllowGroups...),
		},
		Agy: n.Agy,
		ImageGen: RedactedImageGenConfig{
			Enabled:          n.ImageGen.Enabled,
			BaseURL:          n.ImageGen.BaseURL,
			APIKeyConfigured: imgKeyConfigured,
			APIKeyMasked:     imgKeyMasked,
			Model:            n.ImageGen.Model,
			Quality:          n.ImageGen.Quality,
			Style:            n.ImageGen.Style,
			ResponseFormat:   n.ImageGen.ResponseFormat,
			TimeoutSecs:      n.ImageGen.TimeoutSecs,
		},
		Chat:        n.Chat,
		Memory:      n.Memory,
		Autonomy:    n.Autonomy,
		Preferences: clonePreferences(n.Preferences),
	}
}

func clonePreferences(p PreferencesConfig) PreferencesConfig {
	return PreferencesConfig{
		PetName:       p.PetName,
		OwnerCall:     p.OwnerCall,
		ExtraHobbies:  append([]string{}, p.ExtraHobbies...),
		ExtraDislikes: append([]string{}, p.ExtraDislikes...),
	}
}

func maskSecret(secret string) (bool, string) {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return false, ""
	}
	runes := []rune(trimmed)
	if len(runes) <= 4 {
		return true, "****"
	}
	return true, string(runes[:2]) + "****" + string(runes[len(runes)-2:])
}

func mergeMaps(dst, src map[string]any) {
	for k, v := range src {
		if srcChild, ok := v.(map[string]any); ok {
			if dstChild, exists := dst[k].(map[string]any); exists {
				mergeMaps(dstChild, srcChild)
				continue
			}
		}
		dst[k] = v
	}
}

func isValidTheme(theme string) bool {
	switch strings.TrimSpace(theme) {
	case "system", "light", "dark":
		return true
	default:
		return false
	}
}

func isValidHTTPURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	return (scheme == "http" || scheme == "https") && strings.TrimSpace(u.Host) != ""
}

func normalizeResponseFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "b64_json":
		return "b64_json"
	case "url":
		return "url"
	default:
		return ""
	}
}

func normalizeConfig(cfg AppConfig) AppConfig {
	def := DefaultConfig()

	if strings.TrimSpace(cfg.Persona) == "" {
		cfg.Persona = def.Persona
	}
	if !isValidTheme(cfg.Theme) {
		cfg.Theme = def.Theme
	}

	cfg.QQ.OwnerOpenID = normalizeOwnerOpenID(cfg.QQ.OwnerOpenID)
	cfg.QQ.AllowC2C = nonNilSlice(cfg.QQ.AllowC2C)
	cfg.QQ.AllowGroups = nonNilSlice(cfg.QQ.AllowGroups)

	if strings.TrimSpace(cfg.Agy.Model) == "" {
		cfg.Agy.Model = def.Agy.Model
	}
	if cfg.Agy.MaxTurnsBeforeRotate <= 0 {
		cfg.Agy.MaxTurnsBeforeRotate = def.Agy.MaxTurnsBeforeRotate
	}
	if cfg.Agy.IdleRotateMinutes <= 0 {
		cfg.Agy.IdleRotateMinutes = def.Agy.IdleRotateMinutes
	}
	if cfg.Agy.TurnTimeoutSecs <= 0 {
		cfg.Agy.TurnTimeoutSecs = def.Agy.TurnTimeoutSecs
	}

	cfg.ImageGen.BaseURL = strings.TrimSpace(cfg.ImageGen.BaseURL)
	cfg.ImageGen.APIKey = strings.TrimSpace(cfg.ImageGen.APIKey)
	cfg.ImageGen.Model = strings.TrimSpace(cfg.ImageGen.Model)
	cfg.ImageGen.Quality = strings.TrimSpace(cfg.ImageGen.Quality)
	cfg.ImageGen.Style = strings.TrimSpace(cfg.ImageGen.Style)
	cfg.ImageGen.ResponseFormat = normalizeResponseFormat(cfg.ImageGen.ResponseFormat)
	if cfg.ImageGen.TimeoutSecs <= 0 {
		cfg.ImageGen.TimeoutSecs = def.ImageGen.TimeoutSecs
	} else if cfg.ImageGen.TimeoutSecs < 15 {
		cfg.ImageGen.TimeoutSecs = 15
	} else if cfg.ImageGen.TimeoutSecs > 600 {
		cfg.ImageGen.TimeoutSecs = 600
	}

	if cfg.Chat.DebounceMs < 0 {
		cfg.Chat.DebounceMs = def.Chat.DebounceMs
	}
	if cfg.Chat.MaxBubblesC2C <= 0 {
		cfg.Chat.MaxBubblesC2C = def.Chat.MaxBubblesC2C
	}
	if cfg.Chat.MaxBubblesGroup <= 0 {
		cfg.Chat.MaxBubblesGroup = def.Chat.MaxBubblesGroup
	}
	if cfg.Chat.MinTypingDelayMs < 0 {
		cfg.Chat.MinTypingDelayMs = def.Chat.MinTypingDelayMs
	}
	if cfg.Chat.MaxTypingDelayMs < cfg.Chat.MinTypingDelayMs {
		cfg.Chat.MaxTypingDelayMs = max(cfg.Chat.MinTypingDelayMs, def.Chat.MaxTypingDelayMs)
	}
	if cfg.Chat.RecentHistoryLimit <= 0 {
		cfg.Chat.RecentHistoryLimit = def.Chat.RecentHistoryLimit
	}

	if cfg.Memory.RecallLimit <= 0 {
		cfg.Memory.RecallLimit = def.Memory.RecallLimit
	}
	if cfg.Memory.BaseHalfLifeDays <= 0 {
		cfg.Memory.BaseHalfLifeDays = def.Memory.BaseHalfLifeDays
	}
	if cfg.Memory.ConsolidationThreshold <= 0 {
		cfg.Memory.ConsolidationThreshold = def.Memory.ConsolidationThreshold
	}

	if cfg.Autonomy.TickIntervalSecs <= 0 {
		cfg.Autonomy.TickIntervalSecs = def.Autonomy.TickIntervalSecs
	}
	if cfg.Autonomy.CooldownMinutes < 0 {
		cfg.Autonomy.CooldownMinutes = def.Autonomy.CooldownMinutes
	}
	if cfg.Autonomy.MaxProactivePerDay <= 0 {
		cfg.Autonomy.MaxProactivePerDay = def.Autonomy.MaxProactivePerDay
	}
	if cfg.Autonomy.MaxProactivePerMonthPerUser <= 0 {
		cfg.Autonomy.MaxProactivePerMonthPerUser = def.Autonomy.MaxProactivePerMonthPerUser
	}
	if strings.TrimSpace(cfg.Autonomy.QuietHours.Start) == "" {
		cfg.Autonomy.QuietHours.Start = def.Autonomy.QuietHours.Start
	}
	if strings.TrimSpace(cfg.Autonomy.QuietHours.End) == "" {
		cfg.Autonomy.QuietHours.End = def.Autonomy.QuietHours.End
	}
	if strings.TrimSpace(cfg.Autonomy.Timezone) == "" {
		cfg.Autonomy.Timezone = def.Autonomy.Timezone
	}

	if strings.TrimSpace(cfg.Preferences.PetName) == "" {
		cfg.Preferences.PetName = def.Preferences.PetName
	}
	cfg.Preferences.ExtraHobbies = nonNilSlice(cfg.Preferences.ExtraHobbies)
	cfg.Preferences.ExtraDislikes = nonNilSlice(cfg.Preferences.ExtraDislikes)

	return cfg
}

func normalizeOwnerOpenID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 3 && strings.EqualFold(trimmed[:3], "qq:") {
		trimmed = strings.TrimSpace(trimmed[3:])
	}
	return trimmed
}

func nonNilSlice(items []string) []string {
	if items == nil {
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
