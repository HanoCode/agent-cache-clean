package policy

import (
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
)

func guard2(t *testing.T) *safety.Guard {
	t.Helper()
	env := paths.Env{Home: "/home/u", OS: "darwin", Getenv: func(string) string { return "" }}
	return safety.NewGuard(env, time.Now(), nil)
}

// PreviewOnly 让 planner 枚举出所有本会被授权的内容
// （它是只读的），即便确认/能力门并不存在。
// 这正是让 `plan` 成为一个有用预览的关键。
func TestAuthorize_PreviewEnumeratesWithoutConfirmation(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{}, ConfirmToken: "", PreviewOnly: true}
	a := New(guard2(t), in)
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Allow {
		t.Fatalf("preview must enumerate without confirmation, got %v (%s)", d.Effect, d.Reason)
	}
}

// 预览一定不能绕过安全门：受保护凭据在预览中仍然
// 被拒绝，这样 plan 连"建议删除它"都不会。
func TestAuthorize_PreviewStillRefusesProtected(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{}, ConfirmToken: "", PreviewOnly: true}
	a := New(guard2(t), in)
	c := cand(domain.RiskSafe)
	c.ResolvedPath = "/home/u/.codex/auth.json"
	if d := a.Authorize(c); d.Effect != Skip {
		t.Fatalf("preview must refuse protected credential, got %v", d.Effect)
	}
}

// 预览一定不能绕过运行中进程锁——plan 应当展示该锁
// 而不是隐藏它。
func TestAuthorize_PreviewStillHonorsRunningLock(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{"codex": true}, ConfirmToken: "", PreviewOnly: true}
	a := New(guard2(t), in)
	d := a.Authorize(cand(domain.RiskSafe)) // RunSafe=false
	if d.Effect != Skip {
		t.Fatalf("preview must honor running lock, got %v", d.Effect)
	}
}

// 最关键的不变量：即便预览会枚举，也只有一次
// 非预览的运行携带确认令牌才会产生 Allow。在没有预览时，
// 相同输入会拒绝。
func TestAuthorize_NonPreviewStillRequiresConfirmation(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{}, ConfirmToken: "", PreviewOnly: false}
	a := New(guard2(t), in)
	if d := a.Authorize(cand(domain.RiskSafe)); d.Effect != Skip {
		t.Fatalf("non-preview without confirmation must Skip, got %v", d.Effect)
	}
}
