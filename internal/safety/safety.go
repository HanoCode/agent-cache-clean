// Package safety enforces the non-negotiable deletion guards: the symlink
// jail, protected basenames, protected extensions, OS-level protected
// trees, and the recency guard.
//
// Everything here is pure and side-effect free so it can be exhaustively
// unit-tested — a bug in this package is a data-loss bug, not a cosmetic
// one. The executor MUST consult SafetyGuard before deleting anything.
package safety

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// ProtectedNames are basenames that are force-protected wherever they
// appear. Deleting one would cost the user credentials, sign-in state, or
// configuration. Drawn from the convergent blocklists in cleanzo and 390.
var ProtectedNames = map[string]bool{
	".credentials.json":          true,
	"credentials.json":           true,
	"auth.json":                  true,
	"oauth_creds.json":           true,
	"google_accounts.json":       true,
	"settings.json":              true,
	"settings.local.json":        true,
	"config.toml":                true,
	"config.json":                true,
	".claude.json":               true,
	"claude_desktop_config.json": true,
	"mcp.json":                   true,
	"mcp_config.json":            true,
	"keybindings.json":           true,
	"agents.md":                  true,
	"claude.md":                  true,
	"gemini.md":                  true,
	"id_ed25519":                 true,
	"id_ed25519.pub":             true,
	"id_rsa":                     true,
	"credentials":                true,
	"secrets":                    true,
	".env":                       true,

	// Generative-image tool configs. These are the model-path / output-path
	// declarations for ComfyUI, A1111 and friends; deleting one silently
	// breaks a hand-tuned setup (redirected model dirs, custom output).
	// Same class as config.toml / config.json above.
	"extra_model_paths.yaml": true,
	"config.txt":             true,
	"ui_config.json":         true,
}

// ProtectedExtensions are file extensions that are model weights or other
// expensive-to-replace binaries. Deleting one may cost tens of GB of
// re-download. Drawn from c-ai- and 390.
var ProtectedExtensions = map[string]bool{
	".safetensors": true,
	".ckpt":        true,
	".pt":          true,
	".pth":         true,
	".onnx":        true,
	".gguf":        true,
	// ".bin" is deliberately NOT here: it is far too common as a generic
	// cache binary. c-ai-/390 protect it, but scoping it to model dirs is
	// safer than a global extension block. Model-dir targets mark
	// themselves RiskProtected instead.
}

// Recency is the "leave it alone, the user may still be in it" window.
// Anything modified more recently than this is treated as active. cleanzo
// uses 24h; we adopt the same.
const Recency = 24 * time.Hour

// Verdict is the outcome of judging one path.
type Verdict int

const (
	// VerdictOK means the path passed every guard and may proceed.
	VerdictOK Verdict = iota
	// VerdictDenied means the path is force-protected and must not be
	// touched under any policy.
	VerdictDenied
	// VerdictNeedsReview means the path is not force-protected but is
	// recent enough that it should not be pre-selected; the user may still
	// opt in explicitly.
	VerdictNeedsReview
)

// Guard is the reusable safety oracle. Construct one per scan; it is safe
// for concurrent use because it holds no mutable state.
type Guard struct {
	env   paths.Env
	now   time.Time
	extra []string // additional protected absolute paths (user exclusion rules)
}

// NewGuard builds a Guard. extra is a list of additional protected absolute
// paths (the user's custom exclusion rules, e.g. ~/.ssh, ~/Documents).
func NewGuard(env paths.Env, now time.Time, extra []string) *Guard {
	resolved := make([]string, 0, len(extra))
	for _, p := range extra {
		resolved = append(resolved, env.Resolve(p))
	}
	return &Guard{env: env, now: now, extra: resolved}
}

// IsSymlinkJailBroken walks the chain from root to the PARENT of candidate
// and reports whether any segment is a symbolic link (or, on Windows, a
// junction / mount point).
//
// This is cx-clear's precise rule: the FINAL entry may itself be a link
// (deleting a link removes only the link, which is safe), but every segment
// on the traversal path from root down to the final entry's parent must be
// link-free. If an intermediate segment is a link, we cannot know where the
// delete would actually land, so the path is jailed.
//
// isLink is injected so tests can simulate link topologies without creating
// real symlinks.
func IsSymlinkJailBroken(root, candidate string, isLink func(string) (bool, error)) (bool, error) {
	root = filepath.Clean(root)
	cand := filepath.Clean(candidate)

	if !strings.HasPrefix(cand, root) {
		// Candidate is outside the scan root entirely. Treat as broken —
		// we refuse to operate outside our root as a hard invariant.
		return true, nil
	}

	// Walk every ancestor strictly above the final entry, from root down.
	rel, err := filepath.Rel(root, cand)
	if err != nil {
		return true, err
	}
	if rel == "." {
		return false, nil // candidate IS root; no traversal
	}
	segs := strings.Split(filepath.ToSlash(rel), "/")

	cur := root
	// Stop before the last segment: the final entry's own link status does
	// not jail it.
	for _, seg := range segs[:len(segs)-1] {
		cur = filepath.Join(cur, seg)
		link, err := isLink(cur)
		if err != nil {
			return true, err
		}
		if link {
			return true, nil
		}
	}
	return false, nil
}

// Judge applies every path-independent guard to a candidate path and its
// metadata, returning the verdict and a human reason.
//
// It deliberately does NOT run the symlink jail (which needs disk I/O via
// isLink); call IsSymlinkJailBroken separately and combine. This keeps
// Judge cheap enough to run on every candidate while keeping the I/O-heavy
// check testable and skippable.
func (g *Guard) Judge(absPath string, modTime time.Time, size int64) (Verdict, string) {
	base := filepath.Base(absPath)

	// 1. Protected basenames — credentials, keys, configs.
	if ProtectedNames[strings.ToLower(base)] {
		return VerdictDenied, "受保护文件名：" + base
	}

	// 2. Protected extensions — model weights.
	if ProtectedExtensions[strings.ToLower(filepath.Ext(base))] {
		return VerdictDenied, "受保护模型文件：" + base
	}

	// 3. User exclusion rules.
	for _, x := range g.extra {
		if g.env.Within(x, absPath) {
			return VerdictDenied, "用户排除规则：" + x
		}
	}

	// 4. OS-level protected trees.
	if g.deniedByOSTree(absPath) {
		return VerdictDenied, "系统保护目录"
	}

	// 5. Recency guard — not denied, but must not be pre-selected.
	if g.now.Sub(modTime) < Recency {
		return VerdictNeedsReview, "最近 24 小时内修改过，可能是进行中的工作"
	}

	return VerdictOK, ""
}

// deniedByOSTree reports whether absPath falls under a per-OS tree that must
// never be touched. These are the trees cleanzo force-protects.
func (g *Guard) deniedByOSTree(absPath string) bool {
	home := g.env.Home

	// Cross-platform: SSH and GnuPG are sacred on every OS.
	for _, sacred := range []string{".ssh", ".gnupg"} {
		if g.env.Within(filepath.Join(home, sacred), absPath) {
			return true
		}
	}

	if g.env.OS == "darwin" {
		// macOS: keychains, iCloud/Mobile Documents, CloudStorage, Mail,
		// Messages. CloudStorage gets a special reason upstream — among
		// these are online-only placeholders: trashing one frees nothing
		// and deletes it from the cloud.
		for _, t := range []string{
			"Library/Keychains",
			"Library/Mobile Documents",
			"Library/CloudStorage",
			"Library/Mail",
			"Library/Messages",
		} {
			if g.env.Within(filepath.Join(home, filepath.FromSlash(t)), absPath) {
				return true
			}
		}

		// User content trees. Windows force-protects these (below) but macOS
		// historically did not, and generative-image desktop apps now anchor
		// model dirs here (e.g. ~/Documents/ComfyUI/models). A scan that
		// walked into ~/Documents on a bug would be a data-loss bug, so we
		// protect the content trees symmetrically with Windows. Pictures and
		// Movies are included for the same reason: they are pure user media
		// with no legitimate cache role.
		//
		// Note: "Library/Mobile Documents" (iCloud) above is a DIFFERENT
		// path from the bare "Documents" guarded here.
		for _, t := range []string{
			"Documents", "Pictures", "Movies",
		} {
			if g.env.Within(filepath.Join(home, t), absPath) {
				return true
			}
		}

		// Sandboxed-app containers (~/Library/Containers/<bundle-id>/) and
		// shared containers (~/Library/Group Containers/). Sandboxed apps
		// keep sign-in state, preferences, and local documents inside their
		// container, so trashing into one silently breaks the app or loses
		// the user's data. Model-bearing sandboxed apps (e.g. Draw Things)
		// are intentionally NOT registered as clean targets — this guard is
		// what makes that refusal structural rather than a convention.
		for _, t := range []string{
			"Library/Containers",
			"Library/Group Containers",
		} {
			if g.env.Within(filepath.Join(home, filepath.FromSlash(t)), absPath) {
				return true
			}
		}
	}

	if g.env.IsWindows() {
		// Windows: never roam into the big user-profile trees.
		for _, t := range []string{
			"Documents", "Desktop", "Pictures", "Music", "Videos",
		} {
			if g.env.Within(filepath.Join(home, t), absPath) {
				return true
			}
		}
		// AppData roots are the scan territory, but the Crypto/credentials
		// corners are off-limits.
		for _, t := range []string{
			`AppData\Roaming\Microsoft\Crypto`,
			`AppData\Local\Microsoft\Credentials`,
		} {
			if g.env.Within(filepath.Join(home, t), absPath) {
				return true
			}
		}
	}

	return false
}
