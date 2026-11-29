//go:build windows
// +build windows

package scan

import "os"

// hardlinkKey 在 Windows 上返回 ok=false：Windows 标准库的 os.Stat().Sys() 返回
// syscall.Win32FileAttributeData，它不含文件索引，因此无法便携地识别硬链接。
//
// 这是刻意的保守回退：与其捏一个我们没有的稳定身份，sizeTree 在 Windows 上不去重，
// Size 保持"逐文件累加"的诚实上界、SharedSize 恒为 0。要更精确需要在 M2+ 引入
// GetFileInformationByHandle（BY_HANDLE_FILE_INFORMATION 的 nFileIndexHigh/Low），
// 并附一个明确的理由（AGENTS.md）。
func hardlinkKey(fi os.FileInfo) (dev, inode uint64, ok bool) {
	return 0, 0, false
}
