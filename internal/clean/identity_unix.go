//go:build !windows
// +build !windows

package clean

import (
	"os"
	"syscall"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentityFromInfo 从一个已经 stat 过的 FileInfo 提取 FileIdentity
// （用 Lstat，因此不跟随 symlink）。供 executor 的验证步骤使用，无需第二次 syscall。
func platformIdentityFromInfo(fi os.FileInfo) domain.FileIdentity {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return domain.FileIdentity{Size: fi.Size(), ModTime: fi.ModTime()}
	}
	return domain.FileIdentity{
		Dev:      uint64(st.Dev),
		Inode:    st.Ino,
		Size:     fi.Size(),
		ModTime:  fi.ModTime(),
		CTime:    statCTime(st),
		HasInode: true,
	}
}

// newID 生成一个可排序、抗碰撞的记录 id。
func newID(t time.Time) string {
	return t.UTC().Format("20060102T150405.000000000Z")
}
