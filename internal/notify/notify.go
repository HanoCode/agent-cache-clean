// Package notify sends OS notifications (toast / alert) to the user.
//
// The host grants CapNotify at startup; the policy layer may request a
// notification be sent.  This package is deliberately I/O-seamless: the
// concrete sender is injected via New(), so tests can replace it with a no-op.
package notify

import "context"

// Sender is the interface that sends a notification to the user.
//
// The host decides which OS implementations are available at startup; see
// the platform-specific helpers below.
type Sender interface {
	// Notify posts a notification for the current run.
	Notify(ctx context.Context, input Input) error
}

// Input bundles the information displayed in a notification.
type Input struct {
	// Title is the notification headline (short, 1-3 words).
	Title string
	// Body is the notification detail (may span several sentences).
	Body string
	// ID is a stable identifier for the current run. The caller can use it
	// to group related notifications; the platform may deduplicate or
	// expire them.
	ID string
}

// DefaultSender is a platform-specific implementation. When the build tag is
// missing, it returns a no-op that never fails (useful for headless CI).
// Implementations register themselves via init() under their build tag.
var DefaultSender Sender = noopSender{}

// noopSender never fails; it is the default when no platform implementation
// is linked in (e.g. headless CI, vet/race check without a GUI).
type noopSender struct{}

func (noopSender) Notify(context.Context, Input) error { return nil }

// Ensure compile-time satisfaction.
var _ Sender = noopSender{}

// Platform-specific senders register themselves with their build tag.
// Currently supported: darwin (macOS), windows, linux.
// The runtime picks the right one based on the OS; if none match, it
// falls back to noopSender.
