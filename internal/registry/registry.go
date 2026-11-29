// Package registry 保存内置的 agent 定义，并解析本机上安装了哪些 agent。
//
// 它遵循 magpie 的 "数据结构 + 每个 agent 的构造函数 + Detected()"
// 模式。检测是以下条件的合取：agent 的 home 目录是否存在，和/或其二进制
// 是否在 PATH 上，和/或其桌面应用是否存在。
package registry

import (
	"os"
	"path/filepath"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// Agent 是 registry 对 domain.Agent 的视图，外加解析好的绝对 home 路径。
// 解析只在这里做一次，这样调用方就无需再展开 "~"。
type Agent struct {
	domain.Agent
	AbsHome string // 解析后的绝对 home 路径；未设置 home 时为 ""
}

// Registry 是一组内置 agent 的集合。它在构造完成后不可变，且可安全地并发使用。
type Registry struct {
	agents []*Agent
	byID   map[string]*Agent
}

// Builtins 返回内置的 agent 集合，其 home 目录根据 env 解析。
//
// 这里编码的缓存拓扑基于一份真实的 macOS 磁盘样本
// （见 ARCHITECTURE.md 附录 A）。每个 agent 只列出真正可清理或真正值得
// 呈现的组件 —— 受保护的配置和凭据文件在 Protected 中命名，因此绝不会被
// 提供清理。
func Builtins(env paths.Env) *Registry {
	var defs []domain.Agent
	defs = append(defs, claudeDef())
	defs = append(defs, codexDef())
	defs = append(defs, cursorDef())
	defs = append(defs, geminiDef())
	defs = append(defs, copilotDef())
	defs = append(defs, opencodeDef())
	// 系统级子系统被建模为 agent，从而流经同一套 scan/plan/clean
	// 流水线（见 ARCHITECTURE.md §6.3）。
	defs = append(defs, mcpDef())
	defs = append(defs, codegraphDef())
	defs = append(defs, depCacheDef())
	// 跨工具的本地模型权重层（策略 B：只测量 + 引导官方命令，绝不路径删除）。
	defs = append(defs, modelCacheDef())

	agents := make([]*Agent, 0, len(defs))
	byID := make(map[string]*Agent, len(defs))
	for _, d := range defs {
		a := &Agent{Agent: d}
		if d.Home != "" {
			a.AbsHome = env.Resolve(d.Home)
		}
		agents = append(agents, a)
		byID[d.ID] = a
	}
	return &Registry{agents: agents, byID: byID}
}

// All 返回显示顺序中的每一个内置 agent。
func (r *Registry) All() []*Agent { return r.agents }

// NewFromAgents 从一个已解析好的 agent 切片构建 Registry。
// 调用方负责为每个 agent 设置 AbsHome。
func NewFromAgents(agents []*Agent) *Registry {
	byID := make(map[string]*Agent, len(agents))
	for _, a := range agents {
		byID[a.ID] = a
	}
	return &Registry{agents: agents, byID: byID}
}

// Find 按 ID 或别名解析一个 agent。
func (r *Registry) Find(idOrAlias string) (*Agent, bool) {
	if a, ok := r.byID[idOrAlias]; ok {
		return a, true
	}
	for _, a := range r.agents {
		for _, al := range a.Aliases {
			if al == idOrAlias {
				return a, true
			}
		}
	}
	return nil, false
}

// Detected 报告某个 agent 是否已安装：其 home 目录存在，或其二进制在
// PATH 上，或其桌面应用已安装。
func (a *Agent) Detected(env paths.Env) bool {
	if a.AbsHome != "" {
		if fi, err := os.Stat(a.AbsHome); err == nil && fi.IsDir() {
			return true
		}
	}
	if a.Bin != "" && binOnPath(env, a.Bin) {
		return true
	}
	return desktopAppPresent(env, a.Desktop)
}

// Detected 返回看起来已安装的 agent，按显示顺序排列。
func (r *Registry) Detected(env paths.Env) []*Agent {
	var out []*Agent
	for _, a := range r.agents {
		if a.Detected(env) {
			out = append(out, a)
		}
	}
	return out
}

func binOnPath(env paths.Env, bin string) bool {
	names := []string{bin}
	if env.IsWindows() {
		names = []string{bin + ".exe", bin + ".cmd", bin + ".bat", bin}
	}
	pathEnv := env.Getenv("PATH")
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		for _, n := range names {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				return true
			}
		}
	}
	return false
}

func desktopAppPresent(env paths.Env, spec domain.DesktopAppSpec) bool {
	if env.OS == "darwin" && spec.MacApp != "" {
		for _, base := range []string{"/Applications", filepath.Join(env.Home, "Applications")} {
			if _, err := os.Stat(filepath.Join(base, spec.MacApp)); err == nil {
				return true
			}
		}
	}
	if env.IsWindows() && spec.WinLocalApp != "" {
		local := env.Getenv("LOCALAPPDATA")
		if local != "" {
			if _, err := os.Stat(filepath.Join(local, filepath.FromSlash(spec.WinLocalApp))); err == nil {
				return true
			}
		}
	}
	return false
}

// ---- 每个 agent 的定义 ---------------------------------------------------

func claudeDef() domain.Agent {
	return domain.Agent{
		ID: "claude", Name: "Claude Code", Icon: "Cd", Color: "#d97757",
		Aliases: []string{"claude-code", "claudecode"},
		Home:    "~/.claude", Bin: "claude",
		RunningProcessPrefixes: []string{"claude", "claude-code"},
		Desktop:                domain.DesktopAppSpec{MacApp: "Claude.app", MacBundleID: "com.anthropic.claudefordesktop", WinLocalApp: `Programs\claude`, WinMSIX: "AnthropicClaude"},
		Protected: []string{
			"settings.json", "settings.local.json", ".credentials.json",
			"keybindings.json", ".claude.json", "skills", "plugins/blocklist.json",
		},
		Components: []domain.AgentComponent{
			{
				ID: "projects", Label: "会话记录", Kind: domain.KindSession,
				Targets: []domain.Target{{
					ID: "projects", RelPath: "projects", Kind: domain.TargetContents,
					Risk: domain.RiskSensitive, AgeBy: "entry",
					Description: "历史会话记录（逐项目提供），删除后无法找回；最近 24h 的会被保护",
				}},
			},
			{
				ID: "cache", Label: "缓存", Kind: domain.KindOther,
				Targets: []domain.Target{{
					ID: "cache", RelPath: "cache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "运行缓存，删除后自动重建",
				}},
			},
			{
				ID: "shell-snapshots", Label: "Shell 快照", Kind: domain.KindTemp,
				Targets: []domain.Target{{
					ID: "shell-snapshots", RelPath: "shell-snapshots", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "shell 环境快照，可再生",
				}},
			},
			{
				ID: "telemetry", Label: "遥测", Kind: domain.KindLog,
				Targets: []domain.Target{{
					ID: "telemetry", RelPath: "telemetry", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "本地遥测数据",
				}},
			},
		},
	}
}

func codexDef() domain.Agent {
	return domain.Agent{
		ID: "codex", Name: "Codex", Icon: "Cx", Color: "#10a37f",
		Home: "~/.codex", Bin: "codex",
		RunningProcessPrefixes: []string{"codex", "codex app-server", "app-server-daemon"},
		Desktop:                domain.DesktopAppSpec{MacApp: "ChatGPT.app", MacBundleID: "com.openai.codex", WinLocalApp: `Programs\Codex`, WinMSIX: "OpenAI.Codex"},
		Protected:              []string{"config.toml", "auth.json", "skills"},
		Components: []domain.AgentComponent{
			{
				ID: "computer-use", Label: "Computer Use 缓存", Kind: domain.KindTemp,
				Targets: []domain.Target{{
					ID: "computer-use", RelPath: "computer-use", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, RunSafe: true,
					Description: "运行截图与操作缓存，删除后自动重建（运行中也可清）",
				}},
			},
			{
				ID: "plugins", Label: "插件缓存", Kind: domain.KindPlugin,
				Targets: []domain.Target{{
					ID: "plugins", RelPath: "plugins", Kind: domain.TargetContents,
					Risk: domain.RiskConfirm, Description: "插件市场缓存，下次启动重新拉取",
				}},
			},
			{
				ID: "sessions", Label: "会话记录", Kind: domain.KindSession,
				Targets: []domain.Target{{
					ID: "sessions", RelPath: "sessions", Kind: domain.TargetContents,
					Risk: domain.RiskSensitive, AgeBy: "entry",
					Description: "会话记录，删除后无法找回",
				}},
			},
		},
	}
}

func cursorDef() domain.Agent {
	return domain.Agent{
		ID: "cursor", Name: "Cursor", Icon: "Cu", Color: "#4b8bbe",
		Home: "~/.cursor", Bin: "cursor",
		RunningProcessPrefixes: []string{"cursor", "Cursor"},
		Desktop:                domain.DesktopAppSpec{MacApp: "Cursor.app", WinLocalApp: `Programs\cursor`},
		Protected:              []string{"extensions"},
		Components: []domain.AgentComponent{
			{
				ID: "computer-use-sidecar", Label: "Computer Use Sidecar", Kind: domain.KindTemp,
				Targets: []domain.Target{{
					ID: "cus", RelPath: "computer-use-sidecar", Kind: domain.TargetDirectory,
					Risk: domain.RiskSafe, Description: "sidecar 运行缓存，可再生",
				}},
			},
			{
				ID: "projects", Label: "工作区记录", Kind: domain.KindSession,
				Targets: []domain.Target{{
					ID: "projects", RelPath: "projects", Kind: domain.TargetContents,
					Risk: domain.RiskSensitive, AgeBy: "entry",
					Description: "工作区/会话记录，删除后无法找回",
				}},
			},
			{
				ID: "skills-cursor", Label: "Skill 运行缓存", Kind: domain.KindSkill,
				Targets: []domain.Target{{
					ID: "skills-cursor", RelPath: "skills-cursor", Kind: domain.TargetContents,
					Risk: domain.RiskRegret, Description: "skill 运行缓存，可再生但需重新索引",
				}},
			},
		},
	}
}

func geminiDef() domain.Agent {
	return domain.Agent{
		ID: "gemini", Name: "Gemini CLI", Icon: "Ge", Color: "#4285f4",
		Home: "~/.gemini", Bin: "gemini",
		RunningProcessPrefixes: []string{"gemini"},
		Protected:              []string{"settings.json", "oauth_creds.json", "skills"},
		Components: []domain.AgentComponent{
			{
				ID: "cache", Label: "缓存", Kind: domain.KindOther,
				Targets: []domain.Target{{
					ID: "cache", RelPath: "cache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "运行缓存，自动重建",
				}},
			},
			{
				ID: "tmp", Label: "临时文件", Kind: domain.KindTemp,
				Targets: []domain.Target{{
					ID: "tmp", RelPath: "tmp", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, RunSafe: true, Description: "临时文件",
				}},
			},
		},
	}
}

func copilotDef() domain.Agent {
	return domain.Agent{
		ID: "copilot", Name: "GitHub Copilot", Icon: "Co", Color: "#8957e5",
		Home: "~/.copilot", Bin: "copilot",
		RunningProcessPrefixes: []string{"copilot"},
		Protected:              []string{"hosts.json"},
		Components: []domain.AgentComponent{
			{
				ID: "cache", Label: "缓存", Kind: domain.KindOther,
				Targets: []domain.Target{{
					ID: "cache", RelPath: "cache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "运行缓存，自动重建",
				}},
			},
		},
	}
}

// opencode 被建模为一个 agent：即便它已不存在，其遗留的 home 目录仍会被
// 呈现出来 —— 即"孤儿目录"情形（ARCHITECTURE.md §3A）。当 home 存在但
// 二进制不存在时，扫描器将其标记为 orphan。
func opencodeDef() domain.Agent {
	return domain.Agent{
		ID: "opencode", Name: "OpenCode", Icon: "Oc", Color: "#e8954a",
		Aliases: []string{"opencode", "opencode-desktop"},
		Home:    "~/.config/opencode", Bin: "opencode",
		RunningProcessPrefixes: []string{"opencode", "ai.opencode"},
		Protected:              []string{"config.json", "auth.json"},
		Components: []domain.AgentComponent{
			{
				ID: "whole", Label: "缓存目录", Kind: domain.KindOther,
				Targets: []domain.Target{{
					ID: "whole", RelPath: "", Kind: domain.TargetDirectory,
					Risk: domain.RiskSafe, Description: "若 agent 已卸载，可整目录回收",
				}},
			},
		},
	}
}

// mcp 建模跨 agent 的 MCP 子系统：MCP server 在启动时拉取的 npx/uv
// 临时包。它被多个 agent 共享，因此删除它会让这些 server 在下次启动时
// 重新下载。
func mcpDef() domain.Agent {
	return domain.Agent{
		ID: "mcp", Name: "MCP 依赖缓存", Icon: "M", Color: "#007aff",
		Home: "~/.npm",
		Components: []domain.AgentComponent{
			{
				ID: "npx", Label: "npx 临时包", Kind: domain.KindMCP,
				Targets: []domain.Target{{
					ID: "npx", RelPath: "_npx", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "MCP server 用 npx 启动时缓存的包，删除后下次启动重新下载",
				}},
			},
		},
	}
}

func codegraphDef() domain.Agent {
	return domain.Agent{
		ID: "codegraph", Name: "CodeGraph 索引", Icon: "G", Color: "#6b7280",
		Home: "~/.codegraph",
		Components: []domain.AgentComponent{
			{
				ID: "index", Label: "索引缓存", Kind: domain.KindCodegraph,
				Targets: []domain.Target{{
					ID: "index", RelPath: "", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "代码索引缓存，删除后下次打开重新构建",
				}},
			},
		},
	}
}

// depCache 建模共享的依赖工具缓存。它们是最大的可回收池，但受到保护：
// 某个 agent 的 MCP 可能复用它们，因此打标器会基于复用情况上调风险
// （ARCHITECTURE.md §6.3）。
func depCacheDef() domain.Agent {
	return domain.Agent{
		ID: "depcache", Name: "依赖工具缓存", Icon: "D", Color: "#9aa0a6",
		Home: "~",
		Components: []domain.AgentComponent{
			{
				ID: "npm", Label: "npm 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "cacache", RelPath: "~/.npm/_cacache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "npm 包缓存，删除后按需重新下载",
				}, {
					ID: "npm-logs", RelPath: "~/.npm/_logs", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "npm 运行日志，删除后按需重新生成",
				}},
			},
			{
				ID: "uv", Label: "uv 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "uv", RelPath: "~/.cache/uv", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "uv/pip 包缓存；很多 Python MCP server 用它启动",
				}, {
					ID: "uv-logs", RelPath: "~/.cache/uv/_logs", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "uv 运行日志",
				}},
			},
			{
				ID: "pnpm", Label: "pnpm 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "pnpm-store", RelPath: "Library/Caches/pnpm", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "pnpm 依赖缓存和 store；删除后按需重新安装",
				}},
			},
			{
				ID: "yarn", Label: "Yarn 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "yarn-cache", RelPath: "Library/Caches/Yarn", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Yarn 缓存，删除后按需重新安装",
				}, {
					ID: "yarn-berry-cache", RelPath: ".yarn/berry/cache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Yarn Berry 缓存，删除后按需重新构建",
				}},
			},
			{
				ID: "bun", Label: "Bun 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "bun-cache", RelPath: ".bun/install/cache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Bun 缓存，删除后按需重新构建",
				}},
			},
			{
				ID: "cargo", Label: "Cargo 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "cargo-registry-cache", RelPath: ".cargo/registry/cache", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Cargo  registry 缓存，删除后按需重新下载",
				}, {
					ID: "cargo-registry-src", RelPath: ".cargo/registry/src", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Cargo 源码缓存，删除后按需重新下载",
				}, {
					ID: "cargo-git-checkouts", RelPath: ".cargo/git/checkouts", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Cargo git checkouts 缓存，删除后按需重新克隆",
				}},
			},
			{
				ID: "go-build", Label: "go-build 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "go-build", RelPath: "Library/Caches/go-build", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Go build 缓存，删除后按需重新 build",
				}},
			},
			{
				ID: "pip", Label: "pip 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "pip-cache", RelPath: "Library/Caches/pip", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "pip 包缓存，删除后按需重新下载",
				}, {
					ID: "uv", RelPath: "~/.cache/uv", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "uv/pip 包缓存；很多 Python MCP server 用它启动",
				}},
			},
			{
				ID: "xcode-deriveddata", Label: "Xcode DerivedData", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "deriveddata", RelPath: "Library/Developer/Xcode/DerivedData", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Xcode 编译缓存，删除后按需重新编译",
				}, {
					ID: "xcode-caches", RelPath: "Library/Caches/com.apple.dt.Xcode", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Xcode 附加缓存，删除后按需重新生成",
				}},
			},
			{
				ID: "playwright", Label: "Playwright 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "ms-playwright", RelPath: "Library/Caches/ms-playwright", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "Playwright 浏览器缓存，删除后按需重新启动浏览器",
				}},
			},
		},
	}
}

// modelCache 建模跨工具的本地模型权重 / 共享 blob 层（策略 B：measure-only）。
//
// 它们是磁盘上最大的可回收池，但**绝不经路径删除**：Ollama 的 blobs/manifests 有
// digest 索引且被多 tag 共享，HF 的 hub 用硬链接跨仓库共享 blob —— 手删会破坏
// 索引或误删保留模型。因此每个组件都是 RiskMeasureOnly：本体只做只读测量 +
// 在 UI 里引导官方命令（ollama rm / hf cache rm），由用户在终端自行执行。
//
// Home 为 "~"：这些是跨工具的缓存层，没有单一的应用 home；每个组件用绝对
// RelPath（"~/..."）定位。HF 的 hub 用 TargetContents 逐仓库呈现体积，便于
// 用户判断哪个模型占得最多（但不提供删除）。
func modelCacheDef() domain.Agent {
	return domain.Agent{
		ID: "modelcache", Name: "模型权重", Icon: "M", Color: "#5f6a85",
		Home: "~",
		Components: []domain.AgentComponent{
			{
				ID: "ollama", Label: "Ollama 模型", Kind: domain.KindModel,
				Targets: []domain.Target{{
					ID: "models", RelPath: "~/.ollama/models", Kind: domain.TargetContents,
					Risk:        domain.RiskMeasureOnly,
					Description: "本地模型权重（blobs/manifests）。只测量、不删除：请用 `ollama rm <model>` 清理，手删会破坏 digest 索引",
				}},
			},
			{
				ID: "lmstudio", Label: "LM Studio 模型", Kind: domain.KindModel,
				Targets: []domain.Target{{
					ID: "models", RelPath: "~/.cache/lm-studio", Kind: domain.TargetContents,
					Risk:        domain.RiskMeasureOnly,
					Description: "LM Studio 模型与 KV 缓存。只测量、不删除：请在 LM Studio 应用内管理",
				}},
			},
			{
				ID: "hf", Label: "Hugging Face Hub", Kind: domain.KindModel,
				Targets: []domain.Target{{
					ID: "hub", RelPath: "~/.cache/huggingface/hub", Kind: domain.TargetContents,
					Risk:        domain.RiskMeasureOnly,
					Description: "HF 模型缓存（跨仓库硬链接共享 blob）。只测量、不删除：请用 `hf cache rm` 清理，之后 `hf cache prune` 清孤立数据",
				}},
			},
			{
				ID: "omlx", Label: "oMLX 模型 (Mac)", Kind: domain.KindModel,
				Targets: []domain.Target{{
					ID: "cache", RelPath: "~/.omlx/cache", Kind: domain.TargetContents,
					Risk:        domain.RiskMeasureOnly,
					Description: "oMLX 缓存（曾观测到数十 GB）。只测量、不删除：请在 oMLX 内管理",
				}},
			},
		},
	}
}
