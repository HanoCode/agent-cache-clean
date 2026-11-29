// Package engine is the shared orchestration layer for both the CLI and the
// GUI (M2). It owns the scan → authorize pipeline so that the GUI's Clean is
// structurally the SAME policy-gated path as the CLI's `clean --yes` — there
// is one implementation, not two that can drift.
//
// Why this package exists: AGENTS.md requires that every destructive action
// routes through internal/policy → internal/clean, and that the GUI never
// decides permissions for itself. By lifting the pipeline here (below the
// cli/gui edge layers) both frontends are forced through one gate. The GUI
// cannot weaken it without editing this package, which is reviewed as safety
// code.
//
// Layering (AGENTS.md): domain → paths/safety → registry → scan → plan/policy
// → clean → cli/gui. engine sits at the plan/policy band and is imported by
// cli and gui; it never imports them.
//
// This package is SAFETY CODE. A change here can cause data loss on other
// people's machines. Refuse when in doubt.
package engine

import (
	"context"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plugin"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
	"github.com/HanoCode/agent-cache-clean/internal/proc"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
	"github.com/HanoCode/agent-cache-clean/internal/scan"
)

// SafetyGuard builds the safety oracle from the run's environment. It carries
// no user exclusion rules yet (M2 will add a settings-driven list); it still
// enforces protected names/extensions, OS protected trees, and the recency
// guard, which is what stops the destructive half from touching credentials.
func SafetyGuard(env paths.Env) *safety.Guard {
	return safety.NewGuard(env, time.Now(), nil)
}

// ScanAndAuthorize is the shared pipeline for plan and clean: scan read-only,
// then authorize the candidates through the policy layer. It is the single
// path both the CLI and the GUI use to reach the policy gate.
//
// runningAgents is obtained from proc.Procs so policy can lock non-RunSafe
// targets of any currently-running agent. When proc enumeration fails we
// treat the result as "unknown" and refuse rather than risk a race (see
// AGENTS.md prime directive).
//
// confirmToken proves the confirmation gate passed. The GUI mints it only
// after the user explicitly confirmed; the CLI mints it only with --yes.
// Without it CapTrashMove is not granted and policy refuses every deletion.
func ScanAndAuthorize(
	ctx context.Context,
	env paths.Env,
	agents []string,
	workers int,
	confirmToken string,
	mode policy.Mode,
	allowSensitive bool,
	preview bool,
	maxEntries int,
	maxBytes int64,
) ([]domain.Candidate, *policy.Authorizer, error) {
	reg := plugin.LoadFromEnv(env).Build(env)
	sc := scan.New(scan.Options{Env: env, Workers: workers})
	res, err := sc.Run(ctx, reg, agents)
	if err != nil {
		return nil, nil, err
	}

	// Enumerate running processes. On failure treat every agent as "unknown"
	// (conservative: policy will block non-RunSafe targets). Never skip the
	// check because "unknown is never safe" (AGENTS.md).
	runningAgents := QueryRunningAgents(ctx, reg)

	granted := map[policy.Capability]bool{
		policy.CapReadHome:    true,
		policy.CapProcessList: true,
		// CapTrashMove is granted only for a confirmed run; the trash backend
		// availability is checked separately by the executor.
		policy.CapTrashMove: confirmToken != "",
	}
	if mode == policy.ModeHardDelete && confirmToken != "" {
		granted[policy.CapHardDelete] = true
	}

	in := policy.Input{
		Now:           time.Now(),
		Mode:          mode,
		Granted:       granted,
		RunningAgents: runningAgents,
		ConfirmToken:  confirmToken,
		PreviewOnly:   preview,
		MaxEntries:    maxEntries,
		MaxBytes:      maxBytes,
	}
	auth := policy.New(SafetyGuard(env), in)
	return res.Candidates, auth, nil
}

// QueryRunningAgents calls proc.New().Running for every registered agent's
// prefixes and returns the set of agent IDs that have a live process.
//
// On error, it treats the agent as running (so policy blocks its non-RunSafe
// data). This is the safe conservative choice: "unknown is never safe". A
// detection failure must never become a deletion.
func QueryRunningAgents(ctx context.Context, reg *registry.Registry) map[string]bool {
	out := map[string]bool{}
	p := proc.New()
	for _, a := range reg.All() {
		if len(a.RunningProcessPrefixes) == 0 {
			continue
		}
		results, err := p.Running(ctx, a.RunningProcessPrefixes)
		if err != nil {
			// Enumeration failed: treat as running (block non-RunSafe) rather
			// than risk a scan/delete race. The absence of a positive signal
			// means "not safe", not "not running".
			out[a.ID] = true
			continue
		}
		for _, prefix := range a.RunningProcessPrefixes {
			if results[prefix] {
				out[a.ID] = true
				break
			}
		}
	}
	return out
}

// This section defines the JSON contract the GUI binds over. It mirrors
// web/src/types.ts, which is the SINGLE contract between the Go engine and the
// React frontend (see that file's header). The CLI's `scan` output and the
// GUI's App.Scan both serialize through ToScanJSON so there is exactly one
// mapping that can drift.

// TargetKeyJSON mirrors types.ts TargetKey.
type TargetKeyJSON struct {
	AgentID     string `json:"agentId"`
	ComponentID string `json:"componentId"`
	TargetID    string `json:"targetId"`
}

// CandidateJSON mirrors types.ts Candidate.
type CandidateJSON struct {
	Key          TargetKeyJSON `json:"key"`
	AgentName    string        `json:"agentName"`
	AgentColor   string        `json:"agentColor"`
	Kind         string        `json:"kind"`
	ComponentID  string        `json:"componentId"`
	TargetID     string        `json:"targetId"`
	ResolvedPath string        `json:"resolvedPath"`
	DisplayPath  string        `json:"displayPath"`
	Risk         string        `json:"risk"`
	Size         int64         `json:"size"`
	Files        int           `json:"files"`
	ModTime      string        `json:"modTime"`
	AgeBucket    string        `json:"ageBucket"`
	Selected     bool          `json:"selected"`
	Locked       bool          `json:"locked"`
	LockReason   string        `json:"lockReason"`
	Description  string        `json:"description"`
	RunSafe      bool          `json:"runSafe"`
}

// TotalsJSON mirrors types.ts Totals.
type TotalsJSON struct {
	Candidates   int   `json:"candidates"`
	TotalSize    int64 `json:"totalSize"`
	SelectedSize int64 `json:"selectedSize"`
	GuardedSize  int64 `json:"guardedSize"`
	Locked       int   `json:"locked"`
	ReadErrors   int   `json:"readErrors"`
}

// ScanJSON is the full envelope the frontend reads. It mirrors types.ts
// ScanResult, plus a `note` and `generatedAt` the CLI also emits.
type ScanJSON struct {
	GeneratedAt string          `json:"generatedAt"`
	Note        string          `json:"note"`
	Totals      TotalsJSON      `json:"totals"`
	Candidates  []CandidateJSON `json:"candidates"`
	Errors      []string        `json:"errors"`
}

// ToCandidateJSON maps a domain.Candidate onto the frontend contract.
func ToCandidateJSON(c domain.Candidate) CandidateJSON {
	mt := ""
	if !c.ModTime.IsZero() {
		mt = c.ModTime.UTC().Format(time.RFC3339)
	}
	return CandidateJSON{
		Key: TargetKeyJSON{
			AgentID:     c.Key.AgentID,
			ComponentID: c.Key.ComponentID,
			TargetID:    c.Key.TargetID,
		},
		AgentName:    c.AgentName,
		AgentColor:   c.AgentColor,
		Kind:         string(c.Kind),
		ComponentID:  c.ComponentID,
		TargetID:     c.TargetID,
		ResolvedPath: c.ResolvedPath,
		DisplayPath:  c.DisplayPath,
		Risk:         string(c.Risk),
		Size:         c.Size,
		Files:        c.Files,
		ModTime:      mt,
		AgeBucket:    ageBucketName(c.AgeBucket),
		Selected:     c.Selected,
		Locked:       c.Locked,
		LockReason:   c.LockReason,
		Description:  c.Description,
		RunSafe:      c.RunSafe,
	}
}

// ageBucketName maps a domain.AgeBucket onto its frontend string.
func ageBucketName(b domain.AgeBucket) string {
	switch b {
	case domain.AgeToday:
		return "today"
	case domain.AgeWeek:
		return "week"
	case domain.AgeMonth:
		return "month"
	case domain.AgeQuarter:
		return "quarter"
	default:
		return "older"
	}
}

// ToScanJSON converts a scan Result into the frontend envelope, rolling up the
// totals the UI header and the Organism both read.
func ToScanJSON(res *scan.Result, generatedAt time.Time) ScanJSON {
	cands := make([]CandidateJSON, 0, len(res.Candidates))
	var totalSize, safeSize, guardedSize int64
	var locked int
	for _, c := range res.Candidates {
		cands = append(cands, ToCandidateJSON(c))
		totalSize += c.Size
		if c.Locked {
			locked++
			guardedSize += c.Size
		} else if c.Selected {
			safeSize += c.Size
		}
	}
	errList := make([]string, 0, len(res.Errors))
	for _, e := range res.Errors {
		errList = append(errList, e.Path+": "+e.Err.Error())
	}
	return ScanJSON{
		GeneratedAt: generatedAt.UTC().Format(time.RFC3339),
		Note:        "read-only scan; nothing was modified or deleted",
		Totals: TotalsJSON{
			Candidates:   len(cands),
			TotalSize:    totalSize,
			SelectedSize: safeSize,
			GuardedSize:  guardedSize,
			Locked:       locked,
			ReadErrors:   len(res.Errors),
		},
		Candidates: cands,
		Errors:     errList,
	}
}

// SplitCSV splits a comma- or whitespace-separated agent-id list, dropping
// empty entries. It preserves the CLI's original semantics (both ',' and space
// delimit) so agent ids — which never contain spaces — are unaffected. An
// empty input yields nil (meaning "all agents"), which is what both frontends
// pass for the default.
func SplitCSV(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	if len(fields) == 0 {
		return nil
	}
	return fields
}
