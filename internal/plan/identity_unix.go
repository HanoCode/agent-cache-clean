//go:build !windows
// +build !windows

package plan

import (
	"os"
	"syscall"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentity captures a stable file identity on Unix: device + inode,
// plus size and both timestamps. It uses Lstat so a symlink's own identity is
// captured, never its target's — matching the scanner's no-follow invariant.
//
// Deleting by (dev, inode) is the strongest TOCTOU check: if a file was
// replaced between plan and clean, the inode differs and the executor aborts
// that path rather than deleting the wrong bytes.
func platformIdentity(path string) domain.FileIdentity {
	fi, err := os.Lstat(path)
	if err != nil {
		return domain.FileIdentity{} // zero identity => executor verifies by path+size+mtime
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		// Platform without Stat_t (should not happen on Unix); fall back.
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
