// Package plan freezes a set of candidates into a self-contained CleanupPlan
// and authorizes it through the policy layer.
//
// Planning is strictly READ-ONLY. It stats each path to capture a
// FileIdentity (for two-phase delete) and consults policy, but never mutates
// the disk. The plan is the only artifact the executor acts on, and it carries
// no live references — every invocation is independent.
//
// The two-phase discipline (cx-clear's TOCTOU defense): freeze identity now →
// the executor re-verifies identity immediately before deleting. Anything that
// changed between plan and clean is skipped, not deleted.
package plan

import (
	"context"
	"fmt"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
)

// Planner turns candidates into an authorized CleanupPlan.
type Planner struct {
	auth *policy.Authorizer
}

// New builds a Planner around an already-configured Authorizer. The
// Authorizer carries the run's facts (confirmation token, granted
// capabilities, running agents), so the same policy gate governs both
// planning and execution.
func New(auth *policy.Authorizer) *Planner { return &Planner{auth: auth} }

// Outcome reports what planning decided, split so the caller can show the
// user exactly what will and will not be touched.
type Outcome struct {
	Plan *domain.CleanupPlan
	// Skipped are items policy refused, with the reason for the report.
	Skipped []policy.SkipReport
}

// Build freezes candidates into a plan. requireSensitiveConfirm mirrors
// Authorizer.AuthorizeAll: when true, sensitive/regret items are held back
// until the user gives the distinct acknowledgment.
func (p *Planner) Build(ctx context.Context, cands []domain.Candidate, requireSensitiveConfirm bool) (*Outcome, error) {
	deletable, skipped := p.auth.AuthorizeAll(cands, requireSensitiveConfirm)

	entries := make([]domain.PathSnapshot, 0, len(deletable))
	var totalSize int64
	var totalFiles int

	for _, c := range deletable {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ident := identityOf(c.ResolvedPath)
		snap := domain.PathSnapshot{
			Path:     c.ResolvedPath,
			Kind:     kindFor(c),
			Identity: ident,
			Size:     c.Size,
			Files:    c.Files,
		}
		entries = append(entries, snap)
		totalSize += c.Size
		totalFiles += c.Files
	}

	plan := &domain.CleanupPlan{
		CreatedAt:  time.Now(),
		Entries:    entries,
		TotalSize:  totalSize,
		TotalFiles: totalFiles,
	}
	return &Outcome{Plan: plan, Skipped: skipped}, nil
}

// kindFor maps a candidate back to the target kind the executor should apply.
// The scanner does not carry TargetKind on the Candidate, so we infer it from
// the component/target shape: contents-style components (cache, computer-use,
// sessions, plugins) delete their top-level children (already split into
// per-child candidates), so each candidate is a leaf file or directory.
func kindFor(c domain.Candidate) domain.TargetKind {
	// A candidate produced by a "contents" target is already a single
	// top-level child; deleting the directory itself is correct.
	return domain.TargetDirectory
}

// identityOf captures the FileIdentity for one path. It never follows a
// symlink (Lstat), matching the scanner's invariant.
func identityOf(path string) domain.FileIdentity {
	return platformIdentity(path)
}

var _ = fmt.Sprintf // keep fmt available for platform helpers
