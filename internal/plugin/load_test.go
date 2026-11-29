package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

func TestLoadFile_ValidAgent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "windsurf.yaml")
	os.WriteFile(path, []byte(`apiVersion: sensesearch/v1
kind: Agent
metadata:
  id: windsurf
  name: Windsurf
  color: "#0ea5e9"
  home: "~/.windsurf"
  bin: windsurf
spec:
  components:
    - id: cache
      label: 运行缓存
      kind: other
      targets:
        - id: cache
          relPath: "Cache"
          kind: other
          risk: safe
          description: "运行缓存，删除后自动重建"
          cleanup: contents
  protected:
    - "settings.json"
`), 0o644)
	p, err := LoadFile(path)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	ags := p.Agents(testEnv())
	if len(ags) != 1 || ags[0].ID != "windsurf" {
		t.Fatalf("expected one windsurf agent, got %+v", ags)
	}
	if len(ags[0].Components) != 1 || ags[0].Components[0].Targets[0].Risk != "safe" {
		t.Fatalf("component not parsed: %+v", ags[0].Components)
	}
	if len(ags[0].Protected) != 1 || ags[0].Protected[0] != "settings.json" {
		t.Fatalf("protected not parsed: %+v", ags[0].Protected)
	}
}

func TestLoadFile_RejectsAbsoluteRelPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	os.WriteFile(path, []byte(`apiVersion: sensesearch/v1
kind: Agent
metadata: { id: bad, home: "~/.bad" }
spec:
  components:
    - id: c
      kind: other
      targets:
        - id: t
          relPath: "/etc/passwd"
          kind: other
          risk: safe
`), 0o644)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected rejection of absolute relPath")
	}
}

func TestLoadFile_RejectsPathEscape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "escape.yaml")
	os.WriteFile(path, []byte(`apiVersion: sensesearch/v1
kind: Agent
metadata: { id: esc, home: "~/.esc" }
spec:
  components:
    - id: c
      kind: other
      targets:
        - id: t
          relPath: "../../etc"
          kind: other
          risk: safe
`), 0o644)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected rejection of .. escape")
	}
}

func TestLoadFile_RejectsBadID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "badid.yaml")
	os.WriteFile(path, []byte(`apiVersion: sensesearch/v1
kind: Agent
metadata: { id: "Bad ID!", home: "~/.x" }
spec: { components: [] }
`), 0o644)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected rejection of bad id")
	}
}

func TestLoadDir_SkipsInvalidKeepsValid(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(`apiVersion: sensesearch/v1
kind: Agent
metadata: { id: aa, home: "~/.aa" }
spec: { components: [] }
`), 0o644)
	os.WriteFile(filepath.Join(dir, "b.yaml"), []byte("not: valid: yaml: : :"), 0o644)
	plugins, statuses := LoadDir(dir)
	if len(plugins) != 1 {
		t.Fatalf("expected 1 valid plugin, got %d", len(plugins))
	}
	failed := 0
	for _, st := range statuses {
		if st.State == "failed" {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("expected 1 failed status, got %d", failed)
	}
}

func TestTightenMerge_CannotWeakenRisk(t *testing.T) {
	base := testAgent("x", "safe")
	overlay := testAgent("x", "sensitive") // overlay wants to raise
	out := tightenMerge(base, overlay)
	if out.Components[0].Targets[0].Risk != "sensitive" {
		t.Fatalf("overlay should raise safe->sensitive, got %s", out.Components[0].Targets[0].Risk)
	}
	// Now the reverse: base sensitive, overlay tries safe — must NOT weaken.
	base2 := testAgent("y", "sensitive")
	overlay2 := testAgent("y", "safe")
	out2 := tightenMerge(base2, overlay2)
	if out2.Components[0].Targets[0].Risk != "sensitive" {
		t.Fatalf("overlay must not weaken sensitive->safe, got %s", out2.Components[0].Targets[0].Risk)
	}
}

func TestTightenMerge_ProtectedUnion(t *testing.T) {
	base := testAgent("x", "safe")
	base.Protected = []string{"a", "b"}
	overlay := testAgent("x", "safe")
	overlay.Protected = []string{"b", "c"}
	out := tightenMerge(base, overlay)
	want := map[string]bool{"a": true, "b": true, "c": true}
	for _, p := range out.Protected {
		delete(want, p)
	}
	if len(want) != 0 {
		t.Fatalf("protected union missing %v", want)
	}
}

func testAgent(id, risk string) domain.Agent {
	return domain.Agent{
		ID: id, Name: id, Home: "~/.x",
		Components: []domain.AgentComponent{{
			ID: "c", Kind: "other",
			Targets: []domain.Target{{ID: "t", RelPath: "c", Risk: domain.Risk(risk)}},
		}},
	}
}

func testEnv() paths.Env {
	return paths.Env{Home: "/home/u", OS: "darwin", Getenv: func(string) string { return "" }}
}
