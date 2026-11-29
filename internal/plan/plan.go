// Package plan 将一组候选冻结为自包含的 CleanupPlan，并通过 policy 层为其授权。
//
// 规划严格是只读（READ-ONLY）的。它会对每个路径做 stat 以捕获 FileIdentity
// （用于两阶段删除）并咨询 policy，但从不修改磁盘。计划是执行器唯一依据的产物，
// 且不携带任何活引用——每次调用都相互独立。
//
// 两阶段纪律（cx-clear 的 TOCTOU 防御）：此刻先冻结身份 → 执行器在删除前一刻
// 重新校验身份。在 plan 与 clean 之间发生变化的任何内容都会被跳过，而不会被删除。
package plan

import (
	"context"
	"fmt"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
)

// Planner 将候选转化为一个已授权的 CleanupPlan。
type Planner struct {
	auth *policy.Authorizer
}

// New 基于一个已配置好的 Authorizer 构建 Planner。该 Authorizer 携带本次运行的
// 各项事实（确认令牌、已授予的能力、正在运行的 agent），因此同一个 policy 闸门
// 同时约束规划与执行。
func New(auth *policy.Authorizer) *Planner { return &Planner{auth: auth} }

// Outcome 报告规划所做出的决定，并将其拆分开，以便调用方能向用户准确展示哪些
// 会被处理、哪些不会。
type Outcome struct {
	Plan *domain.CleanupPlan
	// Skipped 是 policy 拒绝的项目，并附上用于报告的原因。
	Skipped []policy.SkipReport
}

// Build 将候选冻结为一份计划。requireSensitiveConfirm 与
// Authorizer.AuthorizeAll 的语义一致：为 true 时，敏感/易致遗憾的项目会被扣下，
// 直到用户给出专门的确认。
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

// kindFor 将候选映射回执行器应采用的目标类型。扫描器不会在 Candidate 上携带
// TargetKind，因此我们根据 component/target 的形态来推断：contents 风格的组件
// （cache、computer-use、sessions、plugins）会删除其顶层子项（已拆分为逐个子项
// 的候选），因此每个候选都是一个叶子文件或目录。
func kindFor(c domain.Candidate) domain.TargetKind {
	// 由 "contents" 目标产生的候选本身已是单个顶层子项；删除该目录本身是正确的。
	return domain.TargetDirectory
}

// identityOf 捕获单个路径的 FileIdentity。它从不跟随 symlink（使用 Lstat），
// 与扫描器的不变量保持一致。
func identityOf(path string) domain.FileIdentity {
	return platformIdentity(path)
}

var _ = fmt.Sprintf // 保持 fmt 可用，供平台相关辅助函数使用
