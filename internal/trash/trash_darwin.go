//go:build darwin

package trash

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// DarwinTrash 通过直接文件系统重命名把条目移入 ~/.Trash。
//
// 为什么不用 FINDER：探测发现 `osascript ... 告诉应用 "Finder" 删除` 会超时，
// 因为没有窗口服务器（AppleEvent 错误 -1712）。直接移入 ~/.Trash 是 GUI 和无头 CLI
// 都能依赖的。它是可恢复的（文件还在），这就是回收站契约所要求的全部。它不恢复
// Finder 记录的原始"放回"元数据，因此 M1 的 undo 会按记录的原始路径重新移入，
// 而不是依赖 Finder 的放回。
type DarwinTrash struct{}

// New 返回平台回收站后端。
func New() Trash { return DarwinTrash{} }

func (DarwinTrash) Name() string { return "macOS Trash" }

func (DarwinTrash) Available() bool {
	_, err := trashDir()
	return err == nil
}

func (DarwinTrash) Move(ctx context.Context, paths []string) ([]Entry, error) {
	dir, err := trashDir()
	if err != nil {
		return nil, err
	}
	var moved []Entry
	var firstErr error
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		dst, err := moveTo(dir, p)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var sz int64
		if fi, statErr := os.Lstat(dst); statErr == nil {
			if fi.IsDir() {
				sz = dirSize(dst)
			} else {
				sz = fi.Size()
			}
		}
		moved = append(moved, Entry{OriginalPath: p, TrashedName: dst, Size: sz, MovedAt: time.Now().UTC().Format(time.RFC3339)})
	}
	return moved, firstErr
}

func dirSize(root string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			n += fi.Size()
		}
		return nil
	})
	return n
}

func trashDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".Trash")
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("trash dir unavailable: %w", err)
	}
	return dir, nil
}

// moveTo 把 src 重命名为 dir，冲突时对 basename 做唯一化。
func moveTo(dir, src string) (string, error) {
	base := filepath.Base(src)
	dst := filepath.Join(dir, base)
	if _, err := os.Lstat(dst); err == nil {
		dst = filepath.Join(dir, fmt.Sprintf("%s.%d", base, time.Now().UnixNano()))
	}
	return dst, os.Rename(src, dst)
}
