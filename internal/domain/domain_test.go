package domain

import "testing"

// TestRiskMeasureOnly_NeverSelectable 是承重的安全属性：模型权重 / 共享 blob 层
// （Ollama、HF、LM Studio、oMLX）结构性不可勾选，因此绝不可能经任何 UI 或 CLI
// 路径被选中后送进 policy→clean 删除流水线。
//
// 若这条测试失败，说明有人放宽了 Selectable() —— 这会违反 AGENTS.md 的不可协商
// 不变量，并打开一条手删模型索引的路径。
func TestRiskMeasureOnly_NeverSelectable(t *testing.T) {
	if RiskMeasureOnly.Selectable() {
		t.Fatal("RiskMeasureOnly 必须结构性不可勾选（Selectable()==false），否则会打开删除模型索引的路径")
	}
	if RiskMeasureOnly.DefaultSelected() {
		t.Fatal("RiskMeasureOnly 绝不能被预选")
	}
}

// TestRiskSelectabilityTable 锁定全部风险等级的可选性，使任何一次新增或改动
// 都必须显式表态，而不能靠 default 分支悄悄改变语义。
func TestRiskSelectabilityTable(t *testing.T) {
	cases := map[Risk]bool{
		RiskProtected:   false,
		RiskUnknown:     false,
		RiskMeasureOnly: false,
		RiskSensitive:   true,
		RiskRegret:      true,
		RiskConfirm:     true,
		RiskSafe:        true,
	}
	for r, want := range cases {
		if got := r.Selectable(); got != want {
			t.Errorf("%s.Selectable()=%v, want %v", r, got, want)
		}
	}
}
