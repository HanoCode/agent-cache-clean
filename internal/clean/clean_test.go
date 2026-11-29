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

// --- 替身（fakes） ------------------------------------------------------------

// fakeTrash 记录它被要求移动了什么。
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

// var _ 确保这些替身在编译期满足接口。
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

// 关键的 TOCTOU 测试：如果文件在规划之后发生了变化（这里是它的
// 大小变大了），executor 必须跳过它，而不是删除错误/新的字节。
func TestRun_IdentityDriftSkipsEntry(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "changing.bin", 100)
	bin := &fakeTrash{name: "fake", available: true}
	ex := New(bin)

	// 冻结一个针对大小 100 捕获的 identity，然后把文件变大。
	stale := identityFor(t, p)
	mkFile(t, dir, "changing.bin", 999) // 重写，变得更大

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

// 规划之后消失的文件是一次 no-op 跳过，而不是一个错误。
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
	// 后端返回 (nil, err)；什么都没移动，但 run 一定不能 panic。
	rep, err := ex.Run(context.Background(), plan)
	if err != nil {
		t.Fatalf("backend error should be per-entry, not fatal: %v", err)
	}
	if rep.Record.FailedCount != 1 {
		t.Fatalf("expected 1 failure, got %d", rep.Record.FailedCount)
	}
}

// identityFor 通过 plan 侧的辅助逻辑捕获真实 identity，
// 这里将其复现（Lstat + stat），以便测试真正锻炼 executor 的校验。
func identityFor(t *testing.T, p string) domain.FileIdentity {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	// 复用 clean 包自身的提取器以保持一致。
	return platformIdentityFromInfo(fi)
}

var _ = time.Now
