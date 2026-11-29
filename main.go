//go:build !gui

// SenseScrub —— 面向 macOS 与 Windows 的 AI agent 缓存清理器。
//
// main.go 刻意保持单薄，遵循 magpie：它把工作委托给 internal/cli，由后者负责分发。
// GUI（Wails）、菜单栏托盘和 CLI 都汇入同一个 engine；它们由子命令和 build tag
// 选择，而不是由各自分叉的入口点。
package main

import (
	"os"

	"github.com/HanoCode/agent-cache-clean/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
