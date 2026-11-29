//go:build windows

package proc

import "os/exec"

// hideWindow 在 command 上设置 CREATE_NO_WINDOW，使 tasklist 不会闪出控制台。
// 定义在这里是为了让非 Windows 构建无需导入 syscall。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = sysProcAttrNoWindow()
}
