package cli

// plan / clean / history —— CLI 的破坏性那一半（M1）。
//
// 安全契约（AGENTS.md、DESIGN.md §II）：
//   - `plan` 严格只读。它冻结“将会被删除”的内容并打印出来；不会触碰任何东西。
//     它是预览，供 AI 代理或人类在任何破坏性步骤之前审阅。
//   - `clean` 需要显式的 `--yes`。没有它时，该命令是一次与 `plan` 完全相同的
//     干跑预览。确认令牌只在存在 --yes 时才会被铸造，因此 policy 层在结构上
//     就拒绝在没有人类确认的情况下授权——CLI 不可能误删。
//   - 每一次 clean 都会记录在 history 存储中，以便之后撤销。
//   - 当废纸篓后端不可用时，clean 会拒绝执行，而不是退回到硬删除。
//
// scan → authorize 流水线位于 internal/engine 中，这样 GUI（M2）就能共享完全
// 相同的、受 policy 把关的路径。本文件只是把 CLI 标志映射到该引擎上，并格式化
// JSON 输出。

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

// cmdPlan 预览将会被删除的内容。只读；不需要 --yes。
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

	// confirmToken 故意留空且 preview=true：plan 绝不授权删除，但仍必须枚举出
	// 完整的候选集。
	cands, auth, err := engine.ScanAndAuthorize(ctx, env, engine.SplitCSV(*agentList), *workers, "", policy.ModeTrash, *allowSensitive, true, 0, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: plan failed: %v\n", err)
		return 4
	}
	pl := plan.New(auth)
	// requireSensitiveConfirm 是 allow-sensitive 的反向：当用户没有传入
	// --allow-sensitive 时，sensitive/regret 条目必须被扣留（需要单独的确认）。
	// 直接把 allowSensitive 原样传进去会颠倒极性——默认情况下 sensitive 条目
	// 就变得可删除了，这违反了 AGENTS.md 中它们始终需要显式同意的规则。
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

// cmdClean 执行一个计划：校验身份、移入废纸篓、记录历史。
// 必须有 --yes；没有它时该命令是一次干跑预览（不删除）。
func cmdClean(args []string) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agentList := fs.String("agent", "", "comma-separated agent ids (default: all detected)")
	yes := fs.Bool("yes", false, "REQUIRED to actually delete; without it this is a dry preview")
	hardDelete := fs.Bool("hard", false, "permanently delete instead of moving to trash (DANGEROUS, opt-in)")
	workers := fs.Int("workers", 8, "parallel scan workers")
	allowSensitive := fs.Bool("allow-sensitive", false, "include sensitive/regret items")
	// 失控边界：对单次运行可删除的量设置硬性上限，这样一条行为异常的规则（或
	// 一次糟糕的选择）就不会清扫掉超出预期的内容。两者默认都是 0 = 无限制；传入
	// 它们可以为这次运行设定边界。它们由 policy 层（而非 executor）强制执行，
	// 因此预览会反映出与真实 clean 完全相同的关卡。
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

	// 确认令牌只在存在 --yes 时才会存在。这就是 CLI 在没有显式人类同意的情况下
	// 无法删除的结构性保证。
	confirmToken := ""
	if *yes {
		confirmToken = "cli-confirmed"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// preview=false：一次真实（或干跑）的 clean 会经过完整的权限关卡——没有
	// --yes 时确认令牌为空，policy 会拒绝。
	cands, auth, err := engine.ScanAndAuthorize(ctx, env, engine.SplitCSV(*agentList), *workers, confirmToken, mode, *allowSensitive, false, *maxEntries, *maxBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: clean scan failed: %v\n", err)
		return 4
	}
	pl := plan.New(auth)
	// 与 cmdPlan 相同的极性修复：requireSensitiveConfirm = !allow-sensitive。
	out, err := pl.Build(ctx, cands, !*allowSensitive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: clean plan failed: %v\n", err)
		return 4
	}

	if !*yes {
		// 干跑预览：与 plan 相同，但明确说明这一点。
		return emit(map[string]any{
			"dryRun":    true,
			"note":      "dry-run: pass --yes to actually move to trash",
			"wouldMove": len(out.Plan.Entries),
			"totalSize": out.Plan.TotalSize,
			"paths":     planPaths(out.Plan),
			"skipped":   skipPaths(out.Skipped),
		})
	}

	// 解析废纸篓后端，如果不可用则拒绝执行（不退回到硬删除——见 DESIGN.md §II）。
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

	// 记录下来以便撤销。history 失败不是致命的（删除已经发生了）；我们把它们
	// 输出到 stderr。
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

// cmdHistory 列出过去的清理记录（并报告可撤销性）。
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

// ---- 小工具函数 --------------------------------------------------------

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
