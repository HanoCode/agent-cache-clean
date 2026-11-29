package guard

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/disk"
	"github.com/HanoCode/agent-cache-clean/internal/notify"
)

type fakeNotifier struct {
	calls atomic.Int32
	last  atomic.Value // notify.Input
}

func (f *fakeNotifier) Notify(_ context.Context, in notify.Input) error {
	f.calls.Add(1)
	f.last.Store(in)
	return nil
}

func TestCheckLowTriggersNotify(t *testing.T) {
	fn := &fakeNotifier{}
	g := New(Config{
		Path:      "/",
		Threshold: Threshold{FreeRatio: 0.10},
		Stat: func(context.Context, string) (disk.Report, error) {
			return disk.Report{Total: 100, Free: 5, Path: "/"}, nil
		},
		Notify:   fn,
		Now:      time.Now,
		Cooldown: time.Hour,
	})

	st, err := g.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !st.Low {
		t.Fatal("expected Low=true")
	}
	if !st.Notified {
		t.Fatal("expected Notified=true")
	}
	if fn.calls.Load() != 1 {
		t.Fatalf("notify calls = %d, want 1", fn.calls.Load())
	}
}

func TestCheckCooldownSuppressesDuplicate(t *testing.T) {
	fn := &fakeNotifier{}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	g := New(Config{
		Path:      "/",
		Threshold: Threshold{FreeRatio: 0.10},
		Stat: func(context.Context, string) (disk.Report, error) {
			return disk.Report{Total: 100, Free: 5, Path: "/"}, nil
		},
		Notify:   fn,
		Now:      func() time.Time { return now },
		Cooldown: 30 * time.Minute,
	})

	if _, err := g.Check(context.Background()); err != nil {
		t.Fatalf("first check: %v", err)
	}
	now = now.Add(5 * time.Minute)
	st, err := g.Check(context.Background())
	if err != nil {
		t.Fatalf("second check: %v", err)
	}
	if !st.Low {
		t.Fatal("expected Low=true on second check")
	}
	if st.Notified {
		t.Fatal("second check within cooldown should not notify")
	}
	if fn.calls.Load() != 1 {
		t.Fatalf("notify calls = %d, want 1 (cooldown)", fn.calls.Load())
	}

	now = now.Add(30 * time.Minute)
	st, err = g.Check(context.Background())
	if err != nil {
		t.Fatalf("third check: %v", err)
	}
	if !st.Notified {
		t.Fatal("third check after cooldown should notify")
	}
	if fn.calls.Load() != 2 {
		t.Fatalf("notify calls = %d, want 2", fn.calls.Load())
	}
}

func TestCheckNotLowNoNotify(t *testing.T) {
	fn := &fakeNotifier{}
	g := New(Config{
		Path:      "/",
		Threshold: Threshold{FreeRatio: 0.10},
		Stat: func(context.Context, string) (disk.Report, error) {
			return disk.Report{Total: 100, Free: 50, Path: "/"}, nil
		},
		Notify: fn,
	})
	st, err := g.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if st.Low || st.Notified {
		t.Fatalf("expected no low/no notify, got %+v", st)
	}
	if fn.calls.Load() != 0 {
		t.Fatalf("notify calls = %d, want 0", fn.calls.Load())
	}
}

func TestStartStopIdempotent(t *testing.T) {
	fn := &fakeNotifier{}
	g := New(Config{
		Path:      "/",
		Interval:  10 * time.Millisecond,
		Threshold: Threshold{FreeRatio: 0.10},
		Stat: func(context.Context, string) (disk.Report, error) {
			return disk.Report{Total: 100, Free: 50, Path: "/"}, nil
		},
		Notify: fn,
	})
	ctx := context.Background()
	g.Start(ctx)
	g.Start(ctx) // idempotent
	time.Sleep(25 * time.Millisecond)
	g.Stop()
	g.Stop() // idempotent
}
