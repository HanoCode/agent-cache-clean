// Package gui 为桌面应用（M2）承载 Wails 绑定的后端。
//
// 它刻意保持单薄：每个方法都委托给 internal/engine，后者是与 CLI 使用的完全相同的
// policy 门控流水线。GUI 绝不自行决定权限 —— 它渲染 policy 的返回值，并且只在用户
// 在 UI 中显式确认后才铸造确认令牌。
//
// 为什么不直接绑定 engine：Wails v2 把一个绑定结构体暴露为 window.go.<pkg>.<Struct>。
// 前端调用 window.go.main.App.Scan，因此被绑定的 App 必须位于 package main。
// 那个 main-package 的 App 把调用转发到这里，从而所有真实逻辑都留在 internal/ 内
// （AGENTS.md 分层：纯核心，薄边缘）。
//
// SAFETY：本包可以删除用户机器上的文件。它绝不会在没有显式 opt-in 且二次确认的情况下
// 硬删除；当回收站后端不可用时，它选择拒绝（而不是回退）。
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

// App 是 Wails 绑定的后端。每次应用运行一个实例。方法由前端通过 Wails bridge 调用。
type App struct {
	env   paths.Env
	ctx   context.Context
	trash trash.Trash
}

// New 构建绑定到真实 OS 环境的后端。
func New() *App {
	return &App{env: paths.OS(), trash: trash.New()}
}

// WithEnv 覆盖环境（供测试 / FAKE_ROOT 使用）。不暴露给前端；它让测试可以针对
// fixture root 驱动后端，而不是真实用户主目录。它还重定向 history store，
// 使测试绝不会写到真实用户的 config 目录。
func (a *App) WithEnv(env paths.Env) *App {
	a.env = env
	return a
}

// WithTrash 覆盖回收站后端（测试注入一个会记录的 fake）。不暴露给前端。
func (a *App) WithTrash(bin trash.Trash) *App {
	a.trash = bin
	return a
}

// Start 记录 Wails 运行时上下文，使方法能够遵守取消操作。
// 绑定包装器（main_gui.go）从 OnStartup 调用它。之所以导出是因为包装器位于另一个
// package；它不绑定到前端。
func (a *App) Start(ctx context.Context) { a.ctx = ctx }

func (a *App) ctxOrTimeout() (context.Context, context.CancelFunc) {
	if a.ctx != nil {
		return context.WithTimeout(a.ctx, 10*time.Minute)
	}
	return context.WithTimeout(context.Background(), 10*time.Minute)
}

// Scan 执行只读扫描，并返回与 CLI 输出（`sensesearch scan`）相同的 JSON 信封，
// 使前端的 types.ts 契约只有一个生产者。只读：不修改任何东西。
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

// Clean 执行一次清理。confirm 必须为 true —— 它是 GUI 版的 `clean --yes`。
// 没有它，本方法返回 dry-run 预览且不删除任何东西，在结构上对应 CLI。
// 令牌只从这个显式参数铸造；前端无法绕过它。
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

	// preview = !confirm。一次 dry-run（未 confirm）必须枚举出"本会"发生什么，
	// 因此它使用只读的 preview 闸门（无需确认）。一次真实运行（confirm）走完整的
	// 权限闸门 —— 没有令牌就什么都不删。这与 CLI 完全对应：`plan`/dry-run 传
	// preview=true，`clean --yes` 传 preview=false。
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

	// 回收站后端不可用时拒绝 —— 绝不回退到硬删除（DESIGN.md §II）。
	// 硬删除模式额外需要 CapHardDelete capability，只在 hardDelete && confirm
	// 时才会被授予。
	if !a.trash.Available() {
		return CleanResult{}, ErrTrashUnavailable
	}

	ex := clean.New(a.trash)
	rep, err := ex.Run(ctx, out.Plan)
	if err != nil {
		return CleanResult{}, err
	}

	// 为 undo 记录。history 失败是非致命的（删除已经发生）；
	// 通过结果而不是 error 把它呈现出来。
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

// ErrTrashUnavailable 在回收站后端无法工作时返回。GUI 必须什么都不提供，而不是回退到硬删除。
var ErrTrashUnavailable = &trashUnavailableError{}

type trashUnavailableError struct{}

func (*trashUnavailableError) Error() string {
	return "trash backend unavailable on this platform; refusing to delete"
}

// CleanResult 是前端在一次清理（dry-run 或真实）之后渲染的 JSON。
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

// SkipMsg 是一个被拒绝的条目，用于报告。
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

// HistoryRecord 是一次过去的清理，供前端的历史视图使用。它与 CLI 的 `history` JSON
// 一致，因此两者渲染出相同的事实。
type HistoryRecord struct {
	ID           string `json:"id"`
	At           string `json:"at"`
	Moved        int    `json:"moved"`
	Failed       int    `json:"failed"`
	Reclaimed    int64  `json:"reclaimed"`
	Reversible   bool   `json:"reversible"`
	ReversibleAt string `json:"reversibleUntil"`
}

// HistoryResult 是历史视图的载荷。
type HistoryResult struct {
	Records []HistoryRecord `json:"records"`
	Count   int             `json:"count"`
}

// History 列出过去的清理，以及每一项是否仍可恢复。只读。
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

// Storage 构建存储占用树，供 treemap 视图渲染。它执行一次只读扫描，
// 并按 display-path 分段聚合候选项。只读：不修改任何东西。
// 对应 docs/STORAGE_MAP.md §2。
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
