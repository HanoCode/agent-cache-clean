package plugin

import (
	"fmt"
	"path/filepath"
	"sort"
	"sync"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	registry "github.com/HanoCode/agent-cache-clean/internal/registry"
)

// Registry 聚合内置插件和声明式插件，对它们进行校验，并为扫描器生成一个
// 合并后的 agent 集合。
//
// 安全不变量：后加入的插件可以添加 agent 或添加 target，但绝不能削弱已有
// target 的风险等级（例如把 protected/sensitive 变成 safe），绝不能删除
// protected 条目，也绝不能绕过 OS/安全闸门（无论如何，这些都在下游的
// safety/policy 中强制执行）。
type Registry struct {
	mu       sync.RWMutex
	plugins  []Plugin
	statuses []Status
}

// New 创建一个空的插件 registry。
func New() *Registry { return &Registry{} }

// AddPlugin 注册一个插件，但不合成 ok 状态。那些自行提供每个插件 Status 的
// 调用方（例如已安装插件的加载器）使用它，以避免该插件在 Statuses() 中被
// 重复计数。
func (r *Registry) AddPlugin(p Plugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins = append(r.plugins, p)
}

// Add 注册一个插件。在 Build 之前调用是安全的。
func (r *Registry) Add(p Plugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins = append(r.plugins, p)
	st := Status{Manifest: p.Manifest(), State: "ok"}
	for _, a := range p.Agents(paths.Env{}) {
		st.Agents = append(st.Agents, a.ID)
	}
	r.statuses = append(r.statuses, st)
}

// AddStatus 记录一个加载状态（例如某个声明式文件加载失败）。
func (r *Registry) AddStatus(s Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statuses = append(r.statuses, s)
}

// Statuses 返回所见每个插件/文件的加载状态。
func (r *Registry) Statuses() []Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Status, len(r.statuses))
	copy(out, r.statuses)
	return out
}

// Plugins 返回已加载的插件。
func (r *Registry) Plugins() []Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Plugin, len(r.plugins))
	copy(out, r.plugins)
	return out
}

// Build 把所有插件合并为一个扫描器可消费的、已解析的 registry.Registry。
// 后加入的插件按 agent ID 覆盖先前的，但合并是只收紧的：风险只能升高，
// protected 条目只能被添加，绝不会被删除或削弱。
func (r *Registry) Build(env paths.Env) *registry.Registry {
	r.mu.RLock()
	plugins := make([]Plugin, len(r.plugins))
	copy(plugins, r.plugins)
	r.mu.RUnlock()

	// 按 agent ID 合并。顺序：先前的插件作为基底，后来的进行覆盖/收紧。
	merged := map[string]domain.Agent{}
	order := []string{}
	for _, p := range plugins {
		for _, ag := range p.Agents(env) {
			if existing, ok := merged[ag.ID]; ok {
				merged[ag.ID] = tightenMerge(existing, ag)
			} else {
				order = append(order, ag.ID)
				merged[ag.ID] = ag
			}
		}
	}

	agents := make([]*registry.Agent, 0, len(order))
	for _, id := range order {
		ag := merged[id]
		a := &registry.Agent{Agent: ag}
		if ag.Home != "" {
			a.AbsHome = env.Resolve(ag.Home)
		}
		agents = append(agents, a)
	}
	return registry.NewFromAgents(agents)
}

// tightenMerge 将 overlay 合并到 base 之上。overlay 可以添加 component/target，
// 也可以让某个 target 更加严格（风险更高），但它不能让 target 变得更宽松，
// 也不能删除 protected 条目。
func tightenMerge(base, overlay domain.Agent) domain.Agent {
	out := base
	// 标识字段：若 overlay 设置了展示用元数据，则以 overlay 为准。
	if overlay.Name != "" {
		out.Name = overlay.Name
	}
	if overlay.Color != "" {
		out.Color = overlay.Color
	}
	if overlay.Icon != "" {
		out.Icon = overlay.Icon
	}
	if overlay.Bin != "" {
		out.Bin = overlay.Bin
	}
	if overlay.Home != "" {
		out.Home = overlay.Home
	}

	// Components：按 component ID 合并。
	compIdx := map[string]int{}
	for i, c := range out.Components {
		compIdx[c.ID] = i
	}
	for _, oc := range overlay.Components {
		if idx, ok := compIdx[oc.ID]; ok {
			out.Components[idx] = mergeComponent(out.Components[idx], oc)
		} else {
			compIdx[oc.ID] = len(out.Components)
			out.Components = append(out.Components, oc)
		}
	}

	// Protected：取并集，绝不删除。
	seen := map[string]bool{}
	for _, p := range out.Protected {
		seen[p] = true
	}
	for _, p := range overlay.Protected {
		if !seen[p] {
			out.Protected = append(out.Protected, p)
			seen[p] = true
		}
	}
	sort.Strings(out.Protected)

	// RunningProcessPrefixes：取并集。
	rseen := map[string]bool{}
	for _, p := range out.RunningProcessPrefixes {
		rseen[p] = true
	}
	for _, p := range overlay.RunningProcessPrefixes {
		if !rseen[p] {
			out.RunningProcessPrefixes = append(out.RunningProcessPrefixes, p)
			rseen[p] = true
		}
	}
	return out
}

func mergeComponent(base, overlay domain.AgentComponent) domain.AgentComponent {
	out := base
	if overlay.Label != "" {
		out.Label = overlay.Label
	}
	// Targets：按 target ID 合并，风险上只收紧。
	tIdx := map[string]int{}
	for i, t := range out.Targets {
		tIdx[t.ID] = i
	}
	for _, ot := range overlay.Targets {
		if idx, ok := tIdx[ot.ID]; ok {
			out.Targets[idx] = tightenTarget(out.Targets[idx], ot)
		} else {
			tIdx[ot.ID] = len(out.Targets)
			out.Targets = append(out.Targets, ot)
		}
	}
	return out
}

// riskRank：数值越高 = 越严格。protected > sensitive > regret > confirm > safe，
// unknown 呢？
// 实际上在我们的模型里：protected/unknown 是不可选的（最严格）。
// sensitive 可选但危险。safe 最宽松。
// 我们强制：overlay 不能降低严格程度。
func riskRank(r domain.Risk) int {
	switch r {
	case domain.RiskProtected:
		return 5
	case domain.RiskSensitive:
		return 4
	case domain.RiskRegret:
		return 3
	case domain.RiskConfirm:
		return 2
	case domain.RiskSafe:
		return 1
	case domain.RiskUnknown:
		return 5 // unknown 被视为最严格（不可选）
	default:
		return 5
	}
}

func tightenTarget(base, overlay domain.Target) domain.Target {
	out := base
	// 只允许风险保持不变或变得更严格。
	if riskRank(overlay.Risk) > riskRank(base.Risk) {
		out.Risk = overlay.Risk
	}
	// Description：若 overlay 提供了更多信息，则以 overlay 为准。
	if overlay.Description != "" {
		out.Description = overlay.Description
	}
	// RunSafe：当 base 为 false 时，overlay 能否把它升级为 true？
	// 更安全的做法：overlay 只能把 RunSafe 关掉（更严格）。
	if !overlay.RunSafe {
		out.RunSafe = false
	}
	return out
}

// LoadFromEnv 加载内置 agent，然后是用户的 agents.d 目录，最后是每一个已安装
// 的插件包（声明式和原生）。它绝不会致命失败：坏文件和坏插件会变成 failed
// 状态，不产生任何贡献。
//
// 加载顺序是刻意安排的，并且对安全性至关重要：内置插件最先，用户 agents.d
// 其次，已安装插件最后。Build 的只收紧合并使后来的 overlay 只能“添加”或
// “收紧”，因此用户安装或市场安装的插件可以细化内置插件的 target，但绝不能
// 削弱它们。
func LoadFromEnv(env paths.Env) *Registry {
	r := New()

	// 内置 agent 作为一个插件。
	builtins := registry.Builtins(env)
	// 为了适配插件接口，把 registry.Agent 转回 domain.Agent。
	domains := make([]domain.Agent, 0, len(builtins.Agents()))
	for _, a := range builtins.Agents() {
		domains = append(domains, a.Agent)
	}
	r.Add(Static(Manifest{ID: "builtin", Name: "Built-in agents", Source: "builtin"}, domains))

	// 用户的 agents.d
	userDir := filepath.Join(env.Config(), "sensesearch", "agents.d")
	plugins, statuses := LoadDir(userDir)
	for _, p := range plugins {
		r.Add(p)
	}
	for _, s := range statuses {
		r.AddStatus(s)
	}

	// 已安装的插件包。store 损坏不是致命的：它会作为一条 failed 状态被报告，
	// 其余扫描继续进行。
	st, err := LoadStore(env)
	if err != nil {
		r.AddStatus(Status{
			Manifest: Manifest{ID: "plugins.store", Name: "Installed plugins", Source: "plugin"},
			State:    "failed",
			Why:      err.Error(),
		})
		return r
	}
	ip, ist := InstalledPlugins(env, st)
	for _, p := range ip {
		// AddPlugin 注册时不合成 "ok" 状态：InstalledPlugins 已经为每个已安装插件
		// 返回了一个权威的 Status（ok 或 failed），若两者都添加就会在 Statuses()
		// 中重复计数。
		r.AddPlugin(p)
	}
	for _, s := range ist {
		r.AddStatus(s)
	}

	// 为了开发方便，也会检查项目本地的 agents.d（./agents.d）——
	// 但只在它明确存在时才检查。我们默认跳过它以避免意外；
	// CLI 可以通过 --agents-dir 传入。

	return r
}

// LoadedPlugins 是一个更低层的变体，供安装器使用，以便它还能显式关闭原生插件
// 子进程。大多数调用方应该使用 LoadFromEnv。当 Close 非 nil 时，会对每一个被
// 启动的原生插件调用它。
func LoadedPlugins(env paths.Env) (*Registry, func()) {
	r := LoadFromEnv(env)
	var closers []func() error
	for _, p := range r.Plugins() {
		if np, ok := p.(*nativePlugin); ok {
			np2 := np
			closers = append(closers, np2.Close)
		}
	}
	return r, func() {
		for _, c := range closers {
			_ = c()
		}
	}
}

// ValidateFile 校验一个声明式插件文件，并返回一份人类可读的报告。
func ValidateFile(path string) (Status, error) {
	p, err := LoadFile(path)
	if err != nil {
		return Status{Manifest: Manifest{Path: path, Source: "agents.d"}, State: "failed", Why: err.Error()}, err
	}
	st := Status{Manifest: p.Manifest(), State: "ok"}
	for _, a := range p.Agents(paths.Env{}) {
		st.Agents = append(st.Agents, a.ID)
	}
	return st, nil
}

// 当某个插件的 agent 被覆盖时，Status.Why 中会返回 ErrShadowed。
var ErrShadowed = fmt.Errorf("shadowed")
