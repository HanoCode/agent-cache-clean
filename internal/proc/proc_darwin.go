//go:build darwin

package proc

import (
	"context"
	"os/exec"
	"strings"
)

// DarwinProcs enumerates processes via `ps`. It needs no elevation and no
// cgo. Command lines are lowercased and slash-normalized so matching mirrors
// cleanzo's normalization (/tool , Tool.app/, tool.exe).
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
