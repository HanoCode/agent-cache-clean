//go:build !darwin && !windows

package trash

import (
	"context"
	"errors"
)

// OtherTrash 是不受支持 host（Linux 开发机、CI）上的非破坏性回退实现。
// 它报告 Available()==false，使 policy 层拒绝每一次删除。
//
// 这是有意为之：在没有真实回收站后端的 host 上，SenseScrub 宁可什么都不提供，
// 也不回退到硬删除。见 DESIGN.md（"offer nothing rather than hard-delete"）。
type OtherTrash struct{}

func New() Trash { return OtherTrash{} }

func (OtherTrash) Name() string { return "unavailable" }

func (OtherTrash) Available() bool { return false }

func (OtherTrash) Move(ctx context.Context, paths []string) ([]Entry, error) {
	return nil, errors.New("no trash backend on this platform; refusing to delete")
}
