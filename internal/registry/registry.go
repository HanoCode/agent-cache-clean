// Package registry holds the built-in agent definitions and resolves which
// agents are installed on this machine.
//
// It follows magpie's "data struct + per-agent constructor + Detected()"
// pattern. Detection is the conjunction of: does the agent's home exist,
// and/or is its binary on PATH, and/or is its desktop app present.
package registry

import (
	"os"
	"path/filepath"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// Agent is the registry's view of a domain.Agent plus the resolved absolute
// home. Resolution is done once, here, so callers never re-expand "~".
type Agent struct {
	domain.Agent
	AbsHome string // absolute resolved home; "" if home is not set
}

// Registry is a set of built-in agents. It is immutable after construction
// and safe for concurrent use.
type Registry struct {
	agents []*Agent
	byID   map[string]*Agent
}

// Builtins returns the built-in agent set, with homes resolved against env.
//
// The cache topology encoded here is grounded in a real macOS disk sample
// (see ARCHITECTURE.md appendix A). Each agent lists only components that
// are genuinely cleanable or genuinely worth surfacing — protected config
// and credential files are named in Protected so they are never offered.
func Builtins(env paths.Env) *Registry {
	var defs []domain.Agent
	defs = append(defs, claudeDef())
	defs = append(defs, codexDef())
	defs = append(defs, cursorDef())
	defs = append(defs, geminiDef())
	defs = append(defs, copilotDef())
	defs = append(defs, opencodeDef())
	// System-level subsystems are modeled as agents so they flow through
	// the same scan/plan/clean pipeline (see ARCHITECTURE.md §6.3).
	defs = append(defs, mcpDef())
	defs = append(defs, codegraphDef())
	defs = append(defs, depCacheDef())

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

// All returns every built-in agent in display order.
func (r *Registry) All() []*Agent { return r.agents }

// Agents is an alias for All, provided for plugin.Registry compatibility.
func (r *Registry) Agents() []*Agent { return r.agents }

// NewFromAgents builds a Registry from an already-resolved agent slice.
// Used by the plugin system to assemble merged definitions. The caller
// is responsible for setting AbsHome on each agent.
func NewFromAgents(agents []*Agent) *Registry {
	byID := make(map[string]*Agent, len(agents))
	for _, a := range agents {
		byID[a.ID] = a
	}
	return &Registry{agents: agents, byID: byID}
}

// Find resolves an agent by ID or alias.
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

// Detected reports whether an agent is installed: its home directory
// exists, or its binary is on PATH, or its desktop app is installed.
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

// Detected returns the agents that appear installed, in display order.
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

// ---- per-agent definitions -----------------------------------------------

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

// opencode is modeled as an agent whose absence still surfaces a leftover
// home — the "orphan directory" case (ARCHITECTURE.md §3A). The scanner
// marks it an orphan when the home exists but the binary does not.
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

// mcp models the cross-agent MCP subsystem: the npx/uv temp packages that
// MCP servers pull at startup. Shared by multiple agents, so deleting it
// makes those servers re-download on next start.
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

// depCache models the shared dependency-tool caches. These are the largest
// reclaimable pool but are guarded: an agent's MCP may reuse them, so the
// tagger raises reuse-based risk (ARCHITECTURE.md §6.3).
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
				}},
			},
			{
				ID: "uv", Label: "uv 缓存", Kind: domain.KindDepCache,
				Targets: []domain.Target{{
					ID: "uv", RelPath: "~/.cache/uv", Kind: domain.TargetContents,
					Risk: domain.RiskSafe, Description: "uv/pip 包缓存；很多 Python MCP server 用它启动",
				}},
			},
		},
	}
}
