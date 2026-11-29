//go:build windows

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
	title := psQuote(strings.TrimSpace(in.Title))
	body := psQuote(strings.TrimSpace(in.Body))
	if title == "''" {
		title = "'SenseScrub'"
	}
	// BurntToast is not guaranteed; use the built-in .NET toast API via PowerShell.
	// This is best-effort: failure is returned but callers should not treat it as fatal.
	script := fmt.Sprintf(`
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
$template = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$text = $template.GetElementsByTagName('text')
$text.Item(0).AppendChild($template.CreateTextNode(%s)) | Out-Null
$text.Item(1).AppendChild($template.CreateTextNode(%s)) | Out-Null
$toast = [Windows.UI.Notifications.ToastNotification]::new($template)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('SenseScrub').Show($toast)
`, title, body)
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("powershell toast: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func psQuote(s string) string {
	// PowerShell single-quoted string: escape ' as ''.
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
