//go:build !windows
// +build !windows

package clean

import (
	"os"
	"syscall"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentityFromInfo extracts a FileIdentity from an already-stat'd
// FileInfo (Lstat, so symlinks are not followed). Used by the executor's
// verification step without a second syscall.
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

// newID mints a sortable, collision-resistant record id.
func newID(t time.Time) string {
	return t.UTC().Format("20060102T150405.000000000Z")
}
