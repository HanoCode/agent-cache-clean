//go:build windows

package proc

import (
	"context"
	"os/exec"
	"strings"
)

// WindowsProcs 通过 `tasklist` 枚举进程。以 CSV 解析并设 CREATE_NO_WINDOW，
// 使没有控制台闪出（390 的做法）。命令行转为小写；匹配是对映像名做子串匹配。
type WindowsProcs struct{}

func New() Procs { return WindowsProcs{} }

func (WindowsProcs) Running(ctx context.Context, prefixes []string) (map[string]bool, error) {
	cmd := exec.CommandContext(ctx, "tasklist", "/fo", "csv", "/nh")
	// 在 Windows GUI 启动时隐藏控制台窗口（尽力而为）。
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var live []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// CSV: "name","pid",...  取第一个字段。
		if i := strings.Index(line, `","`); i > 0 {
			name := strings.Trim(line[1:i], `"`)
			live = append(live, strings.ToLower(name))
		}
	}
	return Matcher(live, prefixes), nil
}
