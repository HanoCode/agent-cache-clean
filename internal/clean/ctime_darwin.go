//go:build darwin
// +build darwin

package clean

import (
	"syscall"
	"time"
)

// statCTime 提取 inode 变更时间。Darwin 把该字段命名为 Ctimespec。
func statCTime(st *syscall.Stat_t) time.Time {
	return time.Unix(st.Ctimespec.Sec, st.Ctimespec.Nsec)
}
