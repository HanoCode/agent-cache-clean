//go:build windows

package proc

import "os/exec"

// hideWindow sets CREATE_NO_WINDOW on the command so tasklist does not flash
// a console. Defined here so the non-Windows build has no syscall import.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = sysProcAttrNoWindow()
}
