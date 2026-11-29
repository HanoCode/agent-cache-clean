//go:build windows

package disk

import (
	"context"
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpace = kernel32.NewProc("GetDiskFreeSpaceExW")
)

func stat(_ context.Context, path string) (Report, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Report{}, fmt.Errorf("abs %s: %w", path, err)
	}
	root := filepath.VolumeName(abs)
	if root == "" {
		root = abs
	}
	root = root + `\`

	ptr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return Report{}, fmt.Errorf("utf16 %s: %w", root, err)
	}
	var freeToCaller, total, free uint64
	r1, _, e := procGetDiskFreeSpace.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeToCaller)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	if r1 == 0 {
		return Report{}, fmt.Errorf("GetDiskFreeSpaceExW %s: %w", root, e)
	}
	// freeToCaller respects quota; use it as the "available to this user" value.
	return Report{Total: total, Free: freeToCaller, Path: path}, nil
}

// Default returns the platform stat implementation.
func Default() Stat { return stat }
