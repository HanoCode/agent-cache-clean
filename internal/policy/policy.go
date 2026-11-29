// Package policy is the ONLY place where a destructive action is authorized.
//
// It sits between "the user picked something" and "the executor touches the
// disk". Every candidate that might be deleted passes through Authorize,
// which applies the four defense-in-depth gates described in DESIGN.md §II:
//
//	rule gate -> safety gate -> policy gate -> (confirmation happens above)
//
// Callers never decide permissions for themselves. A denial here is final for
// that item in that run; the executor must skip it, never force it.
//
// The policy layer is pure: it takes facts (capabilities granted, processes
// running, now) and a candidate, and returns an Effect. All disk I/O lives in
// the executor and the capability interfaces.
package policy

import (
	"fmt"
	"sync"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
)

// Capability names a scoped power the engine may exercise. The host grants a
// set of these at startup; policy never assumes one is present.
type Capability string

const (
	// CapReadHome allows stat/walk of the user home for scanning.
	CapReadHome Capability = "read.home"
	// CapTrashMove allows moving items to the OS trash.
	CapTrashMove Capability = "trash.move"
	// CapHardDelete allows permanent deletion. Denied unless the user opted
	// in AND re-confirmed. Default is Trash.
	CapHardDelete Capability = "trash.harddelete"
	// CapProcessList allows enumerating running processes to detect agents.
	CapProcessList Capability = "proc.list"
	// CapAutostart allows registering the low-disk background guard.
	CapAutostart Capability = "guard.autostart"
	// CapNotify allows posting OS notifications.
	CapNotify Capability = "ui.notify"
)

// Mode is the deletion strategy in force for a run.
type Mode string

const (
	// ModeTrash is the default: move to the OS trash, reversible.
	ModeTrash Mode = "trash"
	// ModeHardDelete permanently deletes. Requires CapHardDelete.
	ModeHardDelete Mode = "harddelete"
)

// Input bundles the runtime facts policy needs. All of it is supplied by the
// host; policy performs no I/O to obtain any of it.
type Input struct {
	// Now anchors the recency guard.
	Now time.Time
	// Mode is the requested deletion strategy.
	Mode Mode
	// Granted is the set of capabilities the host has authorized.
	Granted map[Capability]bool
	// RunningAgents are agent IDs with a live process right now.
	RunningAgents map[string]bool
	// ConfirmToken proves the confirmation gate above has passed for this
	// run. The executor supplies it only after the user explicitly
	// confirmed (UI click, or `clean --yes`). Without it nothing deletes.
	ConfirmToken string
	// MaxEntries and MaxBytes bound a single run as a runaway guard. Zero
	// disables the bound.
	MaxEntries int
	MaxBytes   int64
	// PreviewOnly marks a read-only planning pass. In preview mode the
	// confirmation / capability / mode gates are bypassed so the planner can
	// enumerate everything that WOULD be authorized — that is the whole point
	// of a preview. The safety gates (risk tier, symlink jail, protected
	// names, OS trees, recency, running-process lock) still apply, because
	// those describe the data, not the permission to delete it. Preview mode
	// can never cause a deletion: only the executor deletes, and it is handed
	// a plan that was authorized with PreviewOnly=false.
	PreviewOnly bool
}

// Effect is policy's verdict for one candidate.
type Effect int

const (
	// Allow means the candidate may be deleted (pending mode/capability).
	Allow Effect = iota
	// Skip means the candidate is refused for this run and must be left
	// untouched. The reason is human-readable for the report.
	Skip
	// NeedsConfirm means the candidate is otherwise allowed but carries a
	// risk tier that requires a distinct acknowledgment above the normal
	// confirmation (sensitive / regret). It still deletes only after that.
	NeedsConfirm
)

// Decision is the outcome of authorizing one candidate.
type Decision struct {
	Effect    Effect
	Reason    string
	TrashMode Mode // resolved deletion strategy if allowed
}

// Authorizer applies policy. Construct once per run.
type Authorizer struct {
	guard *safety.Guard
	in    Input

	// seen counts items already authorized this run, used by the runaway
	// budget guard. Guarded by mu because Authorize may be called
	// concurrently from the executor.
	// Budget accounting for the runaway guard. Both are guarded by mu because
	// Authorize may be called concurrently (bounded scan workers). seen counts
	// authorized entries; bytesSeen sums their sizes. Zero caps disable the
	// respective bound (MaxEntries==0 disables the entry cap, MaxBytes==0 the
	// byte cap).
	mu        sync.Mutex
	seen      int
	bytesSeen int64
}

// New builds an Authorizer for one run. guard is the safety oracle (already
// configured with the user's exclusion rules and OS trees); in carries the
// run's facts.
func New(guard *safety.Guard, in Input) *Authorizer {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	if in.Mode == "" {
		in.Mode = ModeTrash
	}
	return &Authorizer{guard: guard, in: in}
}

// granted reports whether a capability is present.
func (a *Authorizer) granted(c Capability) bool { return a.in.Granted[c] }

// Authorize runs the four gates for one candidate and returns the verdict.
//
// Gate 4 (confirmation) is expressed by requiring Input.ConfirmToken; without
// it every deletable item is downgraded to Skip with reason "未确认". This
// makes "nothing deletes without an explicit confirmation" a structural
// property, not a UI promise.
func (a *Authorizer) Authorize(c domain.Candidate) Decision {
	// ---- Gate 1: rule gate (risk tier) ----
	if !c.Risk.Selectable() {
		return Decision{Effect: Skip, Reason: "风险等级不可清理（保护/未识别）"}
	}
	if c.Locked {
		return Decision{Effect: Skip, Reason: lockReasonOr(c.LockReason, "已锁定")}
	}

	// ---- Gate 2: safety gate ----
	verdict, reason := a.guard.Judge(c.ResolvedPath, c.ModTime, c.Size)
	switch verdict {
	case safety.VerdictDenied:
		return Decision{Effect: Skip, Reason: reason}
	case safety.VerdictNeedsReview:
		return Decision{Effect: Skip, Reason: reason + "（近 24h 活动）"}
	}

	// Running-process lock, unless the target opted into RunSafe. This
	// describes the data's live state, so it applies in preview too — a plan
	// should show "locked because the agent is running", not hide it.
	if a.in.RunningAgents[c.Key.AgentID] && !c.RunSafe {
		return Decision{Effect: Skip,
			Reason: fmt.Sprintf("%s 正在运行，相关项已锁定（仅临时目录可清）", c.AgentName)}
	}

	// ---- Gate 3 (permission): confirmation + capability ----
	// In preview mode these are bypassed: the planner is read-only and must
	// enumerate the full set that WOULD be authorized. They gate actual
	// deletion only.
	if !a.in.PreviewOnly {
		// Confirmation is mandatory before anything deletes. Without it every
		// deletable item is refused — "nothing deletes without explicit
		// confirmation" is structural, not a UI promise.
		if a.in.ConfirmToken == "" {
			return Decision{Effect: Skip, Reason: "未获得用户确认"}
		}

		// Mode / capability authorization.
		if a.in.Mode == ModeHardDelete && !a.granted(CapHardDelete) {
			return Decision{Effect: Skip, Reason: "未授权永久删除，已回退为不可执行"}
		}
		if !a.granted(CapTrashMove) && a.in.Mode != ModeHardDelete {
			return Decision{Effect: Skip, Reason: "未授权移入废纸篓"}
		}

		// Runaway budget: bound a single run by both entry count and total
		// bytes, so a misbehaving selection (or a rule that matches far more
		// than intended) cannot silently sweep the whole home directory. Each
		// authorized item increments both counters under one lock, so an item
		// is only ever counted once against either cap. A zero cap disables
		// that bound (MaxEntries==0 -> no entry cap, MaxBytes==0 -> no byte
		// cap). Checked before the increment so the cap itself is never
		// exceeded: the item that would cross the line is refused, not the
		// next. It lives inside the confirmation gate, so preview mode (which
		// must enumerate everything) bypasses it.
		a.mu.Lock()
		if a.in.MaxEntries > 0 && a.seen+1 > a.in.MaxEntries {
			a.mu.Unlock()
			return Decision{Effect: Skip, Reason: "超出本次运行条目预算"}
		}
		if a.in.MaxBytes > 0 && a.bytesSeen+c.Size > a.in.MaxBytes {
			a.mu.Unlock()
			return Decision{Effect: Skip, Reason: "超出本次运行字节预算"}
		}
		a.seen++
		a.bytesSeen += c.Size
		a.mu.Unlock()
	}

	// ---- Gate 4 echo: risk tiers needing distinct acknowledgment ----
	if c.Risk == domain.RiskSensitive || c.Risk == domain.RiskRegret {
		return Decision{Effect: NeedsConfirm, TrashMode: a.in.Mode,
			Reason: "敏感/可再生项需单独确认"}
	}

	return Decision{Effect: Allow, TrashMode: a.in.Mode, Reason: "允许"}
}

// AuthorizeAll runs Authorize over a set, returning only the deletable ones
// plus the skipped report. NeedsConfirm items are included in deletable only
// if the caller passes requireSensitiveConfirm=false (i.e. the distinct
// acknowledgment already happened). This keeps the executor honest: it cannot
// delete what policy skipped.
func (a *Authorizer) AuthorizeAll(cands []domain.Candidate, requireSensitiveConfirm bool) (deletable []domain.Candidate, skipped []SkipReport) {
	for _, c := range cands {
		d := a.Authorize(c)
		switch d.Effect {
		case Allow:
			deletable = append(deletable, c)
		case NeedsConfirm:
			if requireSensitiveConfirm {
				skipped = append(skipped, SkipReport{Candidate: c, Reason: d.Reason})
			} else {
				deletable = append(deletable, c)
			}
		case Skip:
			skipped = append(skipped, SkipReport{Candidate: c, Reason: d.Reason})
		}
	}
	return deletable, skipped
}

// SkipReport records why an item was not deleted, for the run report.
type SkipReport struct {
	Candidate domain.Candidate
	Reason    string
}

func lockReasonOr(reason, fallback string) string {
	if reason != "" {
		return reason
	}
	return fallback
}
