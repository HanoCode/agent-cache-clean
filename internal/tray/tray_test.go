package tray

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/HanoCode/agent-cache-clean/internal/guard"
	"github.com/HanoCode/agent-cache-clean/internal/notify"
)

func testHooks() (Hooks, *int) {
	opened := 0
	return Hooks{
		OpenWindow:        func() { opened++ },
		OpenWindowAndScan: func() { opened += 10 },
		Quit:              func() { opened += 100 },
	}, &opened
}

func TestBuildMenu_ReflectsGuardState(t *testing.T) {
	off := BuildMenu(false)
	on := BuildMenu(true)

	if len(off) != 4 || len(on) != 4 {
		t.Fatalf("menu 应有 4 项，got %d / %d", len(off), len(on))
	}

	// Toggle item is the third; its label must change so the user can tell state.
	guardOff := off[2].Label
	guardOn := on[2].Label
	if guardOff == guardOn {
		t.Fatalf("守卫项标签在两种状态下不应相同：%q", guardOff)
	}

	// Menu must never offer a delete/reclaim action. The only actions allowed are
	// the four declared; assert the set contains no destructive verb.
	allowed := map[Action]bool{ActionOpen: true, ActionScan: true, ActionToggleGuard: true, ActionQuit: true}
	for _, m := range []Menu{off, on} {
		for _, it := range m {
			if !allowed[it.ID] {
				t.Fatalf("菜单出现未授权动作 %q（托盘绝不能暴露删除路径）", it.ID)
			}
		}
	}
}

func TestSelect_OpenAndScan(t *testing.T) {
	hooks, counter := testHooks()
	c := New(guard.Config{}, hooks)

	if c.Select(context.Background(), ActionOpen); *counter != 1 {
		t.Fatalf("ActionOpen 应调用 OpenWindow，counter=%d", *counter)
	}
	if c.Select(context.Background(), ActionScan); *counter != 11 {
		t.Fatalf("ActionScan 应调用 OpenWindowAndScan，counter=%d", *counter)
	}
}

func TestSelect_QuitStopsGuardAndQuits(t *testing.T) {
	hooks, counter := testHooks()
	c := New(guard.Config{Path: "/tmp"}, hooks)
	c.StartGuard(context.Background())
	if !c.GuardRunning() {
		t.Fatal("启动后守卫应处于运行状态")
	}

	if c.Select(context.Background(), ActionQuit); *counter != 100 {
		t.Fatalf("ActionQuit 应调用 Quit，counter=%d", *counter)
	}
	if c.GuardRunning() {
		t.Fatal("退出后守卫应停止")
	}
}

func TestToggleGuard_Lifecycle(t *testing.T) {
	hooks, _ := testHooks()
	c := New(guard.Config{Path: t.TempDir()}, hooks)
	ctx := context.Background()

	if c.GuardRunning() {
		t.Fatal("初始时守卫不应运行")
	}

	c.Select(ctx, ActionToggleGuard)
	if !c.GuardRunning() {
		t.Fatal("第一次切换应启动守卫")
	}

	c.Select(ctx, ActionToggleGuard)
	if c.GuardRunning() {
		t.Fatal("第二次切换应停止守卫")
	}

	// Idempotent stop must not panic or corrupt state.
	c.StopGuard()
	if c.GuardRunning() {
		t.Fatal("重复 Stop 后守卫仍应处于停止状态")
	}
}

func TestStartGuard_NoPathIsNoop(t *testing.T) {
	hooks, _ := testHooks()
	c := New(guard.Config{}, hooks)

	c.StartGuard(context.Background())
	if c.GuardRunning() {
		t.Fatal("未配置路径时不应启动守卫")
	}
}

func TestNotify_NilSenderDoesNotPanic(t *testing.T) {
	hooks, _ := testHooks()
	hooks.Notify = nil
	c := New(guard.Config{}, hooks)
	// notify with nil sender must be a silent no-op.
	c.notify("t", "b", "id")
}

func TestNotify_FailingSenderIsSwallowed(t *testing.T) {
	hooks, _ := testHooks()
	hooks.Notify = failingSender{}
	c := New(guard.Config{}, hooks)
	// A failing notification must be logged, not panic.
	c.notify("t", "b", "id")
}

func TestNotify_RealSenderReceivesInput(t *testing.T) {
	var got atomic.Value
	hooks, _ := testHooks()
	hooks.Notify = capturingSender{got: &got}
	c := New(guard.Config{Path: t.TempDir()}, hooks)
	ctx := context.Background()

	// Toggle through the menu path — StartGuard called directly is silent by design.
	c.Select(ctx, ActionToggleGuard)
	if !c.GuardRunning() {
		t.Fatal("守卫应启动")
	}
	val := got.Load()
	if val == nil {
		t.Fatal("切换守卫应触发一次通知")
	}
	if id := val.(string); id != "tray-guard" {
		t.Fatalf("通知 ID 应为 tray-guard，got %q", id)
	}
}

type failingSender struct{}

func (failingSender) Notify(context.Context, notify.Input) error { return errors.New("nope") }

// capturingSender records the notify.Input.ID of the last notification sent.
type capturingSender struct{ got *atomic.Value }

func (c capturingSender) Notify(_ context.Context, in notify.Input) error {
	c.got.Store(in.ID)
	return nil
}
