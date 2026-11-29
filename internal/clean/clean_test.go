package clean

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

// --- fakes -----------------------------------------------------------------

// fakeTrash records what it was asked to move.
type fakeTrash struct {
	name      string
	available bool
	moved     []string
	err       error
}

func (f *fakeTrash) Move(_ context.Context, paths []string) ([]trash.Entry, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.moved = append(f.moved, paths...)
	out := make([]trash.Entry, 0, len(paths))
	for _, p := range paths {
		out = append(out, trash.Entry{OriginalPath: p, TrashedName: p + ".trashed"})
	}
	return out, nil
}
func (f *fakeTrash) Name() string    { return f.name }
func (f *fakeTrash) Available() bool { return f.available }

// var _ ensures the fakes satisfy the interface at compile time.
var (
	_ trash.Trash = (*fakeTrash)(nil)
)

func mkFile(t *testing.T, dir, name string, size int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRun_UnavailableTrashRefusesEverything(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "a.bin", 100)
	bin := &fakeTrash{name: "unavailable", available: false}
	ex := New(bin)

	plan := &domain.CleanupPlan{
		Mode:    "trash",
		Entries: []domain.PathSnapshot{{Path: p, Size: 100, Identity: identityFor(t, p)}},
	}
	_, err := ex.Run(context.Background(), plan)
	if err == nil {
		t.Fatal("expected refusal when trash backend unavailable")
	}
	if bin.moved != nil {
		t.Fatalf("executor must not move anything when unavailable, moved=%v", bin.moved)
	}
}

func TestRun_MovesVerifiedEntries(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "old.bin", 2048)
	bin := &fakeTrash{name: "fake", available: true}
	ex := New(bin)

	plan := &domain.CleanupPlan{
		Mode:    "trash",
		Entries: []domain.PathSnapshot{{Path: p, Size: 2048, Identity: identityFor(t, p)}},
	}
	rep, err := ex.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if rep.Record.MovedCount != 1 {
		t.Fatalf("expected 1 moved, got %d", rep.Record.MovedCount)
	}
	if len(bin.moved) != 1 || bin.moved[0] != p {
		t.Fatalf("expected backend to receive %q, got %v", p, bin.moved)
	}
	if rep.Record.Reclaimed != 2048 {
		t.Fatalf("expected reclaimed 2048, got %d", rep.Record.Reclaimed)
	}
	if len(rep.Record.Items) != 1 || rep.Record.Items[0].Original != p {
		t.Fatalf("expected a cleanup item for undo, got %+v", rep.Record.Items)
	}
}

// The critical TOCTOU test: if the file changed after planning (here, its size
// grew), the executor must SKIP it, not delete the wrong/new bytes.
func TestRun_IdentityDriftSkipsEntry(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "changing.bin", 100)
	bin := &fakeTrash{name: "fake", available: true}
	ex := New(bin)

	// Freeze an identity captured for size 100, then grow the file.
	stale := identityFor(t, p)
	mkFile(t, dir, "changing.bin", 999) // rewrite, bigger

	plan := &domain.CleanupPlan{
		Mode:    "trash",
		Entries: []domain.PathSnapshot{{Path: p, Size: 100, Identity: stale}},
	}
	rep, err := ex.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if rep.Record.MovedCount != 0 {
		t.Fatalf("drifted entry must be skipped, moved=%d", rep.Record.MovedCount)
	}
	if len(rep.Skipped) != 1 {
		t.Fatalf("expected one skip reason, got %+v", rep.Skipped)
	}
	if len(bin.moved) != 0 {
		t.Fatalf("backend must receive nothing on drift, got %v", bin.moved)
	}
}

// A file that vanished after planning is a no-op skip, not an error.
func TestRun_VanishedFileIsNoopSkip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gone.bin")
	bin := &fakeTrash{name: "fake", available: true}
	ex := New(bin)

	plan := &domain.CleanupPlan{
		Mode:    "trash",
		Entries: []domain.PathSnapshot{{Path: p, Size: 10, Identity: domain.FileIdentity{}}},
	}
	rep, err := ex.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if rep.Record.MovedCount != 0 || len(rep.Skipped) != 1 {
		t.Fatalf("vanished file should be a skip, moved=%d skipped=%d", rep.Record.MovedCount, len(rep.Skipped))
	}
}

func TestRun_BackendErrorCountedAsFailure(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "x.bin", 10)
	bin := &fakeTrash{name: "err", available: true, err: errors.New("disk full")}
	ex := New(bin)

	plan := &domain.CleanupPlan{
		Mode:    "trash",
		Entries: []domain.PathSnapshot{{Path: p, Size: 10, Identity: identityFor(t, p)}},
	}
	// The backend returns (nil, err); nothing moves but run must not panic.
	rep, err := ex.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("backend error should be per-entry, not fatal: %v", err)
	}
	if rep.Record.FailedCount != 1 {
		t.Fatalf("expected 1 failure, got %d", rep.Record.FailedCount)
	}
}

// identityFor captures a real identity via the plan-side helper logic,
// reproduced here (Lstat + stat) so the test exercises the executor's verify.
func identityFor(t *testing.T, p string) domain.FileIdentity {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	// Reuse the clean package's own extractor for consistency.
	return platformIdentityFromInfo(fi)
}

var _ = time.Now
