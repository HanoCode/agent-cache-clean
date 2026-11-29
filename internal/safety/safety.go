// Package safety 施加不可协商的删除守卫：symlink 监狱、受保护 basename、
// 受保护扩展名、OS 级受保护目录树，以及新近度守卫。
//
// 这里的所有逻辑都是纯的、无副作用的，因此可以被穷尽式单元测试 ——
// 本包里的一个 bug 就是数据丢失 bug，不是外观问题。
// executor 在删除任何东西之前必须先咨询 SafetyGuard。
package safety

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// ProtectedNames 是无论出现在哪里都强制保护的 basename。删除其中之一会让用户
// 失去凭证、登录状态或配置。它们取自 cleanzo 与 390 趋同的 blocklist。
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

	// 生成图片工具的配置。这些是 ComfyUI、A1111 及同类工具的 model-path /
	// output-path 声明；删除其中之一会悄悄破坏一套手工调好的配置
	// （被重定向的模型目录、自定义输出）。
	// 它们与上面的 config.toml / config.json 属于同一类别。
	"extra_model_paths.yaml": true,
	"config.txt":             true,
	"ui_config.json":         true,
}

// ProtectedExtensions 是属于模型权重或其他替换代价高昂的二进制的文件扩展名。
// 删除其中之一可能让用户付出数十 GB 的重新下载代价。取自 c-ai- 与 390。
var ProtectedExtensions = map[string]bool{
	".safetensors": true,
	".ckpt":        true,
	".pt":          true,
	".pth":         true,
	".onnx":        true,
	".gguf":        true,
	// ".bin" 刻意不在这里：作为通用缓存二进制，它太常见了。c-ai-/390 保护它，
	// 但把它限定在模型目录内比全局扩展名 block 更安全。模型目录 target 会
	// 把自己标为 RiskProtected。
}

// Recency 是"先别动它，用户可能还在里面工作"的时间窗口。
// 修改时间比这更近的东西都被视为活跃。cleanzo 用 24h，我们沿用同一个值。
const Recency = 24 * time.Hour

// Verdict 是判定一条路径的结论。
type Verdict int

const (
	// VerdictOK 表示该路径通过了每一道守卫，可以继续。
	VerdictOK Verdict = iota
	// VerdictDenied 表示该路径被强制保护，在任何 policy 下都不得触碰。
	VerdictDenied
	// VerdictNeedsReview 表示该路径虽未被强制保护，但足够新近，不应被预选；
	// 用户仍可显式选择加入。
	VerdictNeedsReview
)

// Guard 是可复用的安全判定器。每次扫描构造一个；它对并发使用是安全的，
// 因为它不持有任何可变状态。
type Guard struct {
	env   paths.Env
	now   time.Time
	extra []string // 额外的受保护绝对路径（用户排除规则）
}

// NewGuard 构建一个 Guard。extra 是额外的受保护绝对路径列表
// （用户的自定义排除规则，例如 ~/.ssh、~/Documents）。
func NewGuard(env paths.Env, now time.Time, extra []string) *Guard {
	resolved := make([]string, 0, len(extra))
	for _, p := range extra {
		resolved = append(resolved, env.Resolve(p))
	}
	return &Guard{env: env, now: now, extra: resolved}
}

// IsSymlinkJailBroken 遍历从 root 到 candidate 的父目录的整条链，报告其中
// 任何一段是否是符号链接（或在 Windows 上是 junction / mount point）。
//
// 这就是 cx-clear 的精确规则：最后一个条目自身可以是链接（删除一个链接只会
// 删除该链接本身，这是安全的），但从 root 向下直到最后一个条目的父目录，
// 遍历路径上的每一段都必须不含链接。如果中间某段是链接，我们就无法知道删除
// 实际会落在何处，因此该路径被关进监狱。
//
// isLink 是注入的，以便测试可以在不创建真实 symlink 的情况下模拟链接拓扑。
func IsSymlinkJailBroken(root, candidate string, isLink func(string) (bool, error)) (bool, error) {
	root = filepath.Clean(root)
	cand := filepath.Clean(candidate)

	if !strings.HasPrefix(cand, root) {
		// 候选项完全在扫描根之外。视为越狱 ——
		// 作为一条硬性不变量，我们拒绝在根之外操作。
		return true, nil
	}

	// 从 root 向下遍历严格高于最后一个条目的所有祖先。
	rel, err := filepath.Rel(root, cand)
	if err != nil {
		return true, err
	}
	if rel == "." {
		return false, nil // 候选项就是 root 本身；无需遍历
	}
	segs := strings.Split(filepath.ToSlash(rel), "/")

	cur := root
	// 在最后一段之前停止：最后一个条目自身的链接状态不会把它关进监狱。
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

// Judge 把所有与路径无关的守卫施加到一个候选项路径及其元数据上，
// 返回裁决和给人看的原因。
//
// 它刻意不运行 symlink 监狱（那需要通过 isLink 做磁盘 I/O）；请单独调用
// IsSymlinkJailBroken 并合并结果。这使 Judge 足够廉价，可以对每个候选项运行，
// 同时让这个 I/O 密集的检查保持可测试、可跳过。
func (g *Guard) Judge(absPath string, modTime time.Time, size int64) (Verdict, string) {
	base := filepath.Base(absPath)

	// 1. 受保护 basename —— 凭证、密钥、配置。
	if ProtectedNames[strings.ToLower(base)] {
		return VerdictDenied, "受保护文件名：" + base
	}

	// 2. 受保护扩展名 —— 模型权重。
	if ProtectedExtensions[strings.ToLower(filepath.Ext(base))] {
		return VerdictDenied, "受保护模型文件：" + base
	}

	// 3. 用户排除规则。
	for _, x := range g.extra {
		if g.env.Within(x, absPath) {
			return VerdictDenied, "用户排除规则：" + x
		}
	}

	// 4. OS 级受保护目录树。
	if g.deniedByOSTree(absPath) {
		return VerdictDenied, "系统保护目录"
	}

	// 5. 新近度守卫 —— 不被拒绝，但不得被预选。
	if g.now.Sub(modTime) < Recency {
		return VerdictNeedsReview, "最近 24 小时内修改过，可能是进行中的工作"
	}

	return VerdictOK, ""
}

// deniedByOSTree 报告 absPath 是否落在某个绝不可触碰的按 OS 目录树下。
// 这些就是 cleanzo 强制保护的目录树。
func (g *Guard) deniedByOSTree(absPath string) bool {
	home := g.env.Home

	// 跨平台：SSH 与 GnuPG 在每个 OS 上都是神圣不可侵犯的。
	for _, sacred := range []string{".ssh", ".gnupg"} {
		if g.env.Within(filepath.Join(home, sacred), absPath) {
			return true
		}
	}

	if g.env.OS == "darwin" {
		// macOS：钥匙串、iCloud/Mobile Documents、CloudStorage、Mail、
		// Messages。CloudStorage 在上游有专门的原因 —— 其中包括仅在线占位文件：
		// 移入废纸篓不会释放任何空间，还会把它从云端删除。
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

		// 用户内容目录树。Windows 强制保护这些（见下），但 macOS 历史上没有，
		// 而生成图片桌面应用现在会把模型目录锚定在这里
		// （例如 ~/Documents/ComfyUI/models）。一次因为 bug 走进 ~/Documents 的扫描
		// 就是数据丢失 bug，因此我们对称地与 Windows 一起保护这些内容目录树。
		// Pictures 与 Movies 因同样的原因也被包含：它们是纯用户媒体，
		// 没有任何正当的缓存角色。
		//
		// 注意：上面的 "Library/Mobile Documents"（iCloud）与这里保护的裸
		// "Documents" 是不同的路径。
		for _, t := range []string{
			"Documents", "Pictures", "Movies",
		} {
			if g.env.Within(filepath.Join(home, t), absPath) {
				return true
			}
		}

		// 沙箱应用容器（~/Library/Containers/<bundle-id>/）与共享容器
		// （~/Library/Group Containers/）。沙箱应用把登录状态、偏好设置和本地文档
		// 保存在自己的容器内，因此移入废纸篓会悄悄破坏该应用或丢失用户数据。
		// 带模型的沙箱应用（例如 Draw Things）刻意不被注册为清理目标 ——
		// 正是这道守卫让那种拒绝成为结构性的，而非一种约定。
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
		// Windows：绝不走进大的用户 profile 目录树。
		for _, t := range []string{
			"Documents", "Desktop", "Pictures", "Music", "Videos",
		} {
			if g.env.Within(filepath.Join(home, t), absPath) {
				return true
			}
		}
		// AppData 根是扫描领地，但 Crypto / credentials 的角落是禁区。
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
