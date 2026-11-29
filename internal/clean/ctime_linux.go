//go:build linux
// +build linux

package clean

import (
	"syscall"
	"time"
)

// statCTime 提取 inode 变更时间。Linux 把该字段命名为 Ctim。
func statCTime(st *syscall.Stat_t) time.Time {
	return time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
}
