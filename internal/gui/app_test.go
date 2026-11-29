package gui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

// fakeTrash records what it was asked to move, mirroring clean's own test
// double. It lets a GUI test assert "nothing moved" / "moved exactly these" without
// touching a real trash.
type fakeTrash struct {
	name      string
	available bool
	moved     []string
}

func (f *fakeTrash) Move(_ context.Context, ps []string) ([]trash.Entry, error) {
	f.moved = append(f.moved, ps...)
	out := make([]trash.Entry, 0, len(ps))
	for _, p := range ps {
		out = append(out, trash.Entry{OriginalPath: p, TrashedName: p + ".trashed"})
	}
	return out, nil
}
func (f *fakeTrash) Name() string    { return f.name }
func (f *fakeTrash) Available() bool { return f.available }

var _ trash.Trash = (*fakeTrash)(nil)

// fixture builds a backend pointed at a throwaway home (so neither the real
// user's agent dirs nor their history/config dir are touched), plus a codex
// computer-use temp cache we can safely ask to delete. Returns the backend, the
// recording trash, and the path that should be reclaimable.
func fixture(t *testing.T) (*App, *fakeTrash, string) {
	t.Helper()
	home := t.TempDir()

	// codex computer-use is RiskSafe + RunSafe, so it is deletable even though
	// no agent process is running and no capability is granted for process
	// enumeration beyond the conservative default. We make it old enough to
	// clear the 24h recency guard.
	target := mkFile(t, home, ".codex/computer-use/shot.png", 4096, true)

	bin := &fakeTrash{name: "fake", available: true}
	app := New().WithEnv(paths.Env{
		Home:   home,
		OS:     "darwin",
		Getenv: func(string) string { return "" },
	}).WithTrash(bin)
	return app, bin, target
}

func mkFile(t *testing.T, base, rel string, size int, old bool) string {
	t.Helper()
	p := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if old {
		past := time.Now().Add(-72 * time.Hour)
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// Scan is read-only: it must not move or remove anything.
func TestScan_ReadOnly(t *testing.T) {
	app, bin, target := fixture(t)

	res, err := app.Scan()
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(res.Candidates) == 0 {
		t.Fatal("expected candidates from fixture")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("Scan must be read-only but the file is gone: %v", err)
	}
	if len(bin.moved) != 0 {
		t.Fatalf("Scan moved files: %v", bin.moved)
	}
}

// The single most important GUI safety test: Clean WITHOUT confirm is a dry-run
// and deletes nothing, mirroring `clean` without --yes.
func TestClean_NoConfirmIsDryRun(t *testing.T) {
	app, bin, target := fixture(t)

	res, err := app.Clean(false /*confirm*/, false, false, 0, 0)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if !res.DryRun {
		t.Fatalf("expected dry-run without confirm, got %+v", res)
	}
	if len(res.Paths) == 0 {
		t.Fatal("dry-run should list what WOULD move")
	}
	if len(bin.moved) != 0 {
		t.Fatalf("dry-run must not move anything, moved=%v", bin.moved)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("dry-run deleted the file: %v", err)
	}
}

// With confirm, the reclaimable target moves to the (fake) trash.
func TestClean_ConfirmMovesToTrash(t *testing.T) {
	app, bin, target := fixture(t)

	res, err := app.Clean(true /*confirm*/, false, false, 0, 0)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if res.DryRun {
		t.Fatalf("expected a real run with confirm, got dry-run")
	}
	if res.Moved == 0 {
		t.Fatalf("expected items moved, got %+v", res)
	}
	found := false
	for _, m := range bin.moved {
		if m == target || strings.HasSuffix(m, filepath.Base(target)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %q among moved, got %v", target, bin.moved)
	}
}

// When the trash backend is unavailable, a confirmed clean must REFUSE rather
// than fall back to a hard delete. This is the "offer nothing" guarantee.
func TestClean_TrashUnavailableRefuses(t *testing.T) {
	home := t.TempDir()
	mkFile(t, home, ".codex/computer-use/shot.png", 4096, true)

	bin := &fakeTrash{name: "unavailable", available: false}
	app := New().WithEnv(paths.Env{
		Home:   home,
		OS:     "darwin",
		Getenv: func(string) string { return "" },
	}).WithTrash(bin)

	res, err := app.Clean(true /*confirm*/, false, false, 0, 0)
	if err == nil {
		t.Fatalf("expected a refusal when trash is unavailable, got %+v", res)
	}
	if res.DryRun {
		t.Fatal("a refusal is not a dry-run")
	}
	if len(bin.moved) != 0 {
		t.Fatalf("refused clean must not move anything, moved=%v", bin.moved)
	}
}

// Runaway budget: a maxEntries cap of 0 allows the single item, but a cap of 0
// means unbounded; verify a tight cap is honoured through the GUI path too.
func TestClean_MaxEntriesBudget(t *testing.T) {
	home := t.TempDir()
	mkFile(t, home, ".codex/computer-use/a.png", 4096, true)
	mkFile(t, home, ".codex/computer-use/b.png", 4096, true)

	bin := &fakeTrash{name: "fake", available: true}
	app := New().WithEnv(paths.Env{
		Home:   home,
		OS:     "darwin",
		Getenv: func(string) string { return "" },
	}).WithTrash(bin)

	res, err := app.Clean(true, false, false, 1 /*maxEntries*/, 0)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if res.Moved > 1 {
		t.Fatalf("maxEntries=1 but moved %d items: %+v", res.Moved, res)
	}
}
