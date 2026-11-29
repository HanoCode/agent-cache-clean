//go:build !darwin && !windows

package trash

import (
	"context"
	"errors"
)

// OtherTrash is a non-destructive fallback for unsupported hosts (Linux dev,
// CI). It reports Available()==false so the policy layer refuses every delete.
//
// This is deliberate: on a host with no real trash backend, SenseScrub offers
// nothing rather than falling back to a hard delete. See DESIGN.md ("offer
// nothing rather than hard-delete").
type OtherTrash struct{}

func New() Trash { return OtherTrash{} }

func (OtherTrash) Name() string { return "unavailable" }

func (OtherTrash) Available() bool { return false }

func (OtherTrash) Move(ctx context.Context, paths []string) ([]string, error) {
	return nil, errors.New("no trash backend on this platform; refusing to delete")
}
