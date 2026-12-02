//go:build windows

package brain

import (
	"os/exec"
	"syscall"
)

// windowsCreateNoWindow 对应 Win32 CREATE_NO_WINDOW (0x08000000)，
// 阻止 GUI 父进程在 Windows 下启动 agy.exe / agy.cmd 等控制台子进程时弹出空白命令行窗口。
const windowsCreateNoWindow uint32 = 0x08000000

// applyPlatformCmdAttrs 为 Windows 子进程配置隐藏窗口与无控制台标志，并保留既有 SysProcAttr 字段。
func applyPlatformCmdAttrs(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windowsCreateNoWindow
}
