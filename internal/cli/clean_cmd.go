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
//
// The scan → authorize pipeline lives in internal/engine so the GUI (M2)
// shares the exact same policy-gated path. This file only maps CLI flags onto
// that engine and formats the JSON output.

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/clean"
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/engine"
	"github.com/HanoCode/agent-cache-clean/internal/history"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plan"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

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
	cands, auth, err := engine.ScanAndAuthorize(ctx, env, engine.SplitCSV(*agentList), *workers, "", policy.ModeTrash, *allowSensitive, true, 0, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: plan failed: %v\n", err)
		return 4
	}
	pl := plan.New(auth)
	// requireSensitiveConfirm is the INVERSE of allow-sensitive: when the user
	// has NOT passed --allow-sensitive, sensitive/regret items must be held
	// back (require a distinct acknowledgment). Passing allowSensitive straight
	// through inverted the polarity — by default sensitive items were deletable,
	// which violates the AGENTS.md rule that they always need explicit consent.
	out, err := pl.Build(ctx, cands, !*allowSensitive)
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
	// Runaway bounds: hard caps on how much a single run may delete, so a
	// misbehaving rule (or a bad selection) cannot sweep more than intended.
	// Both default to 0 = unbounded; pass them to bound the run. These are
	// enforced by the policy layer (not the executor) so preview reflects the
	// same gates a real clean would hit.
	maxEntries := fs.Int("max-entries", 0, "cap items deleted this run (0 = unlimited)")
	maxBytes := fs.Int64("max-bytes", 0, "cap total bytes deleted this run (0 = unlimited)")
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
	cands, auth, err := engine.ScanAndAuthorize(ctx, env, engine.SplitCSV(*agentList), *workers, confirmToken, mode, *allowSensitive, false, *maxEntries, *maxBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: clean scan failed: %v\n", err)
		return 4
	}
	pl := plan.New(auth)
	// Same polarity fix as cmdPlan: requireSensitiveConfirm = !allow-sensitive.
	out, err := pl.Build(ctx, cands, !*allowSensitive)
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
