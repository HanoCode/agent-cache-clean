package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
)

// globEnv 构造一个 home，并把给定的 agent 注册进去供扫描。
func globEnv(t *testing.T, home string) (paths.Env, *registry.Registry) {
	t.Helper()
	env := buildEnv(t, home)
	return env, registry.Builtins(env)
}

func scanOne(t *testing.T, env paths.Env, reg *registry.Registry, agentID string) []domain.Candidate {
	t.Helper()
	sc := New(Options{Env: env, Workers: 4, Now: time.Now()})
	res, err := sc.Run(context.Background(), reg, []string{agentID})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return res.Candidates
}

func findSelected(cands []domain.Candidate, base string) []domain.Candidate {
	var out []domain.Candidate
	for _, c := range cands {
		if filepath.Base(c.ResolvedPath) == base {
			out = append(out, c)
		}
	}
	return out
}

// TestScan_Glob_MatchesPerItem 验证 TargetGlob 对每个匹配项各发一个候选，且
// 新旧项按 Age 门控正确地被预选/不预选。
func TestScan_Glob_MatchesPerItem(t *testing.T) {
	home := t.TempDir()
	// 两个匹配 "runtime-*" 的目录：一个旧、一个新。
	oldDir := mk(t, home, ".globtest/runtime-1.0.0/file.bin", 1024, true)
	newDir := mk(t, home, ".globtest/runtime-2.0.0/file.bin", 1024, false)
	_ = oldDir
	_ = newDir

	env := buildEnv(t, home)
	base := env.Resolve("~/.globtest")

	agent := domain.Agent{
		ID: "globtest", Name: "GlobTest", Home: "~/.globtest",
		Components: []domain.AgentComponent{{
			ID: "runtimes", Label: "运行时", Kind: domain.KindOther,
			Targets: []domain.Target{{
				ID: "runtimes", RelPath: base + string(filepath.Separator) + "runtime-*",
				Kind: domain.TargetGlob, Risk: domain.RiskSafe,
				Age:         24 * time.Hour,
				AgeBy:       "entry",
				Description: "旧运行时",
			}},
		}},
	}
	// 用 NewFromAgents 注入自定义 agent，绕过内置 registry。
	a := &registry.Agent{Agent: agent, AbsHome: env.Resolve("~/.globtest")}
	reg := registry.NewFromAgents([]*registry.Agent{a})

	cands := scanOne(t, env, reg, "globtest")
	old := findSelected(cands, "runtime-1.0.0")
	fresh := findSelected(cands, "runtime-2.0.0")

	if len(old) != 1 || !old[0].Selected {
		t.Fatalf("旧运行时应被预选一个候选，got %d (selected=%v)", len(old), len(old) == 1 && old[0].Selected)
	}
	if len(fresh) != 1 || fresh[0].Selected {
		t.Fatalf("新运行时（24h 内）不应被预选，got %d (selected=%v)", len(fresh), len(fresh) == 1 && fresh[0].Selected)
	}
}

// TestScan_Glob_NeverFollowsSymlink 验证 glob 匹配到一个 symlink 目录时，只算链接
// 本身的大小，绝不算目标的大小（全仓不变量）。
func TestScan_Glob_NeverFollowsSymlink(t *testing.T) {
	home := t.TempDir()
	// 一个巨大的目标目录 + 一个指向它的 symlink，glob 会匹配到这个链接。
	mk(t, home, ".globtest/huge-target/data.bin", 4096, true)
	link := filepath.Join(home, ".globtest", "runtime-link")
	if err := os.Symlink(filepath.Join(home, ".globtest", "huge-target"), link); err != nil {
		t.Fatal(err)
	}

	env := buildEnv(t, home)
	base := env.Resolve("~/.globtest")

	agent := domain.Agent{
		ID: "globtest", Name: "GlobTest", Home: "~/.globtest",
		Components: []domain.AgentComponent{{
			ID: "runtimes", Label: "运行时", Kind: domain.KindOther,
			Targets: []domain.Target{{
				ID: "runtimes", RelPath: base + string(filepath.Separator) + "runtime-*",
				Kind: domain.TargetGlob, Risk: domain.RiskSafe,
				Description: "运行时",
			}},
		}},
	}
	a := &registry.Agent{Agent: agent, AbsHome: env.Resolve("~/.globtest")}
	reg := registry.NewFromAgents([]*registry.Agent{a})

	cands := scanOne(t, env, reg, "globtest")
	matched := findSelected(cands, "runtime-link")
	if len(matched) != 1 {
		t.Fatalf("应匹配到 symlink 一个候选，got %d", len(matched))
	}
	// 链接本身的大小必须远小于目标里 4096 字节的文件。
	if matched[0].Size >= 4096 {
		t.Fatalf("glob 跟随了 symlink：链接候选大小 %d >= 4096（目标文件大小），违反 symlink 监狱", matched[0].Size)
	}
}

// TestScan_StaleVersions_KeepsNewestPerGroup 验证 TargetStaleVersions 对
// "name-version" 分组只保留最新一个，旧的成为候选。
func TestScan_StaleVersions_KeepsNewestPerGroup(t *testing.T) {
	home := t.TempDir()
	mk(t, home, ".staletest/app-1.0.0", 512, true)  // 旧
	mk(t, home, ".staletest/app-2.0.0", 512, false) // 新（保留）
	mk(t, home, ".staletest/app-1.5.0", 512, true)  // 旧
	// 一个纯名字（无版本号）：绝不能被当作某个组的新版本而误删。
	mk(t, home, ".staletest/app", 512, false)

	env := buildEnv(t, home)
	root := env.Resolve("~/.staletest")

	agent := domain.Agent{
		ID: "staletest", Name: "StaleTest", Home: "~/.staletest",
		Components: []domain.AgentComponent{{
			ID: "versions", Label: "版本", Kind: domain.KindOther,
			Targets: []domain.Target{{
				ID: "versions", RelPath: "", Kind: domain.TargetStaleVersions,
				Risk: domain.RiskSafe, AgeBy: "entry", Description: "旧版本",
			}},
		}},
	}
	a := &registry.Agent{Agent: agent, AbsHome: root}
	reg := registry.NewFromAgents([]*registry.Agent{a})

	cands := scanOne(t, env, reg, "staletest")

	// app-2.0.0（最新）和 app（无版本）必须都不出现在候选里（被保留）。
	if got := findSelected(cands, "app-2.0.0"); len(got) != 0 {
		t.Fatalf("最新版本 app-2.0.0 不应成为候选（应被保留），却出现了 %d 个", len(got))
	}
	if got := findSelected(cands, filepath.Join(".staletest", "app")); len(got) != 0 {
		t.Fatalf("无版本号的 app 不应成为候选（应被保留），却出现了 %d 个", len(got))
	}
	// app-1.0.0 和 app-1.5.0（旧）必须成为候选。
	for _, stale := range []string{"app-1.0.0", "app-1.5.0"} {
		got := findSelected(cands, stale)
		if len(got) != 1 {
			t.Fatalf("旧版本 %s 应恰好成为 1 个候选，got %d", stale, len(got))
		}
		if !got[0].Selected {
			t.Fatalf("旧版本 %s 应被预选（RiskSafe），却未选中", stale)
		}
	}
}

// TestScan_StaleVersions_AgeGatesSelection 验证 stale_versions 也会尊重
// Target.Age：即便某个旧版本是"该组里被淘汰的"，若它本身仍在 Age 窗口内
// （最近被写过），也不应被预选。
func TestScan_StaleVersions_AgeGatesSelection(t *testing.T) {
	home := t.TempDir()
	// 组 "app"：1.0.0 是三天前（陈旧，应淘汰），2.0.0 是刚刚（最新，保留）。
	mk(t, home, ".staletest/app-1.0.0", 256, true)
	mk(t, home, ".staletest/app-2.0.0", 256, false)

	env := buildEnv(t, home)
	root := env.Resolve("~/.staletest")

	agent := domain.Agent{
		ID: "staletest", Name: "StaleTest", Home: "~/.staletest",
		Components: []domain.AgentComponent{{
			ID: "versions", Label: "版本", Kind: domain.KindOther,
			Targets: []domain.Target{{
				ID: "versions", RelPath: "", Kind: domain.TargetStaleVersions,
				Risk: domain.RiskSafe, Age: 30 * 24 * time.Hour, // 30 天
				Description: "30 天以上的旧版本",
			}},
		}},
	}
	a := &registry.Agent{Agent: agent, AbsHome: root}
	reg := registry.NewFromAgents([]*registry.Agent{a})

	cands := scanOne(t, env, reg, "staletest")
	got := findSelected(cands, "app-1.0.0")
	if len(got) != 1 {
		t.Fatalf("淘汰的旧版本应仍是候选，got %d", len(got))
	}
	// 但因为它只有 3 天，不满足 30 天 Age 门控，不应被预选。
	if got[0].Selected {
		t.Fatalf("3 天的候选在 30 天 Age 门控下不应被预选")
	}
}
