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

	"github.com/HanoCode/agent-cache-clean/internal/engine"
	"github.com/HanoCode/agent-cache-clean/internal/gui"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 嵌入已构建的前端产物。生产环境由 Wails 同源提供；`wails3 dev` 可代理到 Vite 开发服务器。
//
//go:embed all:web/dist
var assets embed.FS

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
			// 菜单栏托盘尚未实现（见 TODO.md，M2 阻塞项），这里先保持常规激活策略。
			ActivationPolicy: application.ActivationPolicyRegular,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "SenseScrub",
		Width:  1180,
		Height: 780,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarDefault,
		},
	})

	if err := app.Run(); err != nil {
		log.Fatalf("sensesearch: gui: %v", err)
	}
}
