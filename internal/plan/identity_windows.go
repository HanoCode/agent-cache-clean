//go:build windows
// +build windows

package plan

import (
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentity 在 Windows 上尽力捕获文件身份。
//
// Windows 标准库里没有便携的 dev+inode；os.Stat 的 Sys() 返回一个
// syscall.Win32FileAttributeData，它不含文件索引。因此我们返回零值身份
// （HasInode=false），它告诉 executor 按 path+size+mtime 验证，并在任何漂移时中止。
// 这是刻意的保守做法：与其捏一个我们没有的稳定身份，不如退回到更弱但诚实的检查。
//
// 未来的修订可以通过 GetFileInformationByHandle（syscall）获取文件索引，
// 做更强的检查；那是 M2+，需要一个明确的理由。
func platformIdentity(path string) domain.FileIdentity {
	fi, err := os.Lstat(path)
	if err != nil {
		return domain.FileIdentity{}
	}
	return domain.FileIdentity{
		Size:    fi.Size(),
		ModTime: fi.ModTime(),
		// CTime 在 Windows 上无法通过 Lstat 便携暴露；保持零值。
		CTime:    time.Time{},
		HasInode: false,
	}
}
