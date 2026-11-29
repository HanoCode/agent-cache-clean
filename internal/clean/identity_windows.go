//go:build windows
// +build windows

package clean

import (
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// platformIdentityFromInfo builds a best-effort identity on Windows. Like the
// planner, it cannot obtain a portable file index via os.Stat, so HasInode is
// false and the executor verifies by path+size+mtime (aborting on drift).
// See identity_windows.go in internal/plan for the rationale.
func platformIdentityFromInfo(fi os.FileInfo) domain.FileIdentity {
	return domain.FileIdentity{
		Size:     fi.Size(),
		ModTime:  fi.ModTime(),
		HasInode: false,
	}
}

// newID mints a sortable, collision-resistant record id.
func newID(t time.Time) string {
	return t.UTC().Format("20060102T150405.000000000Z")
}
