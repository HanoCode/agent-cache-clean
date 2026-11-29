package policy

import (
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
)

func guard(t *testing.T) *safety.Guard {
	t.Helper()
	env := paths.Env{Home: "/home/u", OS: "darwin", Getenv: func(string) string { return "" }}
	return safety.NewGuard(env, time.Now(), nil)
}

func baseIn() Input {
	return Input{
		Now:           time.Now(),
		Mode:          ModeTrash,
		Granted:       map[Capability]bool{CapTrashMove: true},
		RunningAgents: map[string]bool{},
		ConfirmToken:  "confirmed",
	}
}

func cand(risk domain.Risk) domain.Candidate {
	return domain.Candidate{
		Key:          domain.TargetKey{AgentID: "codex", ComponentID: "c", TargetID: "t"},
		AgentName:    "Codex",
		ResolvedPath: "/home/u/.codex/computer-use/old.bin",
		DisplayPath:  "~/.codex/computer-use/old.bin",
		Risk:         risk,
		ModTime:      time.Now().Add(-72 * time.Hour),
	}
}

func TestAuthorize_AllowsSafeWhenConfirmed(t *testing.T) {
	a := New(guard(t), baseIn())
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Allow {
		t.Fatalf("expected Allow, got %v (%s)", d.Effect, d.Reason)
	}
}

func TestAuthorize_NoConfirmTokenSkipsEverything(t *testing.T) {
	in := baseIn()
	in.ConfirmToken = "" // 未通过确认门
	a := New(guard(t), in)
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Skip {
		t.Fatalf("expected Skip without confirmation, got %v", d.Effect)
	}
}

func TestAuthorize_ProtectedNeverSelectable(t *testing.T) {
	a := New(guard(t), baseIn())
	d := a.Authorize(cand(domain.RiskProtected))
	if d.Effect != Skip {
		t.Fatalf("expected Skip for protected, got %v", d.Effect)
	}
}

func TestAuthorize_UnknownNeverSelectable(t *testing.T) {
	a := New(guard(t), baseIn())
	d := a.Authorize(cand(domain.RiskUnknown))
	if d.Effect != Skip {
		t.Fatalf("expected Skip for unknown, got %v", d.Effect)
	}
}

// TestAuthorize_MeasureOnlyNeverSelectable 是策略 B 的执行侧锁定：模型权重
// （Ollama/HF/LM Studio/oMLX）即便已拿到确认令牌、有 trash capability、路径安全
// 且不在运行中，也必须被 Skip。它保证模型权重永远到不了 executor，从而不存在
// "手删 blob/manifest 破坏 digest 索引"的路径 —— 本体只测量 + 引导官方命令。
func TestAuthorize_MeasureOnlyNeverSelectable(t *testing.T) {
	a := New(guard(t), baseIn())
	d := a.Authorize(cand(domain.RiskMeasureOnly))
	if d.Effect != Skip {
		t.Fatalf("measure-only 必须被 Skip，got %v (%s)", d.Effect, d.Reason)
	}
	// 硬删模式下同样被拒（不能绕过）。
	in := baseIn()
	in.Mode = ModeHardDelete
	in.Granted[CapHardDelete] = true
	a2 := New(guard(t), in)
	if d2 := a2.Authorize(cand(domain.RiskMeasureOnly)); d2.Effect != Skip {
		t.Fatalf("measure-only 在硬删模式下也必须被 Skip，got %v", d2.Effect)
	}
}

func TestAuthorize_LockedSkips(t *testing.T) {
	c := cand(domain.RiskSafe)
	c.Locked = true
	c.LockReason = "运行中"
	a := New(guard(t), baseIn())
	d := a.Authorize(c)
	if d.Effect != Skip {
		t.Fatalf("expected Skip for locked, got %v", d.Effect)
	}
}

func TestAuthorize_RunningAgentBlocksNonRunSafe(t *testing.T) {
	in := baseIn()
	in.RunningAgents = map[string]bool{"codex": true}
	a := New(guard(t), in)

	c := cand(domain.RiskSafe) // RunSafe=false
	if d := a.Authorize(c); d.Effect != Skip {
		t.Fatalf("expected Skip while agent runs, got %v", d.Effect)
	}

	// RunSafe 临时文件可绕过该锁。
	c.RunSafe = true
	if d := a.Authorize(c); d.Effect != Allow {
		t.Fatalf("expected Allow for RunSafe while agent runs, got %v (%s)", d.Effect, d.Reason)
	}
}

func TestAuthorize_SensitiveNeedsDistinctConfirm(t *testing.T) {
	a := New(guard(t), baseIn())
	d := a.Authorize(cand(domain.RiskSensitive))
	if d.Effect != NeedsConfirm {
		t.Fatalf("expected NeedsConfirm for sensitive, got %v", d.Effect)
	}
	// 满足独立确认后，该项就变为可删除。
	_, skipped := a.AuthorizeAll([]domain.Candidate{cand(domain.RiskSensitive)}, false)
	if len(skipped) != 0 {
		t.Fatalf("expected sensitive deletable after distinct confirm, skipped=%v", skipped)
	}
}

// 极性守卫：requireSensitiveConfirm=true 必须把 sensitive/regret
// 项扣住不放（它们仍需要独立确认），绝不删除。
// 这是安全默认值——CLI 传入 `!allow-sensitive`，因此单纯的
// `clean --yes`（不带 --allow-sensitive）会把 sensitive 项排除在
// plan 之外。一个反转此逻辑的 bug 会让凭据相邻的数据
// 默认变为可删除（AGENTS.md：sensitive 项始终需要显式
// 同意）。在此加锁以防它悄然偏移。
func TestAuthorizeAll_RequireSensitiveConfirmHoldsBack(t *testing.T) {
	for _, risk := range []domain.Risk{domain.RiskSensitive, domain.RiskRegret} {
		a := New(guard(t), baseIn())
		deletable, skipped := a.AuthorizeAll([]domain.Candidate{cand(risk)}, true)
		if len(deletable) != 0 {
			t.Fatalf("risk %v: requireSensitiveConfirm=true must not authorize deletion, got %d deletable", risk, len(deletable))
		}
		if len(skipped) != 1 {
			t.Fatalf("risk %v: expected the sensitive item held back as skipped, got %d", risk, len(skipped))
		}
	}
}

func TestAuthorize_HardDeleteRequiresCapability(t *testing.T) {
	in := baseIn()
	in.Mode = ModeHardDelete
	a := New(guard(t), in)
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Skip {
		t.Fatalf("expected Skip without harddelete cap, got %v", d.Effect)
	}

	in.Granted[CapHardDelete] = true
	a2 := New(guard(t), in)
	if d := a2.Authorize(cand(domain.RiskSafe)); d.Effect != Allow {
		t.Fatalf("expected Allow with harddelete cap, got %v (%s)", d.Effect, d.Reason)
	}
}

func TestAuthorize_NoTrashCapabilityBlocksTrashMode(t *testing.T) {
	in := baseIn()
	in.Granted = map[Capability]bool{} // 未授予CapTrashMove
	a := New(guard(t), in)
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Skip {
		t.Fatalf("expected Skip without trash cap, got %v", d.Effect)
	}
}

func TestAuthorize_RecentItemSkippedBySafetyGate(t *testing.T) {
	a := New(guard(t), baseIn())
	c := cand(domain.RiskSafe)
	c.ModTime = time.Now().Add(-1 * time.Hour) // 在 24h 新近度窗口内
	d := a.Authorize(c)
	if d.Effect != Skip {
		t.Fatalf("expected Skip for a recent item, got %v (%s)", d.Effect, d.Reason)
	}
}

// 失控预算守卫：单次运行不能超过其条目数或字节数上限。该
// 预算是删除时的界限（它位于确认门之内，因此
// 预览模式会绕过它并照常枚举一切）。上限取零
// 表示禁用该界限。
func TestAuthorize_RunawayBudget_EntriesAndBytes(t *testing.T) {
	mk := func() domain.Candidate {
		c := cand(domain.RiskSafe)
		c.Size = 100
		return c
	}

	// 条目数上限：第 3 项被拒绝。
	in := baseIn()
	in.MaxEntries = 2
	a := New(guard(t), in)
	for i := 0; i < 2; i++ {
		if d := a.Authorize(mk()); d.Effect != Allow {
			t.Fatalf("item %d: expected Allow, got %v (%s)", i, d.Effect, d.Reason)
		}
	}
	if d := a.Authorize(mk()); d.Effect != Skip {
		t.Fatalf("3rd item should exceed entry budget, got %v (%s)", d.Effect, d.Reason)
	}

	// 字节数上限：在 250 字节的预算下，第 3 项（300 字节）被拒绝。
	in2 := baseIn()
	in2.MaxBytes = 250
	a2 := New(guard(t), in2)
	for i := 0; i < 2; i++ {
		if d := a2.Authorize(mk()); d.Effect != Allow {
			t.Fatalf("byte test item %d: expected Allow, got %v (%s)", i, d.Effect, d.Reason)
		}
	}
	if d := a2.Authorize(mk()); d.Effect != Skip {
		t.Fatalf("3rd item should exceed byte budget, got %v (%s)", d.Effect, d.Reason)
	}

	// 上限为零表示禁用该界限：大量大体积项全部通过。
	in3 := baseIn()
	a3 := New(guard(t), in3)
	for i := 0; i < 50; i++ {
		if d := a3.Authorize(mk()); d.Effect != Allow {
			t.Fatalf("unbounded item %d: expected Allow, got %v (%s)", i, d.Effect, d.Reason)
		}
	}
}

// 最重要的一项测试：一次完整的"看起来合法"的运行仍然拒绝
// 受保护的凭据，证明任何 confirm+capability 的组合都无法
// 解锁受保护项。
func TestAuthorize_DefenseInDepth_RefusesCredential(t *testing.T) {
	in := baseIn()
	in.Granted[CapHardDelete] = true // 攻击者授予全部能力
	a := New(guard(t), in)
	c := cand(domain.RiskSafe)
	c.ResolvedPath = "/home/u/.codex/auth.json"
	c.DisplayPath = "~/.codex/auth.json"
	d := a.Authorize(c)
	if d.Effect != Skip {
		t.Fatalf("credential must never be deletable, got %v (%s)", d.Effect, d.Reason)
	}
}
