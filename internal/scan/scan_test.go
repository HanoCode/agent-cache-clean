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

// buildEnv points "~" at a real temp dir so the scanner walks a fixture tree
// we control completely. No real agent dirs are touched.
func buildEnv(t *testing.T, home string) paths.Env {
	t.Helper()
	return paths.Env{
		Home:   home,
		OS:     "darwin",
		Getenv: func(string) string { return "" },
	}
}

func mk(t *testing.T, base, rel string, size int, old bool) string {
	t.Helper()
	p := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if old {
		past := time.Now().Add(-72 * time.Hour)
		os.Chtimes(p, past, past)
	}
	return p
}

func TestScan_FindsCandidatesAndLocksProtected(t *testing.T) {
	home := t.TempDir()
	// An old safe cache file under claude. The "cache" target is "contents",
	// so its children become candidates.
	mk(t, home, ".claude/cache/oldcache.bin", 2048, true)
	// A credentials file sitting inside a scanned target: the guard must lock
	// it by basename regardless of where it lives.
	mk(t, home, ".claude/cache/.credentials.json", 10, true)
	// A recent session project (under 24h): the "projects" target is
	// "contents", so its top-level child "freshproj" becomes a candidate and
	// must not be pre-selected.
	mk(t, home, ".claude/projects/freshproj/session.jsonl", 4096, false)

	env := buildEnv(t, home)
	reg := registry.Builtins(env)
	sc := New(Options{Env: env, Workers: 4})

	res, err := sc.Run(context.Background(), reg, []string{"claude"})
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}

	var foundOld, foundCred, foundFresh bool
	for _, c := range res.Candidates {
		switch {
		case c.DisplayPath == "~/.claude/cache/oldcache.bin":
			foundOld = true
			if c.Size != 2048 {
				t.Errorf("expected oldcache size 2048, got %d", c.Size)
			}
			if c.Locked {
				t.Error("old safe cache should not be locked")
			}
			if !c.Selected {
				t.Error("old safe cache should be pre-selected (risk=safe)")
			}
			// 72h = 3 days -> AgeWeek bucket.
			if c.AgeBucket != domain.AgeWeek {
				t.Errorf("expected AgeWeek for a 3-day-old file, got %v", c.AgeBucket)
			}
		case c.DisplayPath == "~/.claude/cache/.credentials.json":
			foundCred = true
			if !c.Locked {
				t.Error("credentials must be locked")
			}
			if c.Selected {
				t.Error("credentials must never be selected")
			}
		case c.DisplayPath == "~/.claude/projects/freshproj":
			foundFresh = true
			if c.Locked {
				t.Error("recent project is not denied, only needs review")
			}
			if c.Selected {
				t.Error("recent project must not be pre-selected")
			}
		}
	}
	if !foundOld {
		t.Error("did not find the old safe cache candidate")
	}
	if !foundCred {
		t.Error("did not find the credentials candidate (locked by basename)")
	}
	if !foundFresh {
		t.Error("did not find the fresh project candidate")
	}
}

func TestScan_ContentsSplitsByTopLevelChild(t *testing.T) {
	home := t.TempDir()
	mk(t, home, ".codex/computer-use/alpha/a.bin", 100, true)
	mk(t, home, ".codex/computer-use/beta/b.bin", 200, true)

	env := buildEnv(t, home)
	reg := registry.Builtins(env)
	sc := New(Options{Env: env})

	res, err := sc.Run(context.Background(), reg, []string{"codex"})
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}

	// The computer-use target is "contents", so we expect one candidate per
	// top-level child (alpha, beta), each with its own subtree size.
	byPath := map[string]domain.Candidate{}
	for _, c := range res.Candidates {
		if c.ComponentID == "computer-use" {
			byPath[c.ResolvedPath] = c
		}
	}
	alpha, ok := byPath[filepath.Join(home, ".codex/computer-use/alpha")]
	if !ok {
		t.Fatalf("expected a candidate for alpha, got %v", byPath)
	}
	if alpha.Size != 100 {
		t.Errorf("expected alpha size 100, got %d", alpha.Size)
	}
	beta, ok := byPath[filepath.Join(home, ".codex/computer-use/beta")]
	if !ok {
		t.Fatalf("expected a candidate for beta")
	}
	if beta.Size != 200 {
		t.Errorf("expected beta size 200, got %d", beta.Size)
	}
}

func TestScan_SkipsSymlinksWhenSizing(t *testing.T) {
	home := t.TempDir()
	// A real target dir with one file.
	mk(t, home, ".gemini/cache/real.bin", 500, true)
	// A symlink pointing OUTSIDE the tree, at a big external file.
	external := filepath.Join(t.TempDir(), "huge.bin")
	os.WriteFile(external, make([]byte, 1<<20), 0o644)
	os.Symlink(external, filepath.Join(home, ".gemini/cache/link.bin"))

	env := buildEnv(t, home)
	reg := registry.Builtins(env)
	sc := New(Options{Env: env})

	res, err := sc.Run(context.Background(), reg, []string{"gemini"})
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	// The gemini cache target is "contents", so children are sized. The
	// symlink's own (tiny) size counts, NOT the 1MB target. We assert the
	// real file is found and that no candidate balloons to ~1MB.
	var realFound bool
	for _, c := range res.Candidates {
		if c.DisplayPath == "~/.gemini/cache/real.bin" {
			realFound = true
			if c.Size != 500 {
				t.Errorf("expected real.bin size 500, got %d", c.Size)
			}
		}
		if c.DisplayPath == "~/.gemini/cache/link.bin" && c.Size > 4096 {
			t.Errorf("symlink target was followed (size %d); must size the link only", c.Size)
		}
	}
	if !realFound {
		t.Error("did not find real.bin")
	}
}

func TestScan_UnknownAgentAbsentYieldsNothing(t *testing.T) {
	home := t.TempDir() // empty home: nothing installed
	env := buildEnv(t, home)
	reg := registry.Builtins(env)
	sc := New(Options{Env: env})

	res, err := sc.Run(context.Background(), reg, nil)
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(res.Candidates) != 0 {
		t.Errorf("expected no candidates in an empty home, got %d", len(res.Candidates))
	}
}
