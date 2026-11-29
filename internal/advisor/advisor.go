// Package advisor provides optional AI-assisted classification of scan candidates.
//
// It NEVER deletes anything. It only reads candidate metadata and returns
// structured advice (keep/delete/review + reason). The caller decides whether
// to surface the advice to the user; the clean pipeline remains the sole
// deletion authority and is unaffected by advisor output.
package advisor

import (
	"context"
	"fmt"
	"sort"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// Severity is the advisor's coarse classification bucket.
type Severity string

const (
	SeveritySafe      Severity = "safe"
	SeverityRisky     Severity = "risky"
	SeverityProtected Severity = "protected"
	SeverityUnknown   Severity = "unknown"
)

// SuggestedAction is what the advisor recommends. It is advisory only.
type SuggestedAction string

const (
	ActionKeep   SuggestedAction = "keep"
	ActionDelete SuggestedAction = "delete"
	ActionReview SuggestedAction = "review"
)

// Advice is the advisor's output for one candidate.
type Advice struct {
	Candidate       domain.Candidate `json:"candidate"`
	Reason          string           `json:"reason"`
	Severity        Severity         `json:"severity"`
	SuggestedAction SuggestedAction  `json:"suggestedAction"`
}

// AdviceReport is the full report for a batch of candidates.
type AdviceReport struct {
	Advice  []Advice       `json:"advice"`
	Summary map[string]int `json:"summary"`
}

// LLMFunc optionally enriches a heuristic classification with model reasoning.
// It must be read-only: no filesystem mutation, no deletion.
type LLMFunc func(context.Context, CandidateInput) (string, error)

// CandidateInput is the read-only view passed to an LLM enricher.
type CandidateInput struct {
	Candidate    domain.Candidate
	ExistingRisk domain.Risk
	Size         int64
	DisplayPath  string
}

// Advisor examines candidates and returns classification suggestions.
type Advisor struct {
	// LLM is an optional read-only enricher. Nil means heuristic-only.
	LLM LLMFunc
}

// Review produces advice for each candidate. It never mutates candidates
// and never touches the filesystem.
func (a *Advisor) Review(ctx context.Context, cands []domain.Candidate) (*AdviceReport, error) {
	report := &AdviceReport{
		Advice:  make([]Advice, 0, len(cands)),
		Summary: make(map[string]int),
	}
	for _, c := range cands {
		ad, err := a.adviseOne(ctx, c)
		if err != nil {
			return nil, fmt.Errorf("advise %s: %w", c.DisplayPath, err)
		}
		report.Advice = append(report.Advice, ad)
		report.Summary[string(ad.Severity)]++
	}
	sort.SliceStable(report.Advice, func(i, j int) bool {
		return severityRank(report.Advice[i].Severity) < severityRank(report.Advice[j].Severity)
	})
	return report, nil
}

func (a *Advisor) adviseOne(ctx context.Context, c domain.Candidate) (Advice, error) {
	reason, severity, action := heuristicAdvice(c)

	if a != nil && a.LLM != nil {
		llmReason, err := a.LLM(ctx, CandidateInput{
			Candidate:    c,
			ExistingRisk: c.Risk,
			Size:         c.Size,
			DisplayPath:  c.DisplayPath,
		})
		if err == nil && llmReason != "" {
			reason = llmReason
		}
		// LLM errors are non-fatal: fall back to heuristic.
	}

	return Advice{
		Candidate:       c,
		Reason:          reason,
		Severity:        severity,
		SuggestedAction: action,
	}, nil
}

func heuristicAdvice(c domain.Candidate) (string, Severity, SuggestedAction) {
	if c.Locked {
		return "文件被锁定或受运行进程守卫保护", SeverityProtected, ActionKeep
	}

	switch c.Risk {
	case domain.RiskProtected, domain.RiskUnknown:
		return "受保护或未识别，默认保留", SeverityProtected, ActionKeep
	case domain.RiskMeasureOnly:
		return "模型权重只测量、不删除：请用官方命令（如 ollama rm / hf cache rm）自行清理", SeverityProtected, ActionKeep
	case domain.RiskSensitive:
		if c.Risk.Selectable() {
			return "敏感数据，需人工确认后才可清理", SeverityRisky, ActionReview
		}
		return "敏感数据，默认保留", SeverityProtected, ActionKeep
	}

	// Selectable, non-sensitive tiers: safe/regret/confirm.
	if c.Size > 500<<20 {
		return fmt.Sprintf("大文件（%s），建议人工确认", humanSize(c.Size)), SeverityRisky, ActionReview
	}
	if c.Risk.Selectable() {
		return "可按策略清理", SeveritySafe, ActionDelete
	}
	return "未识别，默认保留", SeverityUnknown, ActionKeep
}

func severityRank(s Severity) int {
	switch s {
	case SeveritySafe:
		return 0
	case SeverityRisky:
		return 1
	case SeverityProtected:
		return 2
	case SeverityUnknown:
		return 3
	default:
		return 4
	}
}

func humanSize(n int64) string {
	if n < 0 {
		return "0 B"
	}
	u := uint64(n)
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case u >= gib:
		return fmt.Sprintf("%.1f GiB", float64(u)/float64(gib))
	case u >= mib:
		return fmt.Sprintf("%.1f MiB", float64(u)/float64(mib))
	case u >= kib:
		return fmt.Sprintf("%.1f KiB", float64(u)/float64(kib))
	default:
		return fmt.Sprintf("%d B", u)
	}
}
