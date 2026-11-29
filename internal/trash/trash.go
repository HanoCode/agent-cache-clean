// Package trash 把"移动到操作系统废纸篓"抽象到一个接口背后。
//
// 这层间接性源于在实测（DESIGN.md §II）中发现的两个具体原因：
//
//  1. 在 macOS 上以无头方式脚本化 Finder 会超时（AppleEvent -1712），因此
//     darwin 后端必须直接移动文件，而不是用 AppleScript 驱动 Finder。
//  2. 核心引擎必须能在任意主机上保持可单元测试，包括 Linux CI 机器，
//     而不必触碰真实的废纸篓。
//
// 各实现由 build tag 选择：trash_darwin.go、trash_windows.go，
// 以及 trash_other.go（测试所用的干跑、非破坏性回退实现）。
//
// Trash 永不硬删除。永久删除是执行器中另一条单独的、需显式启用的路径，
// 由 policy.CapHardDelete 把关。
package trash

import "context"

// Trash 将路径移动到操作系统的废纸篓。
type Trash interface {
	// Move 将每个路径送入废纸篓。它为每个成功移动的路径返回一个 Entry
	// （用于撤销的 OriginalPath + TrashedName），并返回各路径的错误。
	// 某个路径失败不会中止其他路径。
	Move(ctx context.Context, paths []string) (moved []Entry, err error)

	// Name 在报告中标识该后端（例如 "macOS Trash"、
	// "Windows Recycle Bin"）。
	Name() string

	// Available 报告该后端当前是否可用。当为 false 时，调用方必须不提供
	// 任何操作，而不是回退到硬删除——参见 DESIGN.md（"offer nothing rather
	// than hard-delete"）。
	Available() bool
}

// Entry 记录一个被移动的条目以便日后恢复。由 M1 中的 history/undo 子系统持久化。
type Entry struct {
	OriginalPath string `json:"original"`
	TrashedName  string `json:"trashed_name"`
	Size         int64  `json:"size"`
	MovedAt      string `json:"moved_at"`
}
