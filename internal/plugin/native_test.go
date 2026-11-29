package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// buildDemoNative 把 ./plugins/demo-native-src 为 HOST 平台编译进 bin，用于协议
// 的往返测试。当源码树不存在时（例如精简导出），它会被跳过，使套件仍在别处运行。
func buildDemoNative(t *testing.T, bin string) {
	t.Helper()
	src, absErr := filepath.Abs("../../plugins/demo-native-src")
	if absErr != nil {
		t.Skipf("cannot resolve demo-native-src: %v", absErr)
	}
	if _, statErr := os.Stat(src); statErr != nil {
		t.Skipf("demo-native-src not present: %v", statErr)
	}
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = src
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build demo native: %v\n%s", err, out)
	}
}

// TestNativePlugin_RPCAgents 是端到端的原生协议测试：它为 host 平台构建 demo-native
// 二进制，把它作为真实子进程运行，调用 Agents()，并断言它通过协议返回的 agent 出现 ——
// 证明 RPC 路径 (initialize -> agents -> compile-through-shared-validator)
// 端到端地工作。"无论测试启动什么，都在它结束时结束"：子进程在 defer 中被关闭。
func TestNativePlugin_RPCAgents(t *testing.T) {
	env := pkgTestEnv(t, t.TempDir())
	env.OS = runtime.GOOS
	platform := runtime.GOOS + "_" + runtime.GOARCH

	pkgDir := filepath.Join(t.TempDir(), "natdemo")
	if err := os.MkdirAll(filepath.Join(pkgDir, "bin", platform), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(pkgDir, "bin", platform, "agent")
	buildDemoNative(t, bin)

	manifest := `apiVersion: sensesearch-plugin/v1
kind: native
id: natdemo
name: Nat Demo
version: 0.1.0
capabilities: [agents]
entry:
  ` + platform + `: bin/` + platform + `/agent
`
	if err := os.WriteFile(filepath.Join(pkgDir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg, err := LoadPackage(pkgDir)
	if err != nil {
		t.Fatal(err)
	}
	e := Entry{ID: "natdemo", Name: "Nat Demo", Version: "0.1.0", Kind: KindNative,
		Enabled: true, InstallPath: pkgDir, Capabilities: []string{CapAgents},
		Entry: "bin/" + platform + "/agent"}

	np, st := newNativePlugin(env, pkg, e)
	if st.State != "ok" {
		t.Fatalf("native plugin failed to load: %s (%s)", st.State, st.Why)
	}
	defer func() {
		if c, ok := np.(*nativePlugin); ok {
			_ = c.Close()
		}
	}()

	agents := np.Agents(env)
	found := false
	for _, a := range agents {
		if a.ID == "demonative" {
			found = true
			if a.Home != "~/.demonative" {
				t.Fatalf("unexpected home %q", a.Home)
			}
		}
	}
	if !found {
		t.Fatalf("native plugin did not contribute 'demonative' over the protocol; got %d agents", len(agents))
	}
}

// TestNativePlugin_SymlinkEntryRefused 证明启动守卫：一个符号链接的原生入口会被拒绝
// （一个符号链接的入口会让插件在安装后替换它的二进制）。LoadPackage 直接拒绝它；
// 如果它曾经通过，每次启动的常规文件检查必须抓住它。
func TestNativePlugin_SymlinkEntryRefused(t *testing.T) {
	env := pkgTestEnv(t, t.TempDir())
	env.OS = "linux"
	pkgDir := filepath.Join(t.TempDir(), "natsym")
	if err := os.MkdirAll(filepath.Join(pkgDir, "bin", "linux_amd64"), 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(pkgDir, "elsewhere")
	os.WriteFile(real, []byte("#!/bin/sh\n"), 0o755)
	os.Symlink(real, filepath.Join(pkgDir, "bin", "linux_amd64", "agent"))
	os.WriteFile(filepath.Join(pkgDir, "plugin.yaml"), []byte(`apiVersion: sensesearch-plugin/v1
kind: native
id: natsym
name: n
version: 0.1.0
capabilities: [agents]
entry:
  linux_amd64: bin/linux_amd64/agent
`), 0o644)

	pkg, err := LoadPackage(pkgDir)
	if err != nil {
		if !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink refusal from LoadPackage, got: %v", err)
		}
		return
	}
	e := Entry{ID: "natsym", Kind: KindNative, Enabled: true, InstallPath: pkgDir,
		Capabilities: []string{CapAgents}, Entry: "bin/linux_amd64/agent"}
	_, st := newNativePlugin(env, pkg, e)
	if st.State == "ok" {
		t.Fatal("a symlinked native entry must not load ok")
	}
}

// TestNativeAgents_PassSharedValidator 是承重的安全属性：与人手写 agents.d 文件相同的
// 那道门会编译一个原生插件的返回字节，因此受保护目标无论字节如何到达都保持受保护。
func TestNativeAgents_PassSharedValidator(t *testing.T) {
	b := []byte(`apiVersion: sensesearch/v1
kind: Agent
metadata:
  id: gated
  name: g
  home: "~/.gated"
spec:
  components:
    - id: c
      label: c
      kind: other
      targets:
        - id: t
          relPath: "c"
          kind: other
          risk: protected
          cleanup: contents
`)
	agents, err := CompileDeclarativeBytes(b, ".yaml", "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].Components[0].Targets[0].Risk != domain.RiskProtected {
		t.Fatalf("expected a protected target to stay protected, got %+v", agents)
	}
}

// TestNoNetworkOutsideFetch 是出口守卫：scan/clean/policy/safety/plugin 各层中的任何包
// 都不能 import net/http。只有 internal/netfetch 触碰网络，且它只在显式的
// install/update/market 路径中被调用。
func TestNoNetworkOutsideFetch(t *testing.T) {
	for _, dir := range []string{"../scan", "../clean", "../policy", "../safety", "../plugin"} {
		imports, err := packageImports(dir)
		if err != nil {
			t.Fatalf("read imports of %s: %v", dir, err)
		}
		for _, imp := range imports {
			if imp == "net/http" || strings.HasPrefix(imp, "net/http/") {
				t.Errorf("%s imports %s; only internal/netfetch may use the network", dir, imp)
			}
		}
	}
}

// packageImports 返回一个包的 NON-TEST .go 文件中声明的 import 路径。测试文件刻意被排除：
// 一个 _test.go 可以使用 net/http/httptest（我们正是如此，以避免真实网络）而不算
// 生产出口。这是"只有 internal/netfetch 触碰网络"的强制执行。
func packageImports(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		// _test.go 文件可以合法地使用 net/http/httptest；出口守卫保护的是生产出口，因此跳过测试文件。
		if strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		for _, imp := range scanImports(string(b)) {
			if !seen[imp] {
				seen[imp] = true
				out = append(out, imp)
			}
		}
	}
	return out, nil
}

// scanImports 提取 import ( ... ) 块中的字符串字面量。
func scanImports(src string) []string {
	var out []string
	i := 0
	for {
		j := strings.Index(src[i:], "import")
		if j < 0 {
			return out
		}
		j += i
		// 找到块或单一 import 行
		if k := strings.Index(src[j:], "("); k >= 0 && strings.Index(src[j:], "\n") > k {
			start := j + k + 1
			end := strings.Index(src[start:], ")")
			if end < 0 {
				return out
			}
			block := src[start : start+end]
			for _, line := range strings.Split(block, "\n") {
				line = strings.TrimSpace(line)
				line = strings.Trim(line, "_ \t")
				if q := strings.Index(line, "\""); q >= 0 {
					rest := line[q+1:]
					if q2 := strings.Index(rest, "\""); q2 >= 0 {
						out = append(out, rest[:q2])
					}
				}
			}
			i = start + end + 1
			continue
		}
		i = j + len("import")
	}
}
