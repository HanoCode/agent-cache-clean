package engine

import (
	"testing"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

func storageCand(display, resolved string, size int64, files int, risk domain.Risk, locked bool) domain.Candidate {
	return domain.Candidate{
		Key:          domain.TargetKey{AgentID: "codex", ComponentID: "c", TargetID: "t"},
		AgentName:    "Codex",
		DisplayPath:  display,
		ResolvedPath: resolved,
		Risk:         risk,
		Size:         size,
		Files:        files,
		Locked:       locked,
		Kind:         domain.KindTemp,
	}
}

// Aggregate 按 display-path 分段嵌套，并把大小向父级滚动累加。
func TestAggregate_NestsAndRollsUp(t *testing.T) {
	root := Aggregate([]domain.Candidate{
		storageCand("~/.codex/computer-use/a.bin", "/home/u/.codex/computer-use/a.bin", 100, 1, domain.RiskSafe, false),
		storageCand("~/.codex/plugins/x", "/home/u/.codex/plugins/x", 50, 2, domain.RiskConfirm, false),
		storageCand("~/.npm/_npx/y", "/home/u/.npm/_npx/y", 25, 1, domain.RiskSafe, false),
	})

	if root.Size != 175 {
		t.Fatalf("root size = %d, want 175", root.Size)
	}
	// 顶层应为 .codex（150）然后 .npm（25），按大小降序。
	if len(root.Children) != 2 {
		t.Fatalf("root children = %d, want 2 (.codex, .npm)", len(root.Children))
	}
	if root.Children[0].Name != ".codex" || root.Children[0].Size != 150 {
		t.Fatalf("first child = %s/%d, want .codex/150", root.Children[0].Name, root.Children[0].Size)
	}
	// 下钻到 .codex → computer-use 叶子。
	codex := root.Children[0]
	if len(codex.Children) != 2 {
		t.Fatalf(".codex children = %d, want 2", len(codex.Children))
	}
}

// 后代中严重度最高的 risk 会向上传播到父级，因此 treemap 按整棵子树的最坏情况上色。
// Unknown 绝不会盖过真实的分类。
func TestAggregate_RiskPropagatesUp(t *testing.T) {
	root := Aggregate([]domain.Candidate{
		storageCand("~/.codex/sessions/old", "/r", 10, 1, domain.RiskSafe, false),
		storageCand("~/.codex/sessions/secret", "/r", 10, 1, domain.RiskSensitive, false),
	})
	codex := root.Children[0]
	if codex.Risk != string(domain.RiskSensitive) {
		t.Fatalf("propagated risk = %q, want sensitive", codex.Risk)
	}
}

// Locked 标记会传播，因此包含锁定项的子树会被标出。
func TestAggregate_LockedPropagatesUp(t *testing.T) {
	root := Aggregate([]domain.Candidate{
		storageCand("~/.codex/cache/a", "/r", 10, 1, domain.RiskSafe, false),
		storageCand("~/.codex/auth.json", "/r", 5, 1, domain.RiskProtected, true),
	})
	codex := root.Children[0]
	if !codex.Locked {
		t.Fatal("locked flag did not propagate to the .codex subtree")
	}
}
