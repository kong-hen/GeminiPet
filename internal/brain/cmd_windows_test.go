//go:build windows

package brain

import (
	"context"
	"os/exec"
	"syscall"
	"testing"
)

func TestDefaultCommandBuilderWindowsNoWindow(t *testing.T) {
	cmd := defaultCommandBuilder(context.Background(), "agy.exe", []string{"--version"}, `C:\temp\sandbox`)
	if cmd.Dir != `C:\temp\sandbox` {
		t.Fatalf("期望工作目录为 C:\\temp\\sandbox，实际为 %q", cmd.Dir)
	}
	if cmd.SysProcAttr == nil {
		t.Fatal("Windows 下 defaultCommandBuilder 必须初始化 SysProcAttr")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("期望 HideWindow=true")
	}
	if cmd.SysProcAttr.CreationFlags&windowsCreateNoWindow == 0 {
		t.Fatalf("期望 CreationFlags 包含 CREATE_NO_WINDOW (0x%x)，实际为 0x%x", windowsCreateNoWindow, cmd.SysProcAttr.CreationFlags)
	}
}

func TestApplyPlatformCmdAttrsPreservesExistingFlags(t *testing.T) {
	applyPlatformCmdAttrs(nil)

	const existingFlag uint32 = 0x00000200 // CREATE_NEW_PROCESS_GROUP
	cmd := exec.Command("agy.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags:    existingFlag,
		NoInheritHandles: true,
	}

	applyPlatformCmdAttrs(cmd)

	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("期望 HideWindow=true")
	}
	if !cmd.SysProcAttr.NoInheritHandles {
		t.Fatal("不应覆盖原有的 NoInheritHandles 设置")
	}
	if cmd.SysProcAttr.CreationFlags&existingFlag == 0 {
		t.Fatalf("不应丢失原有 CreationFlags 0x%x，当前为 0x%x", existingFlag, cmd.SysProcAttr.CreationFlags)
	}
	if cmd.SysProcAttr.CreationFlags&windowsCreateNoWindow == 0 {
		t.Fatalf("期望追加 CREATE_NO_WINDOW (0x%x)，当前为 0x%x", windowsCreateNoWindow, cmd.SysProcAttr.CreationFlags)
	}
}
