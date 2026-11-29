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

// PreviewOnly lets the planner enumerate everything that WOULD be authorized
// (it is read-only), even though the confirmation/capability gates are absent.
// This is what makes `plan` a useful preview.
func TestAuthorize_PreviewEnumeratesWithoutConfirmation(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{}, ConfirmToken: "", PreviewOnly: true}
	a := New(guard2(t), in)
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Allow {
		t.Fatalf("preview must enumerate without confirmation, got %v (%s)", d.Effect, d.Reason)
	}
}

// Preview must NOT bypass the safety gates: a protected credential is still
// refused in preview, so the plan cannot even suggest deleting it.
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

// Preview must NOT bypass the running-process lock — a plan should show the
// lock rather than hide it.
func TestAuthorize_PreviewStillHonorsRunningLock(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{"codex": true}, ConfirmToken: "", PreviewOnly: true}
	a := New(guard2(t), in)
	d := a.Authorize(cand(domain.RiskSafe)) // RunSafe=false
	if d.Effect != Skip {
		t.Fatalf("preview must honor running lock, got %v", d.Effect)
	}
}

// The invariant that matters most: even though preview enumerates, only a
// NON-preview run with a confirmation token yields Allow. Without preview,
// the same input refuses.
func TestAuthorize_NonPreviewStillRequiresConfirmation(t *testing.T) {
	in := Input{Now: time.Now(), Mode: ModeTrash, Granted: map[Capability]bool{},
		RunningAgents: map[string]bool{}, ConfirmToken: "", PreviewOnly: false}
	a := New(guard2(t), in)
	if d := a.Authorize(cand(domain.RiskSafe)); d.Effect != Skip {
		t.Fatalf("non-preview without confirmation must Skip, got %v", d.Effect)
	}
}
