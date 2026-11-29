//go:build darwin
// +build darwin

package clean

import (
	"syscall"
	"time"
)

// statCTime extracts the inode change time. Darwin names the field Ctimespec.
func statCTime(st *syscall.Stat_t) time.Time {
	return time.Unix(st.Ctimespec.Sec, st.Ctimespec.Nsec)
}
