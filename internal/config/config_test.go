package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataDirAndHelpers(t *testing.T) {
	customDir := filepath.Join(t.TempDir(), "custom-geminipet")
	t.Setenv(envDataDirName, customDir)

	if got := DataDir(); got != customDir {
		t.Fatalf("期望 DataDir 返回 %q，实际得到 %q", customDir, got)
	}
	if got := ConfigPath(); got != filepath.Join(customDir, "config.json") {
		t.Fatalf("ConfigPath 异常: %q", got)
	}
	if got := PersonasDir(); got != filepath.Join(customDir, "personas") {
		t.Fatalf("PersonasDir 异常: %q", got)
	}
	if got := MemoriesDir(); got != filepath.Join(customDir, "memories") {
		t.Fatalf("MemoriesDir 异常: %q", got)
	}
	if got := SandboxDir(); got != filepath.Join(customDir, "sandbox") {
		t.Fatalf("SandboxDir 异常: %q", got)
	}
}

func TestEnsurePersonasSeeded(t *testing.T) {
	dataDir := t.TempDir()
	if err := EnsurePersonasSeeded(dataDir); err != nil {
		t.Fatalf("初始化默认人格卡失败: %v", err)
	}

	xingxiPath := filepath.Join(PersonasDir(dataDir), "xingxi.md")
	raw, err := os.ReadFile(xingxiPath)
	if err != nil {
		t.Fatalf("读取写入后的 xingxi.md 失败: %v", err)
	}
	if !strings.Contains(string(raw), "星汐") {
		t.Fatalf("xingxi.md 内容异常: %s", string(raw))
	}

	// 验证已存在时不覆盖用户的自定义修改。
	customContent := "---\nid: xingxi\nname: 自定义星汐\n---\n自定义正文"
	if err := os.WriteFile(xingxiPath, []byte(customContent), 0o644); err != nil {
		t.Fatalf("覆写测试文件失败: %v", err)
	}
	if err := EnsurePersonasSeeded(dataDir); err != nil {
		t.Fatalf("再次执行 EnsurePersonasSeeded 失败: %v", err)
	}
	after, err := os.ReadFile(xingxiPath)
	if err != nil {
		t.Fatalf("再次读取失败: %v", err)
	}
	if string(after) != customContent {
		t.Fatalf("已存在的人格文件被意外覆盖")
	}
}

func TestLoadSaveApplyPatchAndRedact(t *testing.T) {
	dataDir := t.TempDir()

	// 文件不存在时返回默认配置。
	cfg, err := Load(dataDir)
	if err != nil {
		t.Fatalf("Load 默认配置失败: %v", err)
	}
	if !cfg.Enabled || !cfg.CloseToTaskbar || cfg.Persona != "xingxi" || cfg.Theme != "system" {
		t.Fatalf("默认顶层字段不符合预期: %+v", cfg)
	}
	if cfg.Agy.Model != "gemini-4-neon-xhigh" || !cfg.Agy.PersistentStream || cfg.Agy.TurnTimeoutSecs != 90 {
		t.Fatalf("默认 Agy 配置不符合预期: %+v", cfg.Agy)
	}
	if cfg.Autonomy.QuietHours.Start != "23:30" || cfg.Autonomy.Timezone != "Asia/Shanghai" {
		t.Fatalf("默认 Autonomy 配置不符合预期: %+v", cfg.Autonomy)
	}

	// 应用部分补丁，修改密钥与主题。
	patched, err := ApplyPatch(cfg, `{
		"enabled": false,
		"theme": "dark",
		"qq": {
			"appId": "102030",
			"appSecret": "secret-abcd-9999",
			"sandbox": true,
			"allowC2c": ["user_1"]
		},
		"preferences": {
			"ownerCall": "阿辰",
			"extraHobbies": ["喝冰美式"]
		}
	}`)
	if err != nil {
		t.Fatalf("ApplyPatch 失败: %v", err)
	}
	if patched.Enabled {
		t.Fatalf("期望 enabled 被修改为 false")
	}
	if patched.Theme != "dark" || patched.QQ.AppID != "102030" || patched.QQ.AppSecret != "secret-abcd-9999" {
		t.Fatalf("补丁合并结果异常: %+v", patched)
	}
	if patched.Agy.Model != "gemini-4-neon-xhigh" || patched.Chat.DebounceMs != 2200 {
		t.Fatalf("未修改字段不应丢失默认值: %+v", patched)
	}

	// 留空 appSecret 修改其他字段，应保留原密钥。
	patched2, err := ApplyPatch(patched, `{
		"qq": {
			"appId": "102031",
			"appSecret": "",
			"ownerOpenId": "  QQ:5E70AE94095C64C1054742E3DB260906  "
		}
	}`)
	if err != nil {
		t.Fatalf("二次 ApplyPatch 失败: %v", err)
	}
	if patched2.QQ.OwnerOpenID != "5E70AE94095C64C1054742E3DB260906" {
		t.Fatalf("ownerOpenId 规范化失败，实际得到 %q", patched2.QQ.OwnerOpenID)
	}
	if !patched2.CloseToTaskbar {
		t.Fatalf("未修改 closeToTaskbar 时应保留默认值 true")
	}
	patched3, err := ApplyPatch(patched2, `{"closeToTaskbar": false}`)
	if err != nil || patched3.CloseToTaskbar {
		t.Fatalf("修改 closeToTaskbar 为 false 失败: patched3=%+v err=%v", patched3, err)
	}
	if patched2.QQ.AppID != "102031" || patched2.QQ.AppSecret != "secret-abcd-9999" {
		t.Fatalf("留空 appSecret 应保留原密钥，实际得到 %q", patched2.QQ.AppSecret)
	}

	// 非法主题应报错。
	if _, err := ApplyPatch(patched2, `{"theme":"neon"}`); err == nil {
		t.Fatalf("期望非法主题返回错误")
	}

	// 保存并重新加载验证 JSON 字段名与持久化。
	if err := Save(dataDir, patched2); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	reloaded, err := Load(dataDir)
	if err != nil {
		t.Fatalf("重新 Load 失败: %v", err)
	}
	if reloaded.QQ.AppSecret != "secret-abcd-9999" || reloaded.Preferences.OwnerCall != "阿辰" {
		t.Fatalf("重载配置不匹配: %+v", reloaded)
	}

	// 验证脱敏输出不泄露原始密钥。
	redacted := Redact(reloaded)
	if !redacted.QQ.AppSecretConfigured {
		t.Fatalf("期望 appSecretConfigured 为 true")
	}
	if redacted.QQ.AppSecretMasked == "" || strings.Contains(redacted.QQ.AppSecretMasked, "abcd") {
		t.Fatalf("脱敏掩码异常: %q", redacted.QQ.AppSecretMasked)
	}
	rawJSON, err := json.Marshal(redacted)
	if err != nil {
		t.Fatalf("序列化脱敏配置失败: %v", err)
	}
	if strings.Contains(string(rawJSON), "secret-abcd-9999") {
		t.Fatalf("脱敏配置 JSON 泄露了密钥原文: %s", string(rawJSON))
	}
}

func TestImageGenConfigPatchRedactAndActivation(t *testing.T) {
	dataDir := t.TempDir()
	cfg, err := Load(dataDir)
	if err != nil {
		t.Fatalf("Load 默认配置失败: %v", err)
	}
	if cfg.ImageGen.Enabled || cfg.ImageGen.Model != "gpt-image-2.6" || cfg.ImageGen.ResponseFormat != "" || cfg.ImageGen.TimeoutSecs != 120 {
		t.Fatalf("默认 ImageGen 配置不符合预期: %+v", cfg.ImageGen)
	}
	if cfg.ImageGen.IsExternalActive() {
		t.Fatalf("默认状态不应激活外置生图")
	}

	// 仅启用开关但未配置 BaseURL 时，IsExternalActive 应为 false
	enabledOnly, err := ApplyPatch(cfg, `{"imageGen":{"enabled":true}}`)
	if err != nil {
		t.Fatalf("仅开启 imageGen 补丁失败: %v", err)
	}
	if enabledOnly.ImageGen.IsExternalActive() {
		t.Fatalf("缺少 baseUrl 时不应激活外置生图")
	}

	// 非法 URL 或非法 responseFormat 应返回错误
	if _, err := ApplyPatch(cfg, `{"imageGen":{"baseUrl":"ftp://example.com/v1"}}`); err == nil {
		t.Fatalf("期望非法协议 baseUrl 返回错误")
	}
	if _, err := ApplyPatch(cfg, `{"imageGen":{"responseFormat":"webp"}}`); err == nil {
		t.Fatalf("期望非法 responseFormat 返回错误")
	}

	// 完整配置并持久化往返（同时验证旧配置文件遗留 size 字段可平滑兼容忽略）
	fullCfg, err := ApplyPatch(cfg, `{
		"imageGen": {
			"enabled": true,
			"baseUrl": "https://api.example.com/v1",
			"apiKey": "sk-test-secret-8899",
			"model": "dall-e-3",
			"size": "1792x1024",
			"quality": "hd",
			"style": "vivid",
			"responseFormat": "B64_JSON",
			"timeoutSecs": 900
		}
	}`)
	if err != nil {
		t.Fatalf("配置完整 imageGen 失败: %v", err)
	}
	if !fullCfg.ImageGen.IsExternalActive() {
		t.Fatalf("配置完整且启用后应激活外置生图: %+v", fullCfg.ImageGen)
	}
	if fullCfg.ImageGen.ResponseFormat != "b64_json" || fullCfg.ImageGen.TimeoutSecs != 600 {
		t.Fatalf("规范化字段结果异常: %+v", fullCfg.ImageGen)
	}

	if err := Save(dataDir, fullCfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}
	reloaded, err := Load(dataDir)
	if err != nil {
		t.Fatalf("重载配置失败: %v", err)
	}
	if reloaded.ImageGen.APIKey != "sk-test-secret-8899" || !reloaded.ImageGen.IsExternalActive() {
		t.Fatalf("重载后 ImageGen 状态异常: %+v", reloaded.ImageGen)
	}

	// 留空 apiKey 更新其他字段时应保留原密钥
	kept, err := ApplyPatch(reloaded, `{"imageGen":{"apiKey":"","model":"gpt-image-2.6"}}`)
	if err != nil {
		t.Fatalf("留空 apiKey 更新失败: %v", err)
	}
	if kept.ImageGen.APIKey != "sk-test-secret-8899" || kept.ImageGen.Model != "gpt-image-2.6" {
		t.Fatalf("留空 apiKey 应保留原密钥并更新模型: %+v", kept.ImageGen)
	}

	// 脱敏输出不得包含 APIKey 原文
	redacted := Redact(kept)
	if !redacted.ImageGen.APIKeyConfigured || redacted.ImageGen.APIKeyMasked == "" {
		t.Fatalf("期望 RedactedImageGenConfig 标明已配置并脱敏: %+v", redacted.ImageGen)
	}
	redactedJSON, _ := json.Marshal(redacted)
	if strings.Contains(string(redactedJSON), "sk-test-secret-8899") {
		t.Fatalf("脱敏配置泄露了外置生图 APIKey 原文: %s", string(redactedJSON))
	}

	// clearApiKey: true 应清空密钥
	cleared, err := ApplyPatch(kept, `{"imageGen":{"clearApiKey":true}}`)
	if err != nil {
		t.Fatalf("clearApiKey 补丁失败: %v", err)
	}
	if cleared.ImageGen.APIKey != "" || Redact(cleared).ImageGen.APIKeyConfigured {
		t.Fatalf("期望 APIKey 被清空: %+v", cleared.ImageGen)
	}

	// 即使保留了 baseUrl 和 model，只要 enabled 为 false 就不算激活
	disabled, err := ApplyPatch(fullCfg, `{"imageGen":{"enabled":false}}`)
	if err != nil || disabled.ImageGen.IsExternalActive() {
		t.Fatalf("关闭开关后不应激活外置生图: err=%v cfg=%+v", err, disabled.ImageGen)
	}
}
