package cli

// plan / clean / history — the destructive half of the CLI (M1).
//
// Safety contract (AGENTS.md, DESIGN.md §II):
//   - `plan` is strictly read-only. It freezes what WOULD be deleted and prints
//     it; nothing is touched. It is the preview an AI agent or a human reviews
//     before any destructive step.
//   - `clean` requires an explicit `--yes`. Without it the command is a dry
//     preview identical to `plan`. The confirmation token is only minted when
//     --yes is present, so the policy layer structurally refuses to authorize
//     without human confirmation — the CLI cannot delete by accident.
//   - Every clean is recorded in the history store so it can be undone.
//   - When the trash backend is unavailable, clean refuses rather than falling
//     back to a hard delete.

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/clean"
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/history"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plan"
	"github.com/HanoCode/agent-cache-clean/internal/plugin"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
	"github.com/HanoCode/agent-cache-clean/internal/proc"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
	"github.com/HanoCode/agent-cache-clean/internal/scan"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

// safetyGuard builds the safety oracle from the run's environment. It carries
// no user exclusion rules yet (M2 adds a settings-driven list); it still
// enforces protected names/extensions, OS protected trees, and the recency
// guard, which is what stops the destructive half from touching credentials.
func safetyGuard(env paths.Env) *safety.Guard {
	return safety.NewGuard(env, time.Now(), nil)
}

// scanAndAuthorize is the shared pipeline for plan and clean: scan read-only,
// then authorize the candidates through the policy layer.
//
// runningAgents is obtained from proc.Procs so policy can lock non-RunSafe
// targets of any currently-running agent. When proc enumeration fails we
// treat the result as "unknown" and refuse rather than risk a race (see
// AGENTS.md prime directive).
func scanAndAuthorize(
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
	runningAgents := queryRunningAgents(ctx, reg)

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
	auth := policy.New(safetyGuard(env), in)
	return res.Candidates, auth, nil
}

// queryRunningAgents calls proc.New().Running for every registered agent's
// prefixes and returns the set of agent IDs that have a live process.
// On error, it logs to stderr and returns an empty map (which makes policy
// refuse all non-RunSafe data — the safe conservative choice).
func queryRunningAgents(ctx context.Context, reg *registry.Registry) map[string]bool {
	out := map[string]bool{}
	p := proc.New()
	for _, a := range reg.All() {
		if len(a.RunningProcessPrefixes) == 0 {
			continue
		}
		results, err := p.Running(ctx, a.RunningProcessPrefixes)
		if err != nil {
			// Enumeration failed: treat agent as unknown (block non-RunSafe).
			// We do not mark it "running" here because that would be false,
			// but the caller relies on the absence of the key meaning "not
			// detected" rather than "not running". Log the problem.
			fmt.Fprintf(os.Stderr, "sensesearch: proc detection failed for %s: %v (非 RunSafe 项将被锁定)\n", a.ID, err)
			out[a.ID] = true // conservative: treat as running so policy blocks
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

// cmdPlan previews what would be deleted. Read-only; no --yes required.
func cmdPlan(args []string) int {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agentList := fs.String("agent", "", "comma-separated agent ids (default: all detected)")
	workers := fs.Int("workers", 8, "parallel scan workers")
	allowSensitive := fs.Bool("allow-sensitive", false, "include sensitive/regret items (still needs clean --yes)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	env := paths.OS()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// confirmToken is intentionally empty and preview=true: plan NEVER
	// authorizes deletion, but must still enumerate the full candidate set.
	cands, auth, err := scanAndAuthorize(ctx, env, splitCSV(*agentList), *workers, "", policy.ModeTrash, *allowSensitive, true, 0, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: plan failed: %v\n", err)
		return 4
	}
	pl := plan.New(auth)
	out, err := pl.Build(ctx, cands, *allowSensitive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: plan build failed: %v\n", err)
		return 4
	}

	doc := map[string]any{
		"note":       "read-only plan; nothing was modified",
		"createdAt":  out.Plan.CreatedAt.UTC().Format(time.RFC3339),
		"entries":    len(out.Plan.Entries),
		"totalSize":  out.Plan.TotalSize,
		"totalFiles": out.Plan.TotalFiles,
		"paths":      planPaths(out.Plan),
		"skipped":    skipPaths(out.Skipped),
	}
	return emit(doc)
}

// cmdClean executes a plan: verify identity, move to trash, record history.
// REQUIRES --yes; without it the command is a dry preview (no deletion).
func cmdClean(args []string) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agentList := fs.String("agent", "", "comma-separated agent ids (default: all detected)")
	yes := fs.Bool("yes", false, "REQUIRED to actually delete; without it this is a dry preview")
	hardDelete := fs.Bool("hard", false, "permanently delete instead of moving to trash (DANGEROUS, opt-in)")
	workers := fs.Int("workers", 8, "parallel scan workers")
	allowSensitive := fs.Bool("allow-sensitive", false, "include sensitive/regret items")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	env := paths.OS()
	mode := policy.ModeTrash
	if *hardDelete {
		mode = policy.ModeHardDelete
	}

	// Confirmation token exists only with --yes. This is the structural
	// guarantee that the CLI cannot delete without explicit human consent.
	confirmToken := ""
	if *yes {
		confirmToken = "cli-confirmed"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// preview=false: a real (or dry-run) clean goes through the full permission
	// gates — without --yes the confirmation token is empty and policy refuses.
	cands, auth, err := scanAndAuthorize(ctx, env, splitCSV(*agentList), *workers, confirmToken, mode, *allowSensitive, false, 0, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: clean scan failed: %v\n", err)
		return 4
	}
	pl := plan.New(auth)
	out, err := pl.Build(ctx, cands, *allowSensitive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: clean plan failed: %v\n", err)
		return 4
	}

	if !*yes {
		// Dry preview: identical to plan, but says so explicitly.
		return emit(map[string]any{
			"dryRun":    true,
			"note":      "dry-run: pass --yes to actually move to trash",
			"wouldMove": len(out.Plan.Entries),
			"totalSize": out.Plan.TotalSize,
			"paths":     planPaths(out.Plan),
			"skipped":   skipPaths(out.Skipped),
		})
	}

	// Resolve the trash backend and refuse if unavailable (no hard-delete
	// fallback — DESIGN.md §II).
	bin := trash.New()
	if !bin.Available() {
		fmt.Fprintf(os.Stderr, "sensesearch: trash backend %q unavailable on this platform; refusing to delete\n", bin.Name())
		return 5
	}

	ex := clean.New(bin)
	rep, err := ex.Run(ctx, out.Plan)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: clean failed: %v\n", err)
		return 5
	}

	// Record for undo. History failures are non-fatal (the deletion already
	// happened); we surface them on stderr.
	store, herr := history.Open(history.DefaultDir(env))
	if herr != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: warning: could not open history: %v\n", herr)
	} else if aerr := store.Append(rep.Record); aerr != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: warning: could not record history: %v\n", aerr)
	}

	return emit(map[string]any{
		"dryRun":    false,
		"moved":     rep.Record.MovedCount,
		"failed":    rep.Record.FailedCount,
		"reclaimed": rep.Record.Reclaimed,
		"recordId":  rep.Record.ID,
		"trash":     rep.Record.TrashName,
		"skipped":   len(rep.Skipped),
		"note":      "moved to trash; reversible via `sensesearch history --undo`",
	})
}

// cmdHistory lists past cleanups (and reports reversibility).
func cmdHistory(args []string) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	env := paths.OS()
	store, err := history.Open(history.DefaultDir(env))
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: history open failed: %v\n", err)
		return 4
	}
	recs, err := store.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: history read failed: %v\n", err)
		return 4
	}
	now := time.Now()
	type recJSON struct {
		ID           string `json:"id"`
		At           string `json:"at"`
		Moved        int    `json:"moved"`
		Failed       int    `json:"failed"`
		Reclaimed    int64  `json:"reclaimed"`
		Reversible   bool   `json:"reversible"`
		ReversibleAt string `json:"reversibleUntil"`
	}
	out := make([]recJSON, 0, len(recs))
	for _, r := range recs {
		at := ""
		if !r.At.IsZero() {
			at = r.At.UTC().Format(time.RFC3339)
		}
		until := ""
		if !r.ReversibleUntil.IsZero() {
			until = r.ReversibleUntil.UTC().Format(time.RFC3339)
		}
		out = append(out, recJSON{
			ID: r.ID, At: at, Moved: r.MovedCount, Failed: r.FailedCount,
			Reclaimed: r.Reclaimed, Reversible: history.Reversible(r, now),
			ReversibleAt: until,
		})
	}
	return emit(map[string]any{"records": out, "count": len(out)})
}

// ---- small helpers --------------------------------------------------------

func planPaths(p *domain.CleanupPlan) []string {
	out := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		out = append(out, e.Path)
	}
	return out
}

func skipPaths(skipped []policy.SkipReport) []map[string]string {
	out := make([]map[string]string, 0, len(skipped))
	for _, s := range skipped {
		out = append(out, map[string]string{"path": s.Candidate.DisplayPath, "reason": s.Reason})
	}
	return out
}
