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

// buildDemoNative compiles ./plugins/demo-native-src for the HOST platform into
// bin, for the protocol round-trip test. It is skipped when the source tree
// isn't present (e.g. a stripped-down export), so the suite still runs elsewhere.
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

// TestNativePlugin_RPCAgents is the end-to-end native protocol test: it builds
// the demo-native binary for the host platform, runs it as a real subprocess,
// calls Agents(), and asserts the agent it returns over the protocol appears —
// proving the RPC path (initialize -> agents -> compile-through-shared-validator)
// works end to end. "Whatever a test starts ends when it does": the subprocess is
// closed in a defer.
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

// TestNativePlugin_SymlinkEntryRefused proves the launch guard: a native entry
// that is a symlink is refused (a symlinked entry would let a plugin swap its
// binary after install). LoadPackage refuses it outright; if it ever passed, the
// per-launch regular-file check must catch it.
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

// TestNativeAgents_PassSharedValidator is the load-bearing safety property: the
// same gate that validates a hand-written agents.d file compiles a native
// plugin's returned bytes, so a protected target stays protected regardless of
// how the bytes arrived.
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

// TestNoNetworkOutsideFetch is the egress guard: no package in the scan/clean/
// policy/safety/plugin layers may import net/http. Only internal/netfetch touches
// the network, and it is called only from the explicit install/update/market path.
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

// packageImports returns the import paths declared in a package's NON-TEST .go
// files. Test files are excluded on purpose: a _test.go may use
// net/http/httptest (we do, to avoid the real network) without that counting as
// production egress. This is the enforcement of "only internal/netfetch touches
// the network."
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
		// _test.go files may legitimately use net/http/httptest; production egress
		// is what this guard protects, so skip test files.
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

// scanImports extracts the string literals inside import ( ... ) blocks.
func scanImports(src string) []string {
	var out []string
	i := 0
	for {
		j := strings.Index(src[i:], "import")
		if j < 0 {
			return out
		}
		j += i
		// find the block or single-import line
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
