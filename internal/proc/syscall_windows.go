//go:build windows

package proc

import (
	"os/exec"
	"syscall"
)

// sysProcAttrNoWindow 返回用于抑制控制台窗口的属性。
func sysProcAttrNoWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

var _ = exec.Command
