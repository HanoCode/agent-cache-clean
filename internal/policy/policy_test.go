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
	in.ConfirmToken = "" // confirmation gate not passed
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

	// RunSafe temp escapes the lock.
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
	// With distinct confirmation satisfied, it becomes deletable.
	_, skipped := a.AuthorizeAll([]domain.Candidate{cand(domain.RiskSensitive)}, false)
	if len(skipped) != 0 {
		t.Fatalf("expected sensitive deletable after distinct confirm, skipped=%v", skipped)
	}
}

// The polarity guard: requireSensitiveConfirm=true must HOLD sensitive/regret
// items back (they still need the distinct acknowledgment), never delete them.
// This is the safe default — the CLI passes `!allow-sensitive`, so a plain
// `clean --yes` (without --allow-sensitive) keeps sensitive items out of the
// plan. A bug that inverts this would silently make credentials-adjacent data
// deletable by default (AGENTS.md: sensitive items always need explicit
// consent). Locked here so it can never drift.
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
	in.Granted = map[Capability]bool{} // no CapTrashMove
	a := New(guard(t), in)
	d := a.Authorize(cand(domain.RiskSafe))
	if d.Effect != Skip {
		t.Fatalf("expected Skip without trash cap, got %v", d.Effect)
	}
}

func TestAuthorize_RecentItemSkippedBySafetyGate(t *testing.T) {
	a := New(guard(t), baseIn())
	c := cand(domain.RiskSafe)
	c.ModTime = time.Now().Add(-1 * time.Hour) // within 24h recency
	d := a.Authorize(c)
	if d.Effect != Skip {
		t.Fatalf("expected Skip for a recent item, got %v (%s)", d.Effect, d.Reason)
	}
}

// Runaway-budget guard: a single run cannot exceed its entry or byte cap. The
// budget is a deletion-time bound (it sits inside the confirmation gate, so
// preview mode bypasses it and still enumerates everything). Zero on a cap
// disables that bound.
func TestAuthorize_RunawayBudget_EntriesAndBytes(t *testing.T) {
	mk := func() domain.Candidate {
		c := cand(domain.RiskSafe)
		c.Size = 100
		return c
	}

	// Entry cap: 3rd item refused.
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

	// Byte cap: 3rd item (300 bytes) refused against a 250-byte budget.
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

	// Zero caps disable the bound: many large items all pass.
	in3 := baseIn()
	a3 := New(guard(t), in3)
	for i := 0; i < 50; i++ {
		if d := a3.Authorize(mk()); d.Effect != Allow {
			t.Fatalf("unbounded item %d: expected Allow, got %v (%s)", i, d.Effect, d.Reason)
		}
	}
}

// The single most important test: a full "looks legit" run still refuses a
// protected credential, proving no combination of confirm+capability can
// unlock a protected item.
func TestAuthorize_DefenseInDepth_RefusesCredential(t *testing.T) {
	in := baseIn()
	in.Granted[CapHardDelete] = true // attacker grants everything
	a := New(guard(t), in)
	c := cand(domain.RiskSafe)
	c.ResolvedPath = "/home/u/.codex/auth.json"
	c.DisplayPath = "~/.codex/auth.json"
	d := a.Authorize(c)
	if d.Effect != Skip {
		t.Fatalf("credential must never be deletable, got %v (%s)", d.Effect, d.Reason)
	}
}
