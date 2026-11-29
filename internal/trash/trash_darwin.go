//go:build darwin

package trash

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// DarwinTrash moves items to ~/.Trash by direct filesystem rename.
//
// WHY NOT FINDER: probing showed `osascript ... tell application "Finder" to
// delete` times out with no window server (AppleEvent error -1712). A direct
// move to ~/.Trash is what the GUI and the headless CLI can both rely on. It
// is reversible (the file still exists) which is all the trash contract
// requires. It does not restore the exact original "put back" metadata that
// Finder records, so undo in M1 re-moves by recorded original path rather than
// relying on Finder's put-back.
type DarwinTrash struct{}

// New returns the platform trash backend.
func New() Trash { return DarwinTrash{} }

func (DarwinTrash) Name() string { return "macOS Trash" }

func (DarwinTrash) Available() bool {
	_, err := trashDir()
	return err == nil
}

func (DarwinTrash) Move(ctx context.Context, paths []string) ([]string, error) {
	dir, err := trashDir()
	if err != nil {
		return nil, err
	}
	var moved []string
	var firstErr error
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		dst, err := moveTo(dir, p)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		_ = dst
		moved = append(moved, p)
	}
	return moved, firstErr
}

func trashDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".Trash")
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("trash dir unavailable: %w", err)
	}
	return dir, nil
}

// moveTo renames src into dir, uniquifying the basename on collision.
func moveTo(dir, src string) (string, error) {
	base := filepath.Base(src)
	dst := filepath.Join(dir, base)
	if _, err := os.Lstat(dst); err == nil {
		dst = filepath.Join(dir, fmt.Sprintf("%s.%d", base, time.Now().UnixNano()))
	}
	return dst, os.Rename(src, dst)
}
