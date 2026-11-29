//go:build !windows
// +build !windows

package plan

import (
	"os"
	"syscall"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentity 在 Unix 上捕获稳定文件身份：device + inode、大小和两个时间戳。
// 它用 Lstat，因此符号链接自身的身份被捕获，绝不会捕获 target 的 —— 对应 scanner 的
// 不跟随不变性。
//
// 按 (dev, inode) 删除是最强的 TOCTOU 检查：如果文件在 plan 与 clean 之间被替换，
// inode 就会不同，executor 会中止该路径，而不是删错字节。
func platformIdentity(path string) domain.FileIdentity {
	fi, err := os.Lstat(path)
	if err != nil {
		return domain.FileIdentity{} // zero identity => executor verifies by path+size+mtime
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		// Platform 在 Unix 上没有 Stat_t（本不该发生）；回退。
		return domain.FileIdentity{
			Size:    fi.Size(),
			ModTime: fi.ModTime(),
		}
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
