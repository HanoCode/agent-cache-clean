//go:build windows
// +build windows

package clean

import (
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentityFromInfo 在 Windows 上尽力构建身份。与 plan 层一样，
// 它无法通过 os.Stat 获得便携文件索引，因此 HasInode 为 false，
// executor 按 path+size+mtime 验证（任何漂移都中止）。
// 理由见 internal/plan 的 identity_windows.go。
func platformIdentityFromInfo(fi os.FileInfo) domain.FileIdentity {
	return domain.FileIdentity{
		Size:     fi.Size(),
		ModTime:  fi.ModTime(),
		HasInode: false,
	}
}

// newID 生成一个可排序、抗碰撞的记录 id。
func newID(t time.Time) string {
	return t.UTC().Format("20060102T150405.000000000Z")
}
