//go:build windows

package proc

import (
	"context"
	"os/exec"
	"strings"
)

// WindowsProcs enumerates processes via `tasklist`. Parsed as CSV with
// CREATE_NO_WINDOW so no console flashes (390's approach). Command lines are
// lowercased; matching is substring on image name.
type WindowsProcs struct{}

func New() Procs { return WindowsProcs{} }

func (WindowsProcs) Running(ctx context.Context, prefixes []string) (map[string]bool, error) {
	cmd := exec.CommandContext(ctx, "tasklist", "/fo", "csv", "/nh")
	// Hide the console window on Windows GUI launches (best-effort).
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
		// CSV: "name","pid",...  take the first field.
		if i := strings.Index(line, `","`); i > 0 {
			name := strings.Trim(line[1:i], `"`)
			live = append(live, strings.ToLower(name))
		}
	}
	return Matcher(live, prefixes), nil
}
