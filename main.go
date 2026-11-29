//go:build !gui

// SenseScrub — an AI agent cache cleaner for macOS and Windows.
//
// main.go is deliberately thin, following magpie: it delegates to
// internal/cli, which owns dispatch. The GUI (Wails), the menu-bar tray, and
// the CLI all funnel through the same engine; they are selected by subcommand
// and build tags, not by divergent entrypoints.
package main

import (
	"os"

	"github.com/HanoCode/agent-cache-clean/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
