//go:build darwin

package notify

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func init() {
	DefaultSender = execSender{}
}

type execSender struct{}

func (execSender) Notify(ctx context.Context, in Input) error {
	title := sanitize(in.Title)
	body := sanitize(in.Body)
	if title == "" {
		title = "SenseScrub"
	}
	// osascript is present on every macOS; no extra deps.
	script := fmt.Sprintf(`display notification %q with title %q`, body, title)
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("osascript notify: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func sanitize(s string) string {
	// Strip control chars that could break AppleScript quoting.
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(s)
}
