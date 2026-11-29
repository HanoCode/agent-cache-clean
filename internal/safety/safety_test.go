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

// ---- symlink jail（symlink 越狱） -------------------------------------------

// fakeFS 让我们无需触碰磁盘就能编排哪些路径是链接。
type fakeFS map[string]bool

func (f fakeFS) isLink(p string) (bool, error) { return f[p], nil }

func TestSymlinkJail_IntermediateLinkBreaks(t *testing.T) {
	root := filepath.FromSlash("/root/cache")
	// /root/cache/link 是一个 symlink；candidate 位于其下。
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
	// 只有最后一级条目是链接——删除一个链接移除的是链接本身，
	// 这是安全的。jail 一定不能触发。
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
	fs := fakeFS{} // 整条链上都没有链接

	broken, err := IsSymlinkJailBroken(root, cand, fs.isLink)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if broken {
		t.Fatal("expected jail OK for a clean chain")
	}
}

// ---- Judge（判定守卫） ------------------------------------------------------

func TestJudge_DeniesProtectedCredentials(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	v, _ := g.Judge(filepath.FromSlash("/home/u/.claude/.credentials.json"), oldTime(), 10)
	if v != VerdictDenied {
		t.Fatalf("expected VerdictDenied for credentials, got %v", v)
	}
}

func TestJudge_DeniesProtectedConfigAnyCase(t *testing.T) {
	g := NewGuard(testEnv("windows"), time.Now(), nil)
	// 基名匹配会转小写，因此混合大小写也能被捕获。这里我们使用
	// 正斜杠，因为大小写折叠与基名逻辑与分隔符无关；
	// 在真实的 Windows 主机上 filepath 原生使用 "\"。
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
	// Documents 是受保护的目录树（使用正斜杠：目录树成员判断
	// 逻辑与分隔符无关）。
	if v, _ := g.Judge("/home/u/Documents/a.txt", oldTime(), 1); v != VerdictDenied {
		t.Fatalf("expected Documents denied, got %v", v)
	}
	// AppData 下的普通缓存是允许的。
	if v, _ := g.Judge("/home/u/AppData/Local/somecache/x.tmp", oldTime(), 1); v != VerdictOK {
		t.Fatalf("expected AppData cache OK, got %v", v)
	}
}

// ---- safety 前置加固：darwin 新增 OS 保护树 --------------------------------

func TestJudge_DeniesMacDocuments(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	// ~/Documents/ComfyUI/models 正是生成式图像桌面应用
	// 存放模型目录的位置。在 macOS 上必须像 Windows 已经做的那样
	// 予以拒绝。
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

// "Library/Mobile Documents"（iCloud）仍必须被拒绝——确认我们新增的
// "Documents" 守卫没有意外地遮蔽或别名化它。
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

// darwin 缓存中确实被允许的情况（针对上面 OS 目录树守卫的阴性对照）：
// ~/Library/Caches 下的普通缓存文件是允许的——该目录树
// 不受保护。（.gguf 本身由扩展名守卫单独拒绝，
// 这是文档中记录的"共享模型缓存"局限，见
// SCOPE_EXPANSION.md §4——不属于 OS 目录树问题。）
func TestJudge_MacCacheStillAllowed(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	if v, _ := g.Judge("/home/u/Library/Caches/llama.cpp/cache.bin", oldTime(), 1); v != VerdictOK {
		t.Fatalf("expected Library/Caches plain file allowed, got %v", v)
	}
	// 确认同一目录树内的 .gguf 被拒绝——但拒绝它的是
	// 扩展名守卫（模型权重），这是一个不同的、有意设计的
	// 守卫。这里明确记录了共享缓存清理的缺口。
	if v, _ := g.Judge("/home/u/Library/Caches/llama.cpp/x.gguf", oldTime(), 1); v != VerdictDenied {
		t.Fatalf("expected .gguf denied by extension guard, got %v", v)
	}
}

// ---- safety 前置加固：ProtectedNames 新增生图配置文件 --------------------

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

// 反例：相似但无关的文件名一定不能被一并扫入。
func TestJudge_AllowsNonProtectedGenImageFilenames(t *testing.T) {
	g := NewGuard(testEnv("darwin"), time.Now(), nil)
	// config.json 已经受保护；但 "my_config.txt" 或
	// "extra_models.yaml"（名字不同）一定不能受保护。
	for _, name := range []string{"my_config.txt", "extra_models.yaml", "readme.txt"} {
		p := filepath.FromSlash("/home/u/ComfyUI/" + name)
		if v, _ := g.Judge(p, oldTime(), 1); v == VerdictDenied {
			t.Fatalf("expected %s to be allowed (no exact match), got %v", name, v)
		}
	}
}

func oldTime() time.Time { return time.Now().Add(-72 * time.Hour) }
