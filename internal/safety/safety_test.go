package safety

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

func testEnv(osName string) paths.Env {
	return paths.Env{
		Home:   "/home/u",
		OS:     osName,
		Getenv: func(string) string { return "" },
	}
}

// ---- symlink jail ---------------------------------------------------------

// fakeFS lets us script which paths are links without touching the disk.
type fakeFS map[string]bool

func (f fakeFS) isLink(p string) (bool, error) { return f[p], nil }

func TestSymlinkJail_IntermediateLinkBreaks(t *testing.T) {
	root := filepath.FromSlash("/root/cache")
	// /root/cache/link is a symlink; candidate is under it.
	cand := filepath.FromSlash("/root/cache/link/session/old")
	fs := fakeFS{filepath.FromSlash("/root/cache/link"): true}

	broken, err := IsSymlinkJailBroken(root, cand, fs.isLink)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !broken {
		t.Fatal("expected jail BROKEN when an intermediate segment is a link")
	}
}

func TestSymlinkJail_FinalEntryLinkIsAllowed(t *testing.T) {
	root := filepath.FromSlash("/root/cache")
	// Only the final entry is a link — deleting a link removes the link
	// itself, which is safe. The jail must NOT trip.
	cand := filepath.FromSlash("/root/cache/link")
	fs := fakeFS{filepath.FromSlash("/root/cache/link"): true}

	broken, err := IsSymlinkJailBroken(root, cand, fs.isLink)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if broken {
		t.Fatal("expected jail OK when only the final entry is a link")
	}
}

func TestSymlinkJail_CandidateOutsideRoot(t *testing.T) {
	root := filepath.FromSlash("/root/cache")
	cand := filepath.FromSlash("/elsewhere/x")

	broken, err := IsSymlinkJailBroken(root, cand, fakeFS{}.isLink)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !broken {
		t.Fatal("expected jail BROKEN for a candidate outside the scan root")
	}
}

func TestSymlinkJail_CleanChain(t *testing.T) {
	root := filepath.FromSlash("/root/cache")
	cand := filepath.FromSlash("/root/cache/a/b/c")
	fs := fakeFS{} // no links anywhere

	broken, err := IsSymlinkJailBroken(root, cand, fs.isLink)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if broken {
		t.Fatal("expected jail OK for a clean chain")
	}
}

// ---- Judge ----------------------------------------------------------------

func TestJudge_DeniesProtectedCredentials(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	v, _ := g.Judge(filepath.FromSlash("/home/u/.claude/.credentials.json"), oldTime(), 10)
	if v != VerdictDenied {
		t.Fatalf("expected VerdictDenied for credentials, got %v", v)
	}
}

func TestJudge_DeniesProtectedConfigAnyCase(t *testing.T) {
	g := NewGuard(testEnv("windows"), time.Now(), nil)
	// Base-name matching lowercases, so mixed case is caught. We use
	// forward slashes here because the case-folding and basename logic are
	// separator-agnostic; on a real Windows host filepath uses "\" natively.
	v, _ := g.Judge("/home/u/.codex/AUTH.JSON", oldTime(), 10)
	if v != VerdictDenied {
		t.Fatalf("expected VerdictDenied for AUTH.JSON, got %v", v)
	}
}

func TestJudge_DeniesModelWeights(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	v, _ := g.Judge(filepath.FromSlash("/home/u/models/big.safetensors"), oldTime(), 1<<30)
	if v != VerdictDenied {
		t.Fatalf("expected VerdictDenied for .safetensors, got %v", v)
	}
}

func TestJudge_NeedsReviewForRecentFile(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	recent := time.Now().Add(-1 * time.Hour)
	v, _ := g.Judge(filepath.FromSlash("/home/u/.claude/cache/blob"), recent, 10)
	if v != VerdictNeedsReview {
		t.Fatalf("expected VerdictNeedsReview for a 1h-old file, got %v", v)
	}
}

func TestJudge_OKForOldCache(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	v, _ := g.Judge(filepath.FromSlash("/home/u/.claude/cache/blob"), oldTime(), 10)
	if v != VerdictOK {
		t.Fatalf("expected VerdictOK for an old cache file, got %v", v)
	}
}

func TestJudge_DeniesUserExclusion(t *testing.T) {
	env := testEnv("darwin")
	g := NewGuard(env, time.Now(), []string{"~/Documents"})
	v, _ := g.Judge(filepath.FromSlash("/home/u/Documents/notes.md"), oldTime(), 10)
	if v != VerdictDenied {
		t.Fatalf("expected VerdictDenied under user exclusion, got %v", v)
	}
}

func TestJudge_DeniesSSHOnEveryOS(t *testing.T) {
	for _, osName := range []string{"darwin", "windows", "linux"} {
		g := NewGuard(testEnv(osName), time.Now(), nil)
		p := filepath.FromSlash("/home/u/.ssh/id_rsa")
		v, _ := g.Judge(p, oldTime(), 10)
		if v != VerdictDenied {
			t.Fatalf("os=%s: expected VerdictDenied for .ssh, got %v", osName, v)
		}
	}
}

func TestJudge_DeniesMacCloudStorage(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	p := filepath.FromSlash("/home/u/Library/CloudStorage/Box/placeholders.txt")
	v, _ := g.Judge(p, oldTime(), 10)
	if v != VerdictDenied {
		t.Fatalf("expected VerdictDenied for CloudStorage, got %v", v)
	}
}

func TestJudge_AllowsWindowsDocumentsIsDenyButCacheIsOK(t *testing.T) {
	g := NewGuard(testEnv("windows"), time.Now(), nil)
	// Documents is a protected tree (forward slashes: the tree-membership
	// logic is separator-agnostic).
	if v, _ := g.Judge("/home/u/Documents/a.txt", oldTime(), 1); v != VerdictDenied {
		t.Fatalf("expected Documents denied, got %v", v)
	}
	// A normal cache under AppData is fine.
	if v, _ := g.Judge("/home/u/AppData/Local/somecache/x.tmp", oldTime(), 1); v != VerdictOK {
		t.Fatalf("expected AppData cache OK, got %v", v)
	}
}

// ---- safety前置加固：darwin 新增 OS 保护树 --------------------------------

func TestJudge_DeniesMacDocuments(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	// ~/Documents/ComfyUI/models is exactly where generative-image desktop
	// apps anchor their model dirs. Must be denied on macOS the same way
	// Windows already denies it.
	p := filepath.FromSlash("/home/u/Documents/ComfyUI/models/anyfile")
	if v, _ := g.Judge(p, oldTime(), 1); v != VerdictDenied {
		t.Fatalf("expected ~/Documents denied on darwin, got %v", v)
	}
}

func TestJudge_DeniesMacPicturesAndMovies(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	for _, tree := range []string{"Pictures", "Movies"} {
		p := filepath.FromSlash("/home/u/" + tree + "/file.dat")
		if v, _ := g.Judge(p, oldTime(), 1); v != VerdictDenied {
			t.Fatalf("expected ~/%s denied on darwin, got %v", tree, v)
		}
	}
}

// "Library/Mobile Documents" (iCloud) must still be denied — confirm our new
// "Documents" guard did not accidentally shadow or alias it.
func TestJudge_DeniesMacMobileDocumentsStill(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	p := filepath.FromSlash("/home/u/Library/Mobile Documents/something")
	if v, _ := g.Judge(p, oldTime(), 1); v != VerdictDenied {
		t.Fatalf("expected Library/Mobile Documents denied, got %v", v)
	}
}

func TestJudge_DeniesMacSandboxContainers(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	for _, tree := range []string{
		"Library/Containers/com.example.app/Data/somefile",
		"Library/Group Containers/group.com.example/data.db",
	} {
		p := filepath.FromSlash("/home/u/" + tree)
		if v, _ := g.Judge(p, oldTime(), 1); v != VerdictDenied {
			t.Fatalf("expected %s denied on darwin, got %v", tree, v)
		}
	}
}

// darwin cache that IS allowed (negative control for the OS-tree guards
// above): a plain cache file under ~/Library/Caches is fine — that tree is
// NOT protected. (.gguf itself is separately denied by the extension guard,
// which is the documented "shared model cache" limitation, see
// SCOPE_EXPANSION.md §4 — not an OS-tree concern.)
func TestJudge_MacCacheStillAllowed(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	if v, _ := g.Judge("/home/u/Library/Caches/llama.cpp/cache.bin", oldTime(), 1); v != VerdictOK {
		t.Fatalf("expected Library/Caches plain file allowed, got %v", v)
	}
	// Confirm the .gguf inside that same tree is denied — but by the
	// extension guard (model weights), which is a different, intentional
	// guard. This documents the shared-cache cleanup gap explicitly.
	if v, _ := g.Judge("/home/u/Library/Caches/llama.cpp/x.gguf", oldTime(), 1); v != VerdictDenied {
		t.Fatalf("expected .gguf denied by extension guard, got %v", v)
	}
}

// ---- safety前置加固：ProtectedNames 新增生图配置文件 --------------------

func TestJudge_DeniesGenImageConfigFiles(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	for _, name := range []string{
		"extra_model_paths.yaml",
		"config.txt",
		"ui_config.json",
	} {
		p := filepath.FromSlash("/home/u/ComfyUI/" + name)
		v, reason := g.Judge(p, oldTime(), 1)
		if v != VerdictDenied {
			t.Fatalf("expected %s denied, got %v (reason: %s)", name, v, reason)
		}
	}
}

// Negative: similar-but-unrelated filenames must NOT be swept in.
func TestJudge_AllowsNonProtectedGenImageFilenames(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	// config.json is already protected; but "my_config.txt" or
	// "extra_models.yaml" (different name) must NOT be.
	for _, name := range []string{"my_config.txt", "extra_models.yaml", "readme.txt"} {
		p := filepath.FromSlash("/home/u/ComfyUI/" + name)
		if v, _ := g.Judge(p, oldTime(), 1); v == VerdictDenied {
			t.Fatalf("expected %s to be allowed (no exact match), got %v", name, v)
		}
	}
}

func oldTime() time.Time { return time.Now().Add(-72 * time.Hour) }
