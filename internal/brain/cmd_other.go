//go:build !windows

package brain

import "os/exec"

// applyPlatformCmdAttrs 在非 Windows 平台上无需配置隐藏控制台窗口属性。
func applyPlatformCmdAttrs(_ *exec.Cmd) {}
