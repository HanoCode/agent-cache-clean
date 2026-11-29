// Package trash abstracts "move to the OS trash" behind an interface.
//
// This indirection exists for two concrete reasons discovered by probing
// (DESIGN.md §II):
//
//  1. Scripting Finder times out headlessly on macOS (AppleEvent -1712), so the
//     darwin backend must move files directly rather than AppleScript Finder.
//  2. The core engine must stay unit-testable on any host, including a Linux
//     CI box, without touching a real trash.
//
// Implementations are selected by build tag: trash_darwin.go, trash_windows.go,
// and trash_other.go (a dry, non-destructive fallback used by tests).
//
// A Trash never hard-deletes. Permanent deletion is a separate, opt-in path in
// the executor, gated by policy.CapHardDelete.
package trash

import "context"

// Trash moves paths to the operating system's trash.
type Trash interface {
	// Move sends each path to the trash. It returns the paths that were
	// moved (for the undo ledger) and any per-path errors. A failure on one
	// path does not abort the others.
	Move(ctx context.Context, paths []string) (moved []string, err error)

	// Name identifies the backend in reports (e.g. "macOS Trash",
	// "Windows Recycle Bin").
	Name() string

	// Available reports whether this backend can operate right now. When
	// false, callers must offer nothing rather than fall back to a hard
	// delete — see DESIGN.md ("offer nothing rather than hard-delete").
	Available() bool
}

// Entry records one moved item so it can be restored. Persisted by the
// history/undo subsystem in M1.
type Entry struct {
	OriginalPath string `json:"original"`
	TrashedName  string `json:"trashed_name"`
	Size         int64  `json:"size"`
	MovedAt      string `json:"moved_at"`
}
