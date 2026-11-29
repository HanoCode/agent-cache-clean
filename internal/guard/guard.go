// Package guard implements the low-disk background guard (M4, CapAutostart).
//
// The guard periodically checks free disk space and posts an OS notification
// when available space drops below a configured threshold. It never deletes
// anything — it only observes and notifies. Deletion remains exclusively in
// internal/clean, gated by internal/policy.
package guard

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/disk"
	"github.com/HanoCode/agent-cache-clean/internal/notify"
)

// Threshold defines when the guard considers disk space "low".
type Threshold struct {
	// FreeRatio is the minimum acceptable free/total ratio (0-1).
	// 0 disables the ratio check.
	FreeRatio float64
	// FreeBytes is the minimum acceptable absolute free space in bytes.
	// 0 disables the absolute check.
	FreeBytes uint64
}

// DefaultThreshold is a conservative default: warn below 10% free or below 10 GiB.
var DefaultThreshold = Threshold{
	FreeRatio: 0.10,
	FreeBytes: 10 << 30, // 10 GiB
}

// Config configures a Guard.
type Config struct {
	// Path is the filesystem path to check (typically the user's home dir).
	Path string
	// Interval is how often to check. Zero uses a sensible default.
	Interval time.Duration
	// Threshold is the low-disk threshold. Zero value uses DefaultThreshold.
	Threshold Threshold
	// Stat reads disk usage. Nil uses disk.Default().
	Stat disk.Stat
	// Notify sends OS notifications. Nil uses notify.DefaultSender.
	Notify notify.Sender
	// Now returns current time. Nil uses time.Now. For tests.
	Now func() time.Time
	// Cooldown suppresses duplicate notifications within this window.
	// Zero uses a sensible default.
	Cooldown time.Duration
}

func (c Config) withDefaults() Config {
	if c.Interval <= 0 {
		c.Interval = 5 * time.Minute
	}
	if c.Threshold.FreeRatio == 0 && c.Threshold.FreeBytes == 0 {
		c.Threshold = DefaultThreshold
	}
	if c.Stat == nil {
		c.Stat = disk.Default()
	}
	if c.Notify == nil {
		c.Notify = notify.DefaultSender
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Cooldown <= 0 {
		c.Cooldown = 30 * time.Minute
	}
	return c
}

// Status is the outcome of a single guard check.
type Status struct {
	At        time.Time   `json:"at"`
	Report    disk.Report `json:"report"`
	Low       bool        `json:"low"`
	Notified  bool        `json:"notified"`
	Threshold Threshold   `json:"threshold"`
	Message   string      `json:"message,omitempty"`
}

// Guard periodically checks disk space and notifies when low.
type Guard struct {
	cfg Config

	mu         sync.Mutex
	lastNotify time.Time
	lastStatus Status
	running    bool
	cancel     context.CancelFunc
}

// New creates a Guard. It does not start monitoring until Start is called.
func New(cfg Config) *Guard {
	return &Guard{cfg: cfg.withDefaults()}
}

// Check performs a single disk check and notifies if low (respecting cooldown).
// It returns the Status regardless of whether a notification was sent.
func (g *Guard) Check(ctx context.Context) (Status, error) {
	r, err := g.cfg.Stat(ctx, g.cfg.Path)
	if err != nil {
		return Status{}, fmt.Errorf("guard stat %s: %w", g.cfg.Path, err)
	}
	low := r.Low(g.cfg.Threshold.FreeRatio, g.cfg.Threshold.FreeBytes)
	st := Status{
		At:        g.cfg.Now(),
		Report:    r,
		Low:       low,
		Threshold: g.cfg.Threshold,
	}
	if low {
		st.Message = fmt.Sprintf("磁盘剩余空间偏低：可用 %s / 共 %s（%.1f%%）",
			humanBytes(r.Free), humanBytes(r.Total), r.FreeRatio()*100)
	}

	shouldNotify := false
	g.mu.Lock()
	g.lastStatus = st
	if low {
		if g.lastNotify.IsZero() || st.At.Sub(g.lastNotify) >= g.cfg.Cooldown {
			shouldNotify = true
			g.lastNotify = st.At
		}
	}
	g.mu.Unlock()

	if shouldNotify && g.cfg.Notify != nil {
		if err := g.cfg.Notify.Notify(ctx, notify.Input{
			Title: "磁盘空间偏低",
			Body:  st.Message,
			ID:    "agent-cache-clean.low-disk",
		}); err == nil {
			st.Notified = true
			g.mu.Lock()
			g.lastStatus = st
			g.mu.Unlock()
		}
		// Notification failure is non-fatal: the status still reflects Low.
	}
	return st, nil
}

// LastStatus returns the most recent check status.
func (g *Guard) LastStatus() Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lastStatus
}

// Start begins periodic monitoring in a background goroutine.
// It is idempotent: calling Start on a running guard is a no-op.
func (g *Guard) Start(ctx context.Context) {
	g.mu.Lock()
	if g.running {
		g.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	g.cancel = cancel
	g.running = true
	g.mu.Unlock()

	go g.loop(ctx)
}

// Stop stops the background monitoring loop. It is idempotent.
func (g *Guard) Stop() {
	g.mu.Lock()
	cancel := g.cancel
	g.cancel = nil
	g.running = false
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (g *Guard) loop(ctx context.Context) {
	// Check immediately on start so users get prompt feedback.
	_, _ = g.Check(ctx)

	t := time.NewTicker(g.cfg.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = g.Check(ctx)
		}
	}
}

func humanBytes(b uint64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case b >= gib:
		return fmt.Sprintf("%.1f GiB", float64(b)/float64(gib))
	case b >= mib:
		return fmt.Sprintf("%.1f MiB", float64(b)/float64(mib))
	case b >= kib:
		return fmt.Sprintf("%.1f KiB", float64(b)/float64(kib))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
