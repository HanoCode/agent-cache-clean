//go:build windows

package proc

import (
	"os/exec"
	"syscall"
)

// sysProcAttrNoWindow returns attributes that suppress the console window.
func sysProcAttrNoWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

var _ = exec.Command
