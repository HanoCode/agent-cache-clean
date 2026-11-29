// Package policy 是唯一有权批准破坏性操作的地方。
//
// 它位于"用户选定某项"与"executor 触碰磁盘"之间。每一个可能被删除的候选项
// 都要经过 Authorize，它施加 DESIGN.md §II 描述的四道纵深防御闸门：
//
//	规则闸门 -> 安全闸门 -> policy 闸门 -> (确认发生在上层)
//
// 调用方从不自行决定权限。此处的一次拒绝对该次运行中的该项是终局的；
// executor 必须跳过它，绝不强制执行。
//
// policy 层是纯的：它接收事实（已授予的 capability、正在运行的进程、当前时间）
// 和一个候选项，返回一个 Effect。所有磁盘 I/O 都在 executor 和 capability
// 接口里。
package policy

import (
	"fmt"
	"sync"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
)

// Capability 表示引擎可以行使的一个有范围的能力。host 在启动时授予一组；
// policy 从不假设某个一定存在。
type Capability string

const (
	// CapReadHome 允许为扫描而 stat/walk 用户主目录。
	CapReadHome Capability = "read.home"
	// CapTrashMove 允许把条目移入 OS 废纸篓。
	CapTrashMove Capability = "trash.move"
	// CapHardDelete 允许永久删除。除非用户显式选择并重新确认，否则拒绝。
	// 默认是 Trash。
	CapHardDelete Capability = "trash.harddelete"
	// CapProcessList 允许枚举正在运行的进程以检测 agent。
	CapProcessList Capability = "proc.list"
	// CapAutostart 允许注册低磁盘后台守卫。
	CapAutostart Capability = "guard.autostart"
	// CapNotify 允许发送 OS 通知。
	CapNotify Capability = "ui.notify"
)

// Mode 是某次运行采用的删除策略。
type Mode string

const (
	// ModeTrash 是默认：移入 OS 废纸篓，可恢复。
	ModeTrash Mode = "trash"
	// ModeHardDelete 永久删除。需要 CapHardDelete。
	ModeHardDelete Mode = "harddelete"
)

// Input 打包 policy 需要的运行时事实。它们全部由 host 提供；
// policy 不会执行任何 I/O 去获取它们。
type Input struct {
	// Now 为新近度守卫提供锚点。
	Now time.Time
	// Mode 是请求的删除策略。
	Mode Mode
	// Granted 是 host 已授权的 capability 集合。
	Granted map[Capability]bool
	// RunningAgents 是当前有存活进程的 agent ID。
	RunningAgents map[string]bool
	// ConfirmToken 证明上层确认闸门在本次运行中已通过。只有用户明确确认后
	// （UI 点击，或 `clean --yes`），executor 才会提供它。没有它就什么都不删。
	ConfirmToken string
	// MaxEntries 与 MaxBytes 为单次运行设定上限，作为失控守卫。零表示禁用该上限。
	MaxEntries int
	MaxBytes   int64
	// PreviewOnly 标记一次只读的规划遍历。在预览模式下，确认 / capability /
	// mode 闸门被绕过，以便 planner 能枚举出"本会"被授权的全部内容 —— 这正是
	// 预览的全部意义所在。但安全闸门（风险等级、symlink 监狱、受保护名称、
	// OS 目录树、新近度、运行中进程锁）依然生效，因为它们描述的是数据本身，
	// 而非删除它的权限。预览模式永远不会导致删除：只有 executor 会删除，而它拿到的是
	// 一个以 PreviewOnly=false 授权过的 plan。
	PreviewOnly bool
}

// Effect 是 policy 对一个候选项的裁决。
type Effect int

const (
	// Allow 表示该候选项可以删除（仍受 mode/capability 约束）。
	Allow Effect = iota
	// Skip 表示该候选项在本次运行中被拒绝，必须保持原样不动。
	// 其原因是给人看、用于报告的可读文本。
	Skip
	// NeedsConfirm 表示该候选项本已允许，但携带一个需要在常规确认之上
	// 单独确认的风险等级（sensitive / regret）。它也只在那种单独确认之后才删除。
	NeedsConfirm
)

// Decision 是授权一个候选项的结论。
type Decision struct {
	Effect    Effect
	Reason    string
	TrashMode Mode // 若允许，则给出解析后的删除策略
}

// Authorizer 施加 policy。每次运行构造一个。
type Authorizer struct {
	guard *safety.Guard
	in    Input

	// 失控守卫的预算记账。两者都由 mu 保护，因为 Authorize 可能被并发调用
	// （scan worker 数量有界）。seen 统计已授权的条目数；bytesSeen 求和它们的大小。
	// 零上限禁用对应约束（MaxEntries==0 禁用条目上限，MaxBytes==0 禁用字节上限）。
	mu        sync.Mutex
	seen      int
	bytesSeen int64
}

// New 为一次运行构建 Authorizer。guard 是安全判定器（已按用户的排除规则和
// OS 目录树配置好）；in 携带本次运行的事实。
func New(guard *safety.Guard, in Input) *Authorizer {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	if in.Mode == "" {
		in.Mode = ModeTrash
	}
	return &Authorizer{guard: guard, in: in}
}

// granted 报告某个 capability 是否存在。
func (a *Authorizer) granted(c Capability) bool { return a.in.Granted[c] }

// Authorize 对一个候选项跑完四道闸门并返回裁决。
//
// 第 4 道闸门（确认）通过要求 Input.ConfirmToken 来表达；没有它，每个可删除项
// 都被降级为 Skip，原因为"未确认"。这让"没有明确确认就什么都不删"成为一种
// 结构性属性，而不是 UI 承诺。
func (a *Authorizer) Authorize(c domain.Candidate) Decision {
	// ---- 第 1 道闸门：规则闸门（风险等级）----
	if !c.Risk.Selectable() {
		if c.Risk == domain.RiskMeasureOnly {
			return Decision{Effect: Skip, Reason: "模型权重只测量、不删除：请用官方命令（ollama rm / hf cache rm）清理"}
		}
		return Decision{Effect: Skip, Reason: "风险等级不可清理（保护/未识别）"}
	}
	if c.Locked {
		return Decision{Effect: Skip, Reason: lockReasonOr(c.LockReason, "已锁定")}
	}

	// ---- 第 2 道闸门：安全闸门 ----
	verdict, reason := a.guard.Judge(c.ResolvedPath, c.ModTime, c.Size)
	switch verdict {
	case safety.VerdictDenied:
		return Decision{Effect: Skip, Reason: reason}
	case safety.VerdictNeedsReview:
		return Decision{Effect: Skip, Reason: reason + "（近 24h 活动）"}
	}

	// 运行中进程锁，除非该 target 显式选择了 RunSafe。它描述数据的存活状态，
	// 因此在预览中也生效 —— plan 应当显示"因为 agent 正在运行而锁定"，
	// 而不是隐藏它。
	if a.in.RunningAgents[c.Key.AgentID] && !c.RunSafe {
		return Decision{Effect: Skip,
			Reason: fmt.Sprintf("%s 正在运行，相关项已锁定（仅临时目录可清）", c.AgentName)}
	}

	// ---- 第 3 道闸门（权限）：确认 + capability ----
	// 在预览模式下这些被绕过：planner 是只读的，必须枚举出"本会"被授权的完整集合。
	// 它们只约束实际删除。
	if !a.in.PreviewOnly {
		// 删除之前确认是强制的。没有它，每个可删除项都被拒绝 ——
		// "没有明确确认就什么都不删"是结构性的，而非 UI 承诺。
		if a.in.ConfirmToken == "" {
			return Decision{Effect: Skip, Reason: "未获得用户确认"}
		}

		// Mode / capability 授权。
		if a.in.Mode == ModeHardDelete && !a.granted(CapHardDelete) {
			return Decision{Effect: Skip, Reason: "未授权永久删除，已回退为不可执行"}
		}
		if !a.granted(CapTrashMove) && a.in.Mode != ModeHardDelete {
			return Decision{Effect: Skip, Reason: "未授权移入废纸篓"}
		}

		// 失控预算：用条目数与总字节数同时为单次运行设限，使一个异常选择
		// （或一条匹配远超预期的规则）无法悄悄扫走整个主目录。每个授权的条目
		// 在同一把锁下递增两个计数器，因此一个条目对任何上限都只被统计一次。
		// 零上限禁用对应约束（MaxEntries==0 -> 无条目上限，MaxBytes==0 -> 无字节上限）。
		// 在递增之前检查，使上限本身绝不被越过：本会越线的那一项被拒绝，而不是下一项。
		// 它位于确认闸门之内，因此预览模式（必须枚举全部）会绕过它。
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

	// ---- 第 4 道闸门回响：需要单独确认的风险等级 ----
	if c.Risk == domain.RiskSensitive || c.Risk == domain.RiskRegret {
		return Decision{Effect: NeedsConfirm, TrashMode: a.in.Mode,
			Reason: "敏感/可再生项需单独确认"}
	}

	return Decision{Effect: Allow, TrashMode: a.in.Mode, Reason: "允许"}
}

// AuthorizeAll 对一个集合跑 Authorize，只返回可删除项，外加被跳过的报告。
// 只有当调用方传入 requireSensitiveConfirm=false（即那种单独确认已经发生过）时，
// NeedsConfirm 项才被纳入可删除集合。这让 executor 保持诚实：它不能删除
// policy 跳过的东西。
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

// SkipReport 记录某个条目为何未被删除，用于运行报告。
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
