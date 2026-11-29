// Package tray wires the macOS / Windows menu-bar (system tray) presence.
//
// The tray is deliberately thin and additive. It is a *presence and convenience*
// surface only: it can open the main window, trigger a read-only scan, and run the
// low-disk guard (internal/guard). It exposes **no delete path whatsoever** — the
// package never imports internal/clean or internal/policy, so there is structurally
// no way to reclaim space from the tray. Every destructive action still requires
// the main window, the plan/preview, and the explicit confirm gate.
//
// This file is pure: it models the menu and routes selections without importing
// any GUI framework, so the routing logic is unit-testable on any host (AGENTS.md:
// pure core, thin edges). The Wails SystemTray binding lives in main_gui.go and
// forwards tray events into a Controller built here.
package tray

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/HanoCode/agent-cache-clean/internal/guard"
	"github.com/HanoCode/agent-cache-clean/internal/notify"
)

// Action identifies a tray menu selection. The Wails binding maps a clicked
// item's ID back to one of these and calls Controller.Select.
type Action string

const (
	// ActionOpen opens / focuses the main window.
	ActionOpen Action = "open"
	// ActionScan opens the main window and asks the frontend to run a fresh
	// read-only scan (delivered as a Wails event; the frontend owns the call).
	ActionScan Action = "scan"
	// ActionToggleGuard starts or stops the low-disk background guard.
	ActionToggleGuard Action = "toggle-guard"
	// ActionQuit exits the application.
	ActionQuit Action = "quit"
)

// Item is one entry in the tray menu.
type Item struct {
	ID    Action
	Label string
	// Disabled greys the item out (used for labels that only report status).
	Disabled bool
}

// Menu is the tray's right-click menu, in display order.
type Menu []Item

// BuildMenu returns the tray menu. The guard item's label reflects whether the
// guard is currently running, so the menu is rebuilt after each toggle.
func BuildMenu(guardRunning bool) Menu {
	guardLabel := "启动低磁盘守卫"
	if guardRunning {
		guardLabel = "停止低磁盘守卫"
	}
	return Menu{
		{ID: ActionOpen, Label: "打开 SenseScrub"},
		{ID: ActionScan, Label: "打开并扫描"},
		{ID: ActionToggleGuard, Label: guardLabel},
		{ID: ActionQuit, Label: "退出"},
	}
}

// Hooks are the host capabilities the tray needs from the Wails layer.
// They are injected so this package never imports the GUI framework.
type Hooks struct {
	// OpenWindow shows and focuses the main window.
	OpenWindow func()
	// OpenWindowAndScan shows the main window and emits a frontend event telling
	// it to run a fresh scan. The frontend performs the scan itself (read-only)
	// so the tray never needs the scan engine.
	OpenWindowAndScan func()
	// Quit exits the application.
	Quit func()
	// Notify posts an OS notification. Nil disables notifications.
	Notify notify.Sender
}

// Controller owns the tray's behaviour: it routes selections, drives the
// low-disk guard, and surfaces guard findings as OS notifications.
//
// It is safe for concurrent use: tray callbacks may fire from the GUI run loop
// while the guard ticks on a background goroutine.
type Controller struct {
	mu    sync.Mutex
	hooks Hooks
	guard *guard.Guard
	cfg   guard.Config
	// guardOn mirrors whether Start has been called without a matching Stop.
	guardOn bool
}

// New builds a Controller. guardCfg configures the low-disk monitor; a zero
// Path disables the guard toggle (the menu still shows, it just reports the
// guard cannot run and never starts). Hooks must be provided by the host.
func New(guardCfg guard.Config, hooks Hooks) *Controller {
	return &Controller{hooks: hooks, cfg: guardCfg}
}

// Select routes a menu selection. It returns the resulting guard-running state
// so the host can rebuild the menu label. Errors are logged, never fatal: the
// tray must not take the app down over a failed toggle.
func (c *Controller) Select(ctx context.Context, a Action) (guardRunning bool) {
	switch a {
	case ActionOpen:
		if c.hooks.OpenWindow != nil {
			c.hooks.OpenWindow()
		}
	case ActionScan:
		if c.hooks.OpenWindowAndScan != nil {
			c.hooks.OpenWindowAndScan()
		}
	case ActionToggleGuard:
		c.toggleGuard(ctx)
	case ActionQuit:
		c.StopGuard()
		if c.hooks.Quit != nil {
			c.hooks.Quit()
		}
	default:
		log.Printf("sensesearch: tray: 未知的菜单动作 %q", a)
	}
	return c.GuardRunning()
}

// ToggleGuard starts or stops the low-disk guard. Guard notifications reuse the
// host's notify sender so findings surface as real OS notifications.
func (c *Controller) toggleGuard(ctx context.Context) {
	if c.GuardRunning() {
		c.StopGuard()
		c.notify("SenseScrub", "已停止低磁盘守卫。", "tray-guard")
		return
	}
	c.StartGuard(ctx)
	c.notify("SenseScrub", "已启动低磁盘守卫，磁盘空间偏低时会提醒你。", "tray-guard")
}

// StartGuard begins monitoring. It is a no-op when no path is configured.
func (c *Controller) StartGuard(ctx context.Context) {
	if c.cfg.Path == "" {
		log.Printf("sensesearch: tray: 未配置磁盘检查路径，无法启动守卫")
		return
	}
	g := guard.New(c.cfg)
	g.Start(ctx)
	c.mu.Lock()
	c.guard = g
	c.guardOn = true
	c.mu.Unlock()
}

// StopGuard halts monitoring. It is idempotent.
func (c *Controller) StopGuard() {
	c.mu.Lock()
	g := c.guard
	c.guard = nil
	c.guardOn = false
	c.mu.Unlock()
	if g != nil {
		g.Stop()
	}
}

// GuardRunning reports whether the low-disk guard is currently running.
func (c *Controller) GuardRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.guardOn
}

// GuardStatus returns the most recent low-disk check, or false if none has run.
// Useful for a tooltip or a menu-line status readout.
func (c *Controller) GuardStatus() (guard.Status, bool) {
	c.mu.Lock()
	g := c.guard
	c.mu.Unlock()
	if g == nil {
		return guard.Status{}, false
	}
	st := g.LastStatus()
	return st, !st.At.IsZero()
}

// notify posts an OS notification, best-effort. A nil or failing sender is
// logged and swallowed: the tray must never crash the app over a notification.
func (c *Controller) notify(title, body, id string) {
	if c.hooks.Notify == nil {
		return
	}
	if err := c.hooks.Notify.Notify(context.Background(), notify.Input{
		Title: title,
		Body:  body,
		ID:    id,
	}); err != nil {
		log.Printf("sensesearch: tray: 发送通知失败: %v", fmt.Sprint(err))
	}
}
