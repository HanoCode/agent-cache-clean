//go:build gui

// main_gui.go —— 桌面应用入口（Wails v3）。由 `gui` build tag 选择；默认构建是
// AI 优先的 CLI（main.go，`!gui` tag）。两个前端共享 internal/engine，因此 GUI 的
// 清理与 `clean --yes` 走的是同一条 policy 门控路径，不存在两份会漂移的实现。
//
// 绑定服务 SenseService 位于 package main，前端通过 `wails3 generate bindings`
// 生成的 ES 模块调用它。它把 internal/gui 后端保存在私有字段里，只转发前端需要的
// 四个方法（Scan、Clean、History、Storage）。这是最小权限设计：不把生命周期和测试
// 辅助方法（Start、WithEnv 等）暴露给前端。所有真实逻辑仍在 internal/gui 中
// （AGENTS.md 的分层：纯核心，薄边缘）。
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"

	"github.com/HanoCode/agent-cache-clean/internal/engine"
	"github.com/HanoCode/agent-cache-clean/internal/guard"
	"github.com/HanoCode/agent-cache-clean/internal/gui"
	"github.com/HanoCode/agent-cache-clean/internal/notify"
	"github.com/HanoCode/agent-cache-clean/internal/tray"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 嵌入已构建的前端产物。生产环境由 Wails 同源提供；`wails3 dev` 可代理到 Vite 开发服务器。
//
//go:embed all:web/dist
var assets embed.FS

// 嵌入菜单栏托盘图标。@2x 供视网膜屏使用，Wails 会按需选最优尺寸。
//
//go:embed build/tray/tray.png build/tray/tray@2x.png
var trayIconFS embed.FS

// SenseService 是暴露给前端的绑定服务。
type SenseService struct {
	backend *gui.App
}

// ServiceStartup 在应用启动时由 Wails 调用，把运行时上下文交给后端，
// 使长时间运行的扫描与清理可以响应取消。
func (s *SenseService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.backend.Start(ctx)
	return nil
}

// Scan 执行只读扫描，返回与前端 types.ts 契约一致的 JSON 信封。
func (s *SenseService) Scan() (engine.ScanJSON, error) {
	return s.backend.Scan()
}

// Clean 执行策略门控的清理。confirm 为 false 时只做 dry-run，等同于 CLI 不带 `--yes`。
func (s *SenseService) Clean(confirm, allowSensitive, hardDelete bool, maxEntries int, maxBytes int64) (gui.CleanResult, error) {
	return s.backend.Clean(confirm, allowSensitive, hardDelete, maxEntries, maxBytes)
}

// History 列出历史清理记录，以及每条记录是否仍可撤销（只读）。
func (s *SenseService) History() (gui.HistoryResult, error) {
	return s.backend.History()
}

// Storage 构建存储占用树，供存储视图下钻使用（只读）。
func (s *SenseService) Storage() (engine.StorageNode, error) {
	return s.backend.Storage()
}

func main() {
	assetFS, err := fs.Sub(assets, "web/dist")
	if err != nil {
		log.Fatalf("sensesearch: 嵌入 web/dist 失败: %v", err)
	}

	svc := &SenseService{backend: gui.New()}

	app := application.New(application.Options{
		Name:        "SenseScrub",
		Description: "AI agent 缓存清理工具：安全、可撤销的磁盘清理",
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assetFS),
		},
		Mac: application.MacOptions{
			// 常驻菜单栏托盘存在，应用作为「配件」运行而非前台 App：即使所有窗口
			// 都关闭，托盘仍留在菜单栏供随时打开。这不改变任何安全边界——托盘
			// 只做「打开/只读扫描/低磁盘守卫/退出」，删除仍只能经主窗口的确认门。
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "SenseScrub",
		Width:     1180,
		Height:    780,
		Frameless: true,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarDefault,
		},
	})

	// 菜单栏托盘（M2 + M4 常驻托盘）。托盘控制器住在 internal/tray（纯逻辑、可测），
	// 这里只提供宿主钩子：打开窗口、打开窗口并请前端扫描、退出。托盘绝不持有任何
	// 清理/删除能力——internal/tray 不导入 internal/clean 或 internal/policy。
	// Quit 钩子需要引用 trayCtl 自身来停守卫，故先声明再赋值。
	var trayCtl *tray.Controller
	trayCtl = tray.New(guard.Config{Path: homeDir()}, tray.Hooks{
		OpenWindow: func() { win.Show() },
		OpenWindowAndScan: func() {
			win.Show()
			app.Event.Emit("tray:scan")
		},
		Quit: func() {
			trayCtl.StopGuard()
			app.Quit()
		},
		Notify: notify.DefaultSender,
	})
	setupTray(app, trayCtl)

	if err := app.Run(); err != nil {
		log.Fatalf("sensesearch: gui: %v", err)
	}
}

// setupTray builds the Wails system tray for a Controller and keeps its menu in
// sync with the guard state. It selects the tray icon for the current appearance
// (template icon on macOS so it adapts to light/dark menu bars) and rebuilds the
// menu after each selection so the guard label reflects reality.
//
// SAFETY: every menu item routes through trayCtl.Select, which can only open the
// window, request a read-only scan, toggle the guard, or quit. No delete path is
// reachable from the tray.
func setupTray(app *application.App, ctl *tray.Controller) {
	icon1x := mustReadTrayIcon("build/tray/tray.png")
	icon2x := mustReadTrayIcon("build/tray/tray@2x.png")

	// Rebuild the menu from the controller's current guard state. Click handlers
	// dispatch by the tray.Action ID carried on each item, then refresh the menu
	// so the guard label stays accurate.
	var rebuild func(st *application.SystemTray)
	rebuild = func(st *application.SystemTray) {
		menu := application.NewMenu()
		for _, item := range tray.BuildMenu(ctl.GuardRunning()) {
			id := item.ID
			menu.Add(item.Label).OnClick(func(_ *application.Context) {
				ctl.Select(app.Context(), id)
				rebuild(st)
			})
		}
		st.SetMenu(menu)
	}

	st := app.SystemTray.New()
	st.SetIcon(icon1x)
	st.SetDarkModeIcon(icon2x)
	st.SetTooltip("SenseScrub — AI agent 缓存清理")
	// Left-click opens/focuses the window; the full menu is on right-click.
	st.OnClick(func() {
		ctl.Select(app.Context(), tray.ActionOpen)
	})
	rebuild(st)
	st.Show()
}

// mustReadTrayIcon loads an embedded tray icon or aborts startup. A missing icon
// is a build error, not a runtime condition to degrade from.
func mustReadTrayIcon(path string) []byte {
	b, err := trayIconFS.ReadFile(path)
	if err != nil {
		log.Fatalf("sensesearch: gui: 读取托盘图标 %s 失败: %v", path, err)
	}
	return b
}

// homeDir 返回守卫要监控的磁盘根目录（通常是用户主目录）。失败时留空，托盘会
// 安全地拒绝启动守卫而不是猜一个路径。
func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		log.Printf("sensesearch: gui: 解析主目录失败，低磁盘守卫不可用: %v", err)
		return ""
	}
	return h
}
