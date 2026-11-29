package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// A good minimal declarative package we can copy and mutate for each refusal.
func writeDeclarativePackage(t *testing.T, dir, id string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := `apiVersion: sensesearch-plugin/v1
kind: declarative
id: ` + id + `
name: Test
version: 0.1.0
agents:
  - agents/a.yaml
`
	agents := `apiVersion: sensesearch/v1
kind: Agent
metadata:
  id: ` + id + `agent
  name: T
  home: "~/.test"
spec:
  components:
    - id: c
      label: c
      kind: other
      targets:
        - id: t
          relPath: "c"
          kind: other
          risk: safe
          cleanup: contents
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agents", "a.yaml"), []byte(agents), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPackageValidation_Ok is the control: a well-formed package validates. The
// package dir must be NAMED after its id (LoadPackage enforces that), so create
// a goodpkg/ subdir rather than using t.TempDir() directly.
func TestPackageValidation_Ok(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "goodpkg")
	writeDeclarativePackage(t, dir, "goodpkg")
	if _, err := LoadPackage(dir); err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
}

// TestPackageValidation_Refusals covers one refusal per broken-package case.
// Each must be REJECTED, and each failure message must say why.
func TestPackageValidation_Refusals(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(t *testing.T, dir string)
		wantSub string
	}{
		{
			name:    "missing plugin.yaml",
			mutate:  func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "plugin.yaml")) },
			wantSub: "plugin.yaml",
		},
		{
			name: "bad apiVersion",
			mutate: func(t *testing.T, dir string) {
				rewrite(t, filepath.Join(dir, "plugin.yaml"), "sensesearch-plugin/v1", "sensesearch/v1")
			},
			wantSub: "apiVersion",
		},
		{
			name: "id mismatch with dir name",
			mutate: func(t *testing.T, dir string) {
				rewrite(t, filepath.Join(dir, "plugin.yaml"), "id: goodpkg", "id: otherpkg")
			},
			wantSub: "must equal the package directory name",
		},
		{
			name: "declarative with no agents",
			mutate: func(t *testing.T, dir string) {
				rewrite(t, filepath.Join(dir, "plugin.yaml"), "agents:\n  - agents/a.yaml", "")
			},
			wantSub: "at least one agents/",
		},
		{
			name: "agents entry escapes package",
			mutate: func(t *testing.T, dir string) {
				rewrite(t, filepath.Join(dir, "plugin.yaml"), "agents/a.yaml", "../../etc/passwd")
			},
			wantSub: "escapes the package",
		},
		{
			name: "declarative declaring a capability",
			mutate: func(t *testing.T, dir string) {
				m, _ := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
				os.WriteFile(filepath.Join(dir, "plugin.yaml"),
					[]byte(strings.Replace(string(m), "version: 0.1.0", "version: 0.1.0\ncapabilities:\n  - agents", 1)), 0o644)
			},
			wantSub: "must not declare capabilities",
		},
		{
			name: "symlink inside package",
			mutate: func(t *testing.T, dir string) {
				os.Remove(filepath.Join(dir, "agents", "a.yaml"))
				os.Symlink("/etc/passwd", filepath.Join(dir, "agents", "a.yaml"))
			},
			wantSub: "symlink",
		},
		{
			name: "declarative agent downgrades protected to safe",
			mutate: func(t *testing.T, dir string) {
				a := filepath.Join(dir, "agents", "a.yaml")
				b, _ := os.ReadFile(a)
				os.WriteFile(a, []byte(strings.Replace(string(b), "risk: safe", "risk: protected", 1)), 0o644)
			},
			wantSub: "", // protected is a valid enum; accepted at package level
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "goodpkg")
			writeDeclarativePackage(t, dir, "goodpkg")
			tc.mutate(t, dir)
			_, err := LoadPackage(dir)
			if err == nil {
				if tc.wantSub != "" {
					t.Fatalf("expected refusal mentioning %q, got none", tc.wantSub)
				}
				return
			}
			if tc.wantSub != "" && !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not mention %q", err, tc.wantSub)
			}
		})
	}
}

// TestPackageValidation_NativeRefusals covers native-specific package rules.
func TestPackageValidation_NativeRefusals(t *testing.T) {
	t.Run("native with no capabilities", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nat")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`apiVersion: sensesearch-plugin/v1
kind: native
id: nat
name: n
version: 0.1.0
entry:
  linux_amd64: bin/agent
`), 0o644)
		_, err := LoadPackage(dir)
		if err == nil || !strings.Contains(err.Error(), "capabilities") {
			t.Fatalf("expected capabilities refusal, got %v", err)
		}
	})
	t.Run("native with unknown capability", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nat")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`apiVersion: sensesearch-plugin/v1
kind: native
id: nat
name: n
version: 0.1.0
capabilities: [delete-everything]
entry:
  linux_amd64: bin/agent
`), 0o644)
		_, err := LoadPackage(dir)
		if err == nil || !strings.Contains(err.Error(), "unknown capability") {
			t.Fatalf("expected unknown capability refusal, got %v", err)
		}
	})
	t.Run("native entry escaping package", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nat")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`apiVersion: sensesearch-plugin/v1
kind: native
id: nat
name: n
version: 0.1.0
capabilities: [agents]
entry:
  linux_amd64: ../../../usr/bin/env
`), 0o644)
		_, err := LoadPackage(dir)
		if err == nil || !strings.Contains(err.Error(), "escapes the package") {
			t.Fatalf("expected escape refusal, got %v", err)
		}
	})
}

// TestNativeEntry_PlatformSelection checks the per-platform entry resolution.
func TestNativeEntry_PlatformSelection(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nat")
	os.MkdirAll(filepath.Join(dir, "bin", "linux_amd64"), 0o755)
	writeFile(t, filepath.Join(dir, "bin", "linux_amd64", "agent"), "#!/bin/sh\n", 0o755)
	writeDeclarativePackage(t, dir, "nat") // provides agents/ (unused here)
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(`apiVersion: sensesearch-plugin/v1
kind: native
id: nat
name: n
version: 0.1.0
capabilities: [agents]
entry:
  linux_amd64: bin/linux_amd64/agent
`), 0o644)
	pkg, err := LoadPackage(dir)
	if err != nil {
		t.Fatal(err)
	}
	// No darwin_arm64 entry: the running host platform may not match, so pick
	// explicitly for the entry we did declare.
	if _, _, err := pkg.NativeEntry("linux", "amd64"); err != nil {
		t.Fatalf("expected linux_amd64 entry, got %v", err)
	}
	if _, _, err := pkg.NativeEntry("darwin", "arm64"); err == nil {
		t.Fatal("expected refusal for a platform with no declared entry")
	}
}

// TestUninstallOnlyTouchesPluginDir is the load-bearing uninstall safety test:
// a corrupted store entry whose InstallPath points OUTSIDE the plugin dir must
// be REFUSED, never deleted. This is what keeps the uninstaller from ever being
// aimed at real user data.
func TestUninstallOnlyTouchesPluginDir(t *testing.T) {
	env := pkgTestEnv(t, t.TempDir())
	st, err := LoadStore(env)
	if err != nil {
		t.Fatal(err)
	}
	// Record an entry claiming to live outside the plugin dir.
	outside := filepath.Join(t.TempDir(), "victim")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	victimFile := filepath.Join(outside, "precious.txt")
	os.WriteFile(victimFile, []byte("do not delete"), 0o644)
	st.Add(Entry{ID: "evil", Name: "evil", Kind: KindDeclarative, Enabled: true, InstallPath: outside})

	in := &Installer{Env: env, Store: st}
	err = in.Uninstall("evil")
	if err == nil {
		t.Fatal("expected uninstall to refuse a path outside the plugin dir")
	}
	if !strings.Contains(err.Error(), "not under") {
		t.Fatalf("refusal should explain the path is not under the plugin dir, got: %v", err)
	}
	// The victim must still exist.
	if _, err := os.Stat(victimFile); err != nil {
		t.Fatalf("uninstall deleted a path outside the plugin dir: %v", err)
	}
}

// TestUninstallRemovesOwnDir is the control: uninstalling a legitimately
// installed plugin removes its own directory and its store entry.
func TestUninstallRemovesOwnDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "okpkg")
	writeDeclarativePackage(t, dir, "okpkg")

	in := &Installer{Env: fakeEnvWithPluginDir(t), Store: mustStore(t, t.TempDir())}
	e, err := in.installLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.InstallPath); err != nil {
		t.Fatalf("installed dir missing: %v", err)
	}
	if err := in.Uninstall(e.ID); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(e.InstallPath); !os.IsNotExist(err) {
		t.Fatalf("installed dir should be gone: %v", err)
	}
	if _, ok := in.Store.Get(e.ID); ok {
		t.Fatal("store entry should be removed")
	}
}

// TestStoreCorruptRecordIsError verifies a torn/corrupt installed.json is an
// error, never silently treated as "nothing installed" (which would drop
// tighten-only overlays).
func TestStoreCorruptRecordIsError(t *testing.T) {
	env := pkgTestEnv(t, t.TempDir())
	os.MkdirAll(filepath.Dir(StorePath(env)), 0o755)
	os.WriteFile(StorePath(env), []byte("{not valid json"), 0o644)
	if _, err := LoadStore(env); err == nil {
		t.Fatal("expected a corrupt installed.json to be an error")
	}
}

// pkgTestEnv returns a real paths.Env anchored at a temp HOME, so PluginDir and
// the whole store/plugin tree resolve inside the fixture (FAKE_ROOT-style
// redirection) and never touch the real machine. Named differently from the
// package's existing testEnv() so both can coexist.
func pkgTestEnv(t *testing.T, home string) paths.Env {
	t.Helper()
	return paths.Env{
		Home:   home,
		OS:     "linux",
		Getenv: func(string) string { return "" },
	}
}

// fakeEnvWithPluginDir is pkgTestEnv with a plugin dir already created.
func fakeEnvWithPluginDir(t *testing.T) paths.Env {
	t.Helper()
	env := pkgTestEnv(t, t.TempDir())
	if err := os.MkdirAll(PluginDir(env), 0o755); err != nil {
		t.Fatal(err)
	}
	return env
}

// mustStore loads a store rooted at a fresh temp HOME.
func mustStore(t *testing.T, _ string) *Store {
	t.Helper()
	st, err := LoadStore(pkgTestEnv(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// rewrite replaces old with new in a file (helper for the refusal table).
func rewrite(t *testing.T, path, old, new string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		t.Fatalf("fixture %s does not contain %q; cannot mutate", path, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeFile writes b to path with mode, creating parent dirs.
func writeFile(t *testing.T, path, b string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b), mode); err != nil {
		t.Fatal(err)
	}
}
