//go:build windows

package trash

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// WindowsTrash 把条目移入回收站。
//
// 回收站是 shell 概念；用普通 os.Rename 移到固定目录并不正确（bin 的位置是按卷分区的，
// $RECYCLE.BIN\<SID>）。稳妥的路径是用 Win32 SHFileOperation / IFileOperation，
// 带 FOF_ALLOWUNDO，它会经过 shell 并遵守按卷分区的回收站。
//
// M0/M1 注：本构建用尽力重命名到暂存目录作为替代，使 engine 在 M2 接上 Win32
// 调用之前能在 Windows 上运行。它是可恢复的（文件保留）但还不是真正的回收站 ——
// Available() 返回 false，使 UI 在 shell 调用落地之前不显示它。这是诚实地记录，
// 而不是发送一个静默的假成功。
type WindowsTrash struct{}

func New() Trash { return WindowsTrash{} }

func (WindowsTrash) Name() string { return "Windows Recycle Bin (staging)" }

// Available 在 Win32 shell 后端接上之前刻意保持 false。
// 因此 policy 层在 M1 的 Windows 上拒绝删除，而不是把暂存重命名当作真实回收。
func (WindowsTrash) Available() bool { return false }

func (WindowsTrash) Move(ctx context.Context, paths []string) ([]Entry, error) {
	return nil, fmt.Errorf("windows recycle bin backend not yet wired; refusing to move (Available=false)")
}

// recycleStaging 是记录的替代位置，只在未来的修订选择做尽力移动时才使用。
// 保留在这里，使意图明确。
func recycleStaging() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", os.ErrNotExist
	}
	dir := filepath.Join(local, "SenseScrub", "staging")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

var _ = time.Now // keep time import if staging path is enabled later
