//go:build !windows
// +build !windows

package scan

import (
	"os"
	"syscall"
)

// hardlinkKey 在 Unix 上返回一个文件的 (device, inode) 身份，用于在同一棵目录树内
// 识别硬链接。返回 ok=false 表示该平台无法提供稳定身份（不应在 Unix 上发生），
// 调用方此时退回到不去重。
//
// 它用 Lstat，因此符号链接自身被检查、绝不会捕获 target 的 —— 对应 scanner 的
// 不跟随不变量。
func hardlinkKey(fi os.FileInfo) (dev, inode uint64, ok bool) {
	st, isStat := fi.Sys().(*syscall.Stat_t)
	if !isStat {
		return 0, 0, false
	}
	return uint64(st.Dev), st.Ino, true
}
