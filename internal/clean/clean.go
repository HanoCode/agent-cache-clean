// Package clean 执行一个已冻结的 CleanupPlan：它重新校验每个条目的身份，
// 然后将校验通过的路径移动到废纸篓后端。
//
// 这是唯一被允许修改磁盘的包（AGENTS.md：internal/clean 之外不得直接调用
// os.Remove）。它自己不做权限决策——那是 policy 在计划阶段的工作。它的两项
// 职责是：
//
//  1. 身份重新校验（两阶段删除）。在触碰某个路径之前，它会重新 stat 并与
//     计划中冻结的身份做比较。任何漂移——inode 改变、文件被替换、大小/mtime
//     变动——只会中止该路径，而不是整个运行。这就是 TOCTOU 防御。
//  2. 委托给 trash.Trash 后端。它绝不硬删除；永久删除是另一个需在计划阶段
//     由 policy 把关的可选模式。
//
// 如果某个 Trash 后端报告 Available()==false，会导致整体拒绝执行（宁可什么都不
// 提供，也不退回到硬删除——见 DESIGN.md §II）。
package clean

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

// Executor 针对一个废纸篓后端来运行 CleanupPlan。
type Executor struct {
	bin trash.Trash
	now time.Time
}

// New 构建一个 Executor。
func New(bin trash.Trash) *Executor {
	return &Executor{bin: bin, now: time.Now()}
}

// Report 汇总一次清理运行的结果，用于 history/undo 账本。
type Report struct {
	Record  domain.CleanupRecord
	Skipped []Skip
	Failed  []Failure
}

// Skip 是一个在删除前被 executor 拒绝的条目（身份漂移）。
type Skip struct {
	Path   string
	Reason string
}

// Failure 是一个废纸篓后端无法移动的条目。
type Failure struct {
	Path string
	Err  error
}

// Run 执行计划。它校验身份、移动匹配的条目，并返回一份报告。如果废纸篓
// 后端不可用，它会整体中止（不会退回到硬删除）。
func (e *Executor) Run(ctx context.Context, plan *domain.CleanupPlan) (*Report, error) {
	if !e.bin.Available() {
		return nil, fmt.Errorf("trash backend %q unavailable; refusing to delete (no hard-delete fallback)", e.bin.Name())
	}

	rep := &Report{
		Record: domain.CleanupRecord{
			ID:        newID(e.now),
			At:        e.now,
			Mode:      plan.Mode,
			TrashName: e.bin.Name(),
		},
	}

	// 收集已校验的路径，在一批中一起移动（后端也会做批量处理）。
	var toMove []string
	var movedItems []domain.CleanupItem
	var reclaimed int64

	for _, snap := range plan.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if reason, ok := verify(snap); !ok {
			rep.Skipped = append(rep.Skipped, Skip{Path: snap.Path, Reason: reason})
			continue
		}
		toMove = append(toMove, snap.Path)
	}

	moved, moveErr := e.bin.Move(ctx, toMove)
	movedByOriginal := make(map[string]trash.Entry, len(moved))
	for _, m := range moved {
		movedByOriginal[m.OriginalPath] = m
	}

	// 根据实际被移动的内容构建记录；其余的进行分类。
	for _, snap := range plan.Entries {
		ent, ok := movedByOriginal[snap.Path]
		switch {
		case ok:
			movedItems = append(movedItems, domain.CleanupItem{
				Original: snap.Path,
				Trashed:  ent.TrashedName,
				Size:     snap.Size,
			})
			reclaimed += snap.Size
			rep.Record.MovedCount++
		default:
			// 要么是身份校验跳过（已在 rep.Skipped 中），要么是后端
			// 对它报错了。
			if !containsPath(toMove, snap.Path) {
				continue // 已记录为跳过
			}
			rep.Record.FailedCount++
			rep.Failed = append(rep.Failed, Failure{Path: snap.Path, Err: firstErr(moveErr, snap.Path)})
		}
	}

	rep.Record.Items = movedItems
	rep.Record.Reclaimed = reclaimed
	rep.Record.ReversibleUntil = e.now.Add(retention)
	return rep, nil
}

// verify 针对实时文件系统重新校验某个快照的身份。
// 如果该路径不得删除，则返回 (reason, false)。
func verify(snap domain.PathSnapshot) (string, bool) {
	fi, err := os.Lstat(snap.Path)
	if err != nil {
		if os.IsNotExist(err) {
			// 已经不存在：无需删除，视为一次无操作的跳过（而不是
			// 错误）。用户的目标——文件不在磁盘上——已经达成。
			return "已不存在（无需清理）", false
		}
		return "无法读取：" + err.Error(), false
	}

	live := liveIdentity(fi)
	want := snap.Identity

	// 当我们捕获了 inode 身份时做强校验。
	if want.HasInode && live.HasInode {
		if live.Dev != want.Dev || live.Inode != want.Inode {
			return "文件身份已变化（inode 不匹配），为安全起跳过", false
		}
	}

	// 大小漂移总是可疑的（计划之后文件变大/变小了）。
	if live.Size != want.Size {
		return fmt.Sprintf("大小已变化（计划 %d → 实际 %d），跳过", want.Size, live.Size), false
	}

	// mtime 漂移意味着在规划之后有东西改写了它。
	if !want.ModTime.IsZero() && !live.ModTime.Equal(want.ModTime) {
		return "修改时间已变化，可能正被写入，跳过", false
	}

	return "", true
}

// liveIdentity 从一个已经 stat 过的 FileInfo 中读取身份（无需额外的系统调用）。
func liveIdentity(fi os.FileInfo) domain.FileIdentity {
	return platformIdentityFromInfo(fi)
}

func containsPath(paths []string, p string) bool {
	for _, x := range paths {
		if x == p {
			return true
		}
	}
	return false
}

func firstErr(err error, path string) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("未能移动到废纸篓")
}

// retention 是对外宣称的可撤销窗口。操作系统可能更早地清空废纸篓；
// 这是尽力而为的，并会展示给用户（DESIGN.md："保留 30 天"）。
const retention = 30 * 24 * time.Hour

// UndoReport 汇总一次撤销运行的结果。
type UndoReport struct {
	Restored []string
	Missing  []string // 已不存在于废纸篓中的条目（已被清空）
	Failed   []Failure
}

// Undo 通过把每个条目从其废纸篓位置移回原始路径来逆转一条清理记录。
// 那些废纸篓副本已消失的条目（已被操作系统清空）会被报告为 Missing，而不是
// Failed。如果原始路径的父目录缺失，则会被重新创建。
func (e *Executor) Undo(rec domain.CleanupRecord) *UndoReport {
	rep := &UndoReport{}
	for _, it := range rec.Items {
		if it.Trashed == "" {
			rep.Missing = append(rep.Missing, it.Original)
			continue
		}
		if _, err := os.Lstat(it.Trashed); err != nil {
			rep.Missing = append(rep.Missing, it.Original)
			continue
		}
		dir := filepath.Dir(it.Original)
		_ = os.MkdirAll(dir, 0o755)
		if err := os.Rename(it.Trashed, it.Original); err != nil {
			rep.Failed = append(rep.Failed, Failure{Path: it.Original, Err: err})
			continue
		}
		rep.Restored = append(rep.Restored, it.Original)
	}
	return rep
}
