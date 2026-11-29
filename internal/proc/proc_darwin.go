//go:build darwin

package proc

import (
	"context"
	"os/exec"
	"strings"
)

// DarwinProcs 通过 `ps` 枚举进程。它不需要提权，也不需要 cgo。命令行会被转为
// 小写并做斜杠规范化，使匹配对应 cleanzo 的规范化
// （/tool 、Tool.app/、tool.exe）。
type DarwinProcs struct{}

func New() Procs { return DarwinProcs{} }

func (DarwinProcs) Running(ctx context.Context, prefixes []string) (map[string]bool, error) {
	out, err := exec.CommandContext(ctx, "ps", "-axo", "command=").Output()
	if err != nil {
		return nil, err
	}
	var live []string
	for _, line := range strings.Split(string(out), "\n") {
		l := strings.ToLower(strings.TrimSpace(line))
		if l != "" {
			live = append(live, l)
		}
	}
	return Matcher(live, prefixes), nil
}
