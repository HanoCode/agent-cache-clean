package advisor

import (
	"context"
	"testing"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

func TestReviewHeuristicOnly(t *testing.T) {
	a := &Advisor{}
	cands := []domain.Candidate{
		{DisplayPath: "~/.cache/a", Risk: domain.RiskSafe, Size: 1024},
		{DisplayPath: "~/.cache/big", Risk: domain.RiskRegret, Size: 600 << 20},
		{DisplayPath: "~/.ssh/id_rsa", Risk: domain.RiskProtected, Size: 100},
		{DisplayPath: "~/.config/x", Risk: domain.RiskSensitive, Size: 200},
		{DisplayPath: "~/.unknown", Risk: domain.RiskUnknown, Size: 50},
		{DisplayPath: "~/.locked", Risk: domain.RiskSafe, Size: 10, Locked: true},
	}

	report, err := a.Review(context.Background(), cands)
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	if len(report.Advice) != len(cands) {
		t.Fatalf("advice count = %d, want %d", len(report.Advice), len(cands))
	}
	if report.Summary == nil {
		t.Fatal("summary is nil")
	}

	byPath := map[string]Advice{}
	for _, ad := range report.Advice {
		byPath[ad.Candidate.DisplayPath] = ad
	}

	if got := byPath["~/.cache/a"].SuggestedAction; got != ActionDelete {
		t.Fatalf("safe small file action = %q, want delete", got)
	}
	if got := byPath["~/.cache/big"].SuggestedAction; got != ActionReview {
		t.Fatalf("big regret file action = %q, want review", got)
	}
	if got := byPath["~/.ssh/id_rsa"].SuggestedAction; got != ActionKeep {
		t.Fatalf("protected file action = %q, want keep", got)
	}
	if got := byPath["~/.config/x"].SuggestedAction; got != ActionReview {
		t.Fatalf("sensitive selectable action = %q, want review", got)
	}
	if got := byPath["~/.unknown"].SuggestedAction; got != ActionKeep {
		t.Fatalf("unknown file action = %q, want keep", got)
	}
	if got := byPath["~/.locked"].SuggestedAction; got != ActionKeep {
		t.Fatalf("locked file action = %q, want keep", got)
	}
}

func TestReviewNeverMutatesCandidates(t *testing.T) {
	a := &Advisor{}
	cands := []domain.Candidate{
		{DisplayPath: "~/.cache/a", Risk: domain.RiskSafe, Size: 1024},
	}
	before := cands[0]
	if _, err := a.Review(context.Background(), cands); err != nil {
		t.Fatalf("Review: %v", err)
	}
	if cands[0] != before {
		t.Fatalf("candidate mutated: before=%+v after=%+v", before, cands[0])
	}
}

func TestReviewLLMEnrichmentNonFatal(t *testing.T) {
	a := &Advisor{
		LLM: func(context.Context, CandidateInput) (string, error) {
			return "", context.DeadlineExceeded
		},
	}
	report, err := a.Review(context.Background(), []domain.Candidate{
		{DisplayPath: "~/.cache/a", Risk: domain.RiskSafe, Size: 1},
	})
	if err != nil {
		t.Fatalf("LLM error should be non-fatal: %v", err)
	}
	if len(report.Advice) != 1 {
		t.Fatalf("advice count = %d", len(report.Advice))
	}
	if report.Advice[0].Reason == "" {
		t.Fatal("heuristic reason should remain when LLM fails")
	}
}

func TestReviewLLMOverridesReason(t *testing.T) {
	a := &Advisor{
		LLM: func(_ context.Context, in CandidateInput) (string, error) {
			return "model says: " + in.DisplayPath, nil
		},
	}
	report, err := a.Review(context.Background(), []domain.Candidate{
		{DisplayPath: "~/.cache/a", Risk: domain.RiskSafe, Size: 1},
	})
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	if got := report.Advice[0].Reason; got != "model says: ~/.cache/a" {
		t.Fatalf("reason = %q", got)
	}
}
