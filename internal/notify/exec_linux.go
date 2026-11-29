//go:build linux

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
	title := strings.TrimSpace(in.Title)
	body := strings.TrimSpace(in.Body)
	if title == "" {
		title = "SenseScrub"
	}
	// notify-send is the common freedesktop notifier; degrade gracefully if missing.
	if _, err := exec.LookPath("notify-send"); err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "notify-send", "--app-name=SenseScrub", title, body)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("notify-send: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
