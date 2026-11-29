//go:build gui

// main_gui.go — the Wails v2 desktop-app entrypoint (M2). Selected by the
// `gui` build tag (`wails build`); the default build is the AI-first CLI
// (main.go, `!gui` tag). The two frontends share one engine via
// internal/engine, so the GUI's Clean is the SAME policy-gated path as
// `clean --yes` — there is one implementation, not two that can drift.
//
// The bound struct lives in package main so Wails exposes it at
// window.go.main.App — the exact namespace web/src/App.tsx calls. It holds the
// backend as a private field and forwards ONLY the two methods the frontend
// may call (Scan, Clean). This is deliberate least-privilege: embedding the
// backend would also expose lifecycle/test helpers (Start, WithEnv) to the
// frontend, which the UI has no reason to invoke. All real logic stays in
// internal/gui (AGENTS.md: pure core, thin edges).
//
// `wails.json` declares "build:tags": "gui" so the binding generator (which
// builds a separate wailsbindings binary) sees these gui-tagged declarations.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"

	"github.com/HanoCode/agent-cache-clean/internal/engine"
	"github.com/HanoCode/agent-cache-clean/internal/gui"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:web/dist
var assets embed.FS

// App is the Wails-bound backend. It exposes only Scan and Clean to the
// frontend; the embedded backend's other methods are intentionally not bound.
type App struct {
	backend *gui.App
}

// Scan runs the read-only scan and returns the frontend contract envelope.
func (a *App) Scan() (engine.ScanJSON, error) { return a.backend.Scan() }

// Clean executes (or dry-runs) a cleanup. confirm must be true to delete —
// it is the GUI equivalent of `clean --yes`.
func (a *App) Clean(
	confirm bool,
	allowSensitive bool,
	hardDelete bool,
	maxEntries int,
	maxBytes int64,
) (gui.CleanResult, error) {
	return a.backend.Clean(confirm, allowSensitive, hardDelete, maxEntries, maxBytes)
}

// History lists past cleanups and whether each is still reversible (read-only).
func (a *App) History() (gui.HistoryResult, error) { return a.backend.History() }

// Storage builds the storage-occupancy tree for the treemap view (read-only).
func (a *App) Storage() (engine.StorageNode, error) { return a.backend.Storage() }

// startup hands the Wails runtime context to the backend.
func (a *App) startup(ctx context.Context) { a.backend.Start(ctx) }

func main() {
	backend := gui.New()

	// Serve the embedded built frontend. In production Wails serves these
	// same-origin; `wails dev` proxies to Vite's dev server for HMR.
	assetFS, err := fs.Sub(assets, "web/dist")
	if err != nil {
		log.Fatalf("sensesearch: embed web/dist: %v", err)
	}

	a := &App{backend: backend}

	err = wails.Run(&options.App{
		Title:       "SenseScrub",
		Width:       1180,
		Height:      780,
		AssetServer: &assetserver.Options{Assets: assetFS},
		OnStartup:   a.startup,
		Bind:        []interface{}{a},
		Mac: &mac.Options{
			// Menu-bar (tray) integration lands later in M2.
			TitleBar: mac.TitleBarDefault(),
		},
		Windows: &windows.Options{},
	})
	if err != nil {
		log.Fatalf("sensesearch: gui: %v", err)
	}
}
