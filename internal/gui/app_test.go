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

// fakeTrash 记录它被要求移动了什么，对应 clean 自身的测试
// 替身。它让 GUI 测试无需触碰真实的废纸篓就能断言
// "什么都没移动"/"恰好移动了这些"。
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

// fixture 构建一个指向一次性 home 的后端（这样既不会触碰真实
// 用户的 agent 目录，也不会触碰他们的 history/config 目录），
// 外加一个我们可以安全地请求删除的 codex
// computer-use 临时缓存。返回该后端、记录用
// 废纸篓，以及应当可回收的路径。
func fixture(t *testing.T) (*App, *fakeTrash, string) {
	t.Helper()
	home := t.TempDir()

	// codex computer-use 是 RiskSafe + RunSafe，因此即便没有 agent 进程
	// 在运行、除保守默认之外也没有授予进程
	// 枚举的能力，它依然是可删除的。我们把它做得足够旧，以便
	// 越过 24h 新近度守卫。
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

// Scan 是只读的：它一定不能移动或删除任何东西。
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

// 最重要的一项 GUI 安全测试：不带 confirm 的 Clean 是一次 dry-run
// 且什么也不删除，对应不带 --yes 的 `clean`。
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

// 带 confirm 时，可回收目标被移动到（假的）废纸篓。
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

// 当废纸篓后端不可用时，一次已确认的 clean 必须拒绝，而不是
// 退回到硬删除。这就是"什么都不提供"的保证。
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

// 失控预算：maxEntries 上限为 0 时允许该单个条目，但上限为 0
// 也可能意味着无上限；验证一个紧的上限在 GUI 路径中同样得到遵守。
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
