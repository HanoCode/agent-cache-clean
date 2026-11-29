//go:build !windows

package disk

import (
	"context"
	"fmt"
	"syscall"
)

func stat(_ context.Context, path string) (Report, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Report{}, fmt.Errorf("statfs %s: %w", path, err)
	}
	// Bavail is free space available to unprivileged user (not Bfree which
	// includes reserved blocks). Bsize is the fundamental block size.
	total := uint64(st.Blocks) * uint64(st.Bsize)
	free := uint64(st.Bavail) * uint64(st.Bsize)
	return Report{Total: total, Free: free, Path: path}, nil
}

// Default returns the platform stat implementation.
func Default() Stat { return stat }
