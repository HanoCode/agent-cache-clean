//go:build windows
// +build windows

package plan

import (
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentity captures a best-effort file identity on Windows.
//
// Windows has no portable dev+inode in the standard library; os.Stat's Sys()
// returns a syscall.Win32FileAttributeData that lacks a file index. We therefore
// return a zero identity (HasInode=false), which tells the executor to verify by
// path + size + mtime only and to abort on any drift. This is deliberately
// conservative: rather than fake a stable identity we don't have, we degrade to
// the weaker-but-honest check.
//
// A future revision can obtain the file index via GetFileInformationByHandle
// (syscall) for a stronger check; that is M2+ and needs a stated reason.
func platformIdentity(path string) domain.FileIdentity {
	fi, err := os.Lstat(path)
	if err != nil {
		return domain.FileIdentity{}
	}
	return domain.FileIdentity{
		Size:    fi.Size(),
		ModTime: fi.ModTime(),
		// CTime is not exposed portably on Windows via Lstat; leave zero.
		CTime:    time.Time{},
		HasInode: false,
	}
}
