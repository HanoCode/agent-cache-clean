// Package clean executes a frozen CleanupPlan: it re-verifies each entry's
// identity, then moves verified paths to the trash backend.
//
// This is the ONLY package permitted to mutate the disk (AGENTS.md: no direct
// os.Remove outside internal/clean). It never decides permissions itself —
// that is policy's job at plan time. Its two responsibilities are:
//
//  1. Identity re-verification (two-phase delete). Before touching a path it
//     re-stats and compares against the plan's frozen identity. Any drift —
//     inode changed, file replaced, size/mtime moved — aborts THAT path, not
//     the whole run. This is the TOCTOU defense.
//  2. Delegation to a trash.Trash backend. It never hard-deletes; permanent
//     deletion is a separate opt-in mode gated by policy at plan time.
//
// A Trash backend reporting Available()==false causes a full refusal (offer
// nothing rather than fall back to hard-delete — DESIGN.md §II).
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

// Executor runs a CleanupPlan against a trash backend.
type Executor struct {
	bin trash.Trash
	now time.Time
}

// New builds an Executor.
func New(bin trash.Trash) *Executor {
	return &Executor{bin: bin, now: time.Now()}
}

// Report summarizes one cleanup run for the history/undo ledger.
type Report struct {
	Record  domain.CleanupRecord
	Skipped []Skip
	Failed  []Failure
}

// Skip is an entry the executor refused before deleting (identity drift).
type Skip struct {
	Path   string
	Reason string
}

// Failure is an entry the trash backend could not move.
type Failure struct {
	Path string
	Err  error
}

// Run executes the plan. It verifies identity, moves what matches, and returns
// a report. It aborts entirely if the trash backend is unavailable (it will
// not fall back to hard delete).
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

	// Collect verified paths to move in one batch (the backend batches too).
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

	// Build the record from what actually moved; classify the rest.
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
			// Either identity-skipped (already in rep.Skipped) or the backend
			// errored on it.
			if !containsPath(toMove, snap.Path) {
				continue // already recorded as skipped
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

// verify re-checks one snapshot's identity against the live filesystem.
// Returns (reason, false) if the path must NOT be deleted.
func verify(snap domain.PathSnapshot) (string, bool) {
	fi, err := os.Lstat(snap.Path)
	if err != nil {
		if os.IsNotExist(err) {
			// Already gone: nothing to delete, treat as a no-op skip (not an
			// error). The user's goal — the file is not on disk — is met.
			return "已不存在（无需清理）", false
		}
		return "无法读取：" + err.Error(), false
	}

	live := liveIdentity(fi)
	want := snap.Identity

	// Strong check when we captured an inode identity.
	if want.HasInode && live.HasInode {
		if live.Dev != want.Dev || live.Inode != want.Inode {
			return "文件身份已变化（inode 不匹配），为安全起跳过", false
		}
	}

	// Size drift is always suspicious (file grew/shrank since plan).
	if live.Size != want.Size {
		return fmt.Sprintf("大小已变化（计划 %d → 实际 %d），跳过", want.Size, live.Size), false
	}

	// mtime drift means something rewrote it after planning.
	if !want.ModTime.IsZero() && !live.ModTime.Equal(want.ModTime) {
		return "修改时间已变化，可能正被写入，跳过", false
	}

	return "", true
}

// liveIdentity reads identity from an already-stat'd FileInfo (no extra syscall).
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

// retention is the advertised undo window. The OS may purge the trash sooner;
// this is best-effort and shown to the user (DESIGN.md: "保留 30 天").
const retention = 30 * 24 * time.Hour

// UndoReport summarizes an undo run.
type UndoReport struct {
	Restored []string
	Missing  []string // trashed item no longer present (already purged)
	Failed   []Failure
}

// Undo reverses a cleanup record by moving each item back from its trashed
// location to its original path. Items whose trashed copy is gone (already
// purged by the OS) are reported Missing, not Failed. A missing parent dir
// for the original path is recreated.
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
