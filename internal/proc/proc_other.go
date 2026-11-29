//go:build !darwin && !windows

package proc

import (
	"context"
	"errors"
)

// OtherProcs is the non-darwin/non-windows fallback (e.g. a Linux CI host,
// where we compile but cannot meaningfully enumerate AI-agent processes).
//
// It deliberately reports "cannot enumerate" rather than "nothing running".
// Per AGENTS.md ("unknown is never safe"), a caller must treat an enumeration
// failure as the agent being live — policy then locks its non-RunSafe data.
// This keeps a Linux build compile-safe AND refuses to authorize deletions it
// cannot verify, mirroring trash_other.go's "offer nothing rather than risk it"
// stance.
type OtherProcs struct{}

func New() Procs { return OtherProcs{} }

func (OtherProcs) Running(_ context.Context, _ []string) (map[string]bool, error) {
	return nil, errors.New("process enumeration not supported on this platform; treat agents as running (unknown is never safe)")
}
