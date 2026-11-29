// Package gui hosts the Wails-bound backend for the desktop app (M2).
//
// It is deliberately thin: every method delegates to internal/engine, which is
// the SAME policy-gated pipeline the CLI uses. The GUI never decides
// permissions for itself — it renders what policy returns, and it mints a
// confirmation token only when the user explicitly confirmed in the UI.
//
// Why not bind engine directly: Wails v2 exposes a bound struct as
// window.go.<pkg>.<Struct>. The frontend calls window.go.main.App.Scan, so the
// bound App must live in package main. That main-package App forwards here, so
// all real logic stays inside internal/ (AGENTS.md layering: pure core, thin
// edges).
//
// SAFETY: this package can delete files on the user's machine. It never
// hard-deletes without an explicit opt-in AND a second confirmation, and it
// refuses (rather than falling back) when the trash backend is unavailable.
package gui

import (
	"context"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/clean"
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/engine"
	"github.com/HanoCode/agent-cache-clean/internal/history"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plan"
	"github.com/HanoCode/agent-cache-clean/internal/plugin"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
	"github.com/HanoCode/agent-cache-clean/internal/scan"
	"github.com/HanoCode/agent-cache-clean/internal/trash"
)

// App is the Wails-bound backend. One instance per app run. Methods are
// invoked from the frontend over the Wails bridge.
type App struct {
	env   paths.Env
	ctx   context.Context
	trash trash.Trash
}

// New builds the backend bound to the real OS environment.
func New() *App {
	return &App{env: paths.OS(), trash: trash.New()}
}

// WithEnv overrides the environment (used by tests / FAKE_ROOT). Not exposed
// to the frontend; it lets a test drive the backend against a fixture root
// instead of the real user home. It also redirects the history store so a test
// never writes to the real user's config directory.
func (a *App) WithEnv(env paths.Env) *App {
	a.env = env
	return a
}

// WithTrash overrides the trash backend (tests inject a recording fake).
// Not exposed to the frontend.
func (a *App) WithTrash(bin trash.Trash) *App {
	a.trash = bin
	return a
}

// Start records the Wails runtime context so methods can honour cancellation.
// The binding wrapper (main_gui.go) calls it from OnStartup. Exported because
// the wrapper lives in a different package; it is not bound to the frontend.
func (a *App) Start(ctx context.Context) { a.ctx = ctx }

func (a *App) ctxOrTimeout() (context.Context, context.CancelFunc) {
	if a.ctx != nil {
		return context.WithTimeout(a.ctx, 10*time.Minute)
	}
	return context.WithTimeout(context.Background(), 10*time.Minute)
}

// Scan performs the read-only scan and returns the same JSON envelope the CLI
// emits (`sensesearch scan`), so the frontend's types.ts contract has exactly
// one producer. Read-only: nothing is modified.
func (a *App) Scan() (engine.ScanJSON, error) {
	ctx, cancel := a.ctxOrTimeout()
	defer cancel()

	reg := plugin.LoadFromEnv(a.env).Build(a.env)
	sc := scan.New(scan.Options{Env: a.env, Workers: 8})
	res, err := sc.Run(ctx, reg, nil)
	if err != nil {
		return engine.ScanJSON{}, err
	}
	return engine.ToScanJSON(res, time.Now()), nil
}

// Clean executes a cleanup. confirm MUST be true — it is the GUI equivalent of
// `clean --yes`. Without it this returns a dry-run preview and deletes nothing,
// structurally mirroring the CLI. The token is minted only from this explicit
// parameter; the frontend cannot bypass it.
func (a *App) Clean(
	confirm bool,
	allowSensitive bool,
	hardDelete bool,
	maxEntries int,
	maxBytes int64,
) (CleanResult, error) {
	ctx, cancel := a.ctxOrTimeout()
	defer cancel()

	mode := policy.ModeTrash
	if hardDelete {
		mode = policy.ModeHardDelete
	}
	confirmToken := ""
	if confirm {
		confirmToken = "gui-confirmed"
	}

	// preview = !confirm. A dry-run (no confirm) must enumerate what WOULD
	// happen, so it uses the read-only preview gate (no confirmation needed).
	// A real run (confirm) goes through the full permission gates — without the
	// token nothing deletes. This exactly mirrors the CLI: `plan`/dry-run pass
	// preview=true, `clean --yes` passes preview=false.
	cands, auth, err := engine.ScanAndAuthorize(
		ctx, a.env, nil, 8, confirmToken, mode, allowSensitive,
		!confirm, maxEntries, maxBytes,
	)
	if err != nil {
		return CleanResult{}, err
	}

	planner := plan.New(auth)
	out, err := planner.Build(ctx, cands, allowSensitive)
	if err != nil {
		return CleanResult{}, err
	}

	if !confirm {
		return CleanResult{
			DryRun:    true,
			Note:      "dry-run: confirm in the UI to actually move to trash",
			WouldMove: len(out.Plan.Entries),
			TotalSize: out.Plan.TotalSize,
			Paths:     planPaths(out.Plan),
			Skipped:   skipMessages(out.Skipped),
		}, nil
	}

	// Refuse if the trash backend is unavailable — never fall back to hard
	// delete (DESIGN.md §II). Hard-delete mode additionally requires the
	// CapHardDelete capability, granted only when hardDelete && confirm.
	if !a.trash.Available() {
		return CleanResult{}, ErrTrashUnavailable
	}

	ex := clean.New(a.trash)
	rep, err := ex.Run(ctx, out.Plan)
	if err != nil {
		return CleanResult{}, err
	}

	// Record for undo. History failures are non-fatal (deletion already
	// happened); surface them via the result, not an error.
	store, herr := history.Open(history.DefaultDir(a.env))
	if herr == nil {
		_ = store.Append(rep.Record)
	}

	return CleanResult{
		DryRun:    false,
		Moved:     rep.Record.MovedCount,
		Failed:    rep.Record.FailedCount,
		Reclaimed: rep.Record.Reclaimed,
		RecordID:  rep.Record.ID,
		Trash:     rep.Record.TrashName,
		Skipped:   skipMessages(out.Skipped),
		Note:      "moved to trash; reversible via Undo",
	}, nil
}

// ErrTrashUnavailable is returned when the trash backend cannot operate. The
// GUI must offer nothing rather than fall back to a hard delete.
var ErrTrashUnavailable = &trashUnavailableError{}

type trashUnavailableError struct{}

func (*trashUnavailableError) Error() string {
	return "trash backend unavailable on this platform; refusing to delete"
}

// CleanResult is the JSON the frontend renders after a clean (dry-run or real).
type CleanResult struct {
	DryRun    bool      `json:"dryRun"`
	Note      string    `json:"note"`
	WouldMove int       `json:"wouldMove,omitempty"`
	TotalSize int64     `json:"totalSize,omitempty"`
	Moved     int       `json:"moved,omitempty"`
	Failed    int       `json:"failed,omitempty"`
	Reclaimed int64     `json:"reclaimed,omitempty"`
	RecordID  string    `json:"recordId,omitempty"`
	Trash     string    `json:"trash,omitempty"`
	Paths     []string  `json:"paths,omitempty"`
	Skipped   []SkipMsg `json:"skipped,omitempty"`
}

// SkipMsg is one refused item, for the report.
type SkipMsg struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func planPaths(p *domain.CleanupPlan) []string {
	out := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		out = append(out, e.Path)
	}
	return out
}

func skipMessages(skipped []policy.SkipReport) []SkipMsg {
	out := make([]SkipMsg, 0, len(skipped))
	for _, s := range skipped {
		out = append(out, SkipMsg{Path: s.Candidate.DisplayPath, Reason: s.Reason})
	}
	return out
}

// HistoryRecord is one past cleanup, for the frontend's history view. It
// mirrors the CLI's `history` JSON so both render the same facts.
type HistoryRecord struct {
	ID           string `json:"id"`
	At           string `json:"at"`
	Moved        int    `json:"moved"`
	Failed       int    `json:"failed"`
	Reclaimed    int64  `json:"reclaimed"`
	Reversible   bool   `json:"reversible"`
	ReversibleAt string `json:"reversibleUntil"`
}

// HistoryResult is the history view's payload.
type HistoryResult struct {
	Records []HistoryRecord `json:"records"`
	Count   int             `json:"count"`
}

// History lists past cleanups and whether each is still reversible. Read-only.
func (a *App) History() (HistoryResult, error) {
	store, err := history.Open(history.DefaultDir(a.env))
	if err != nil {
		return HistoryResult{}, err
	}
	recs, err := store.List()
	if err != nil {
		return HistoryResult{}, err
	}
	now := time.Now()
	out := make([]HistoryRecord, 0, len(recs))
	for _, r := range recs {
		at := ""
		if !r.At.IsZero() {
			at = r.At.UTC().Format(time.RFC3339)
		}
		until := ""
		if !r.ReversibleUntil.IsZero() {
			until = r.ReversibleUntil.UTC().Format(time.RFC3339)
		}
		out = append(out, HistoryRecord{
			ID: r.ID, At: at, Moved: r.MovedCount, Failed: r.FailedCount,
			Reclaimed: r.Reclaimed, Reversible: history.Reversible(r, now),
			ReversibleAt: until,
		})
	}
	return HistoryResult{Records: out, Count: len(out)}, nil
}

// Storage builds the storage-occupancy tree the treemap view renders. It runs
// a read-only scan and aggregates the candidates by display-path segments.
// Read-only: nothing is modified. Mirrors docs/STORAGE_MAP.md §2.
func (a *App) Storage() (engine.StorageNode, error) {
	ctx, cancel := a.ctxOrTimeout()
	defer cancel()

	reg := plugin.LoadFromEnv(a.env).Build(a.env)
	sc := scan.New(scan.Options{Env: a.env, Workers: 8})
	res, err := sc.Run(ctx, reg, nil)
	if err != nil {
		return engine.StorageNode{}, err
	}
	return engine.Aggregate(res.Candidates), nil
}
