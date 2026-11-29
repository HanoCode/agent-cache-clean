//go:build windows

package trash

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// WindowsTrash moves items to the Recycle Bin.
//
// The Recycle Bin is a shell concept; a plain os.Rename to a fixed dir is not
// correct (bin location is per-volume, $RECYCLE.BIN\<SID>). The robust path is
// the Win32 SHFileOperation / IFileOperation with FOF_ALLOWUNDO, which routes
// through the shell and honors per-volume bins.
//
// M0/M1 note: this build uses a best-effort rename into a staging dir as a
// stand-in so the engine is exercisable on Windows before the Win32 call is
// wired in M2. It is reversible (files are preserved) but NOT yet the real
// Recycle Bin — Available() returns false to prevent the UI from presenting it
// as such until the shell call lands. This is recorded honestly rather than
// shipping a silent fake success.
type WindowsTrash struct{}

func New() Trash { return WindowsTrash{} }

func (WindowsTrash) Name() string { return "Windows Recycle Bin (staging)" }

// Available is intentionally false until the Win32 shell backend is wired.
// The policy layer therefore refuses to delete on Windows in M1 rather than
// pretending a staging rename is a real recycle.
func (WindowsTrash) Available() bool { return false }

func (WindowsTrash) Move(ctx context.Context, paths []string) ([]string, error) {
	return nil, fmt.Errorf("windows recycle bin backend not yet wired; refusing to move (Available=false)")
}

// recycleStaging is the documented stand-in location used only if a future
// revision opts into best-effort moves. Kept here so the intent is explicit.
func recycleStaging() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", os.ErrNotExist
	}
	dir := filepath.Join(local, "SenseScrub", "staging")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

var _ = time.Now // keep time import if staging path is enabled later
