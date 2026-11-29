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

// Registry aggregates built-in and declarative plugins, validates them, and
// produces a merged agent set for the scanner.
//
// Safety invariant: a later plugin may add agents or add targets, but it may
// NOT weaken an existing target's risk (e.g. turn protected/sensitive into
// safe), NOT remove protected entries, and NOT bypass the OS/safety gates
// (those are enforced downstream in safety/policy regardless).
type Registry struct {
	mu       sync.RWMutex
	plugins  []Plugin
	statuses []Status
}

// New creates an empty plugin registry.
func New() *Registry { return &Registry{} }

// AddPlugin registers a plugin WITHOUT synthesizing an ok status. Callers that
// supply their own per-plugin Status (e.g. the installed-plugin loader) use this
// to avoid the plugin being counted twice in Statuses().
func (r *Registry) AddPlugin(p Plugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins = append(r.plugins, p)
}

// Add registers a plugin. It is safe to call before Build.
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

// AddStatus records a load status (e.g. a failed declarative file).
func (r *Registry) AddStatus(s Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statuses = append(r.statuses, s)
}

// Statuses returns the load status of every plugin/file seen.
func (r *Registry) Statuses() []Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Status, len(r.statuses))
	copy(out, r.statuses)
	return out
}

// Plugins returns the loaded plugins.
func (r *Registry) Plugins() []Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Plugin, len(r.plugins))
	copy(out, r.plugins)
	return out
}

// Build merges all plugins into a resolved registry.Registry the scanner
// can consume. Later plugins override earlier ones by agent ID, but the
// merge is tightening-only: risk can only increase, protected entries can
// only be added, never removed or weakened.
func (r *Registry) Build(env paths.Env) *registry.Registry {
	r.mu.RLock()
	plugins := make([]Plugin, len(r.plugins))
	copy(plugins, r.plugins)
	r.mu.RUnlock()

	// Merge by agent ID. Order: earlier plugin is base, later overrides/tightens.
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

// tightenMerge merges overlay onto base. The overlay can add components/targets
// and can make a target MORE restrictive (higher risk), but it cannot make a
// target less restrictive, and cannot remove protected entries.
func tightenMerge(base, overlay domain.Agent) domain.Agent {
	out := base
	// Identity fields: overlay wins for display metadata if set.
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

	// Components: merge by component ID.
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

	// Protected: union, never remove.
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

	// RunningProcessPrefixes: union.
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
	// Targets: merge by target ID, tightening-only on risk.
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

// riskRank: higher = more restrictive. protected > sensitive > regret > confirm > safe > unknown?
// Actually in our model: protected/unknown are non-selectable (most restrictive).
// sensitive is selectable but dangerous. safe is least restrictive.
// We enforce: overlay cannot lower restrictiveness.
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
		return 5 // unknown is treated as maximally restrictive (non-selectable)
	default:
		return 5
	}
}

func tightenTarget(base, overlay domain.Target) domain.Target {
	out := base
	// Only allow risk to stay same or become more restrictive.
	if riskRank(overlay.Risk) > riskRank(base.Risk) {
		out.Risk = overlay.Risk
	}
	// Description: overlay wins if it provides more info.
	if overlay.Description != "" {
		out.Description = overlay.Description
	}
	// RunSafe: cannot be escalated to true by overlay if base is false?
	// Safer: overlay can only turn RunSafe off (more restrictive).
	if !overlay.RunSafe {
		out.RunSafe = false
	}
	return out
}

// LoadFromEnv loads builtin agents, then the user's agents.d directory, then
// every installed plugin package (declarative and native). It never fails
// fatally: bad files and bad plugins become failed statuses and contribute
// nothing.
//
// Load order is deliberate and load-bearing for safety: builtins first, user
// agents.d second, installed plugins LAST. Build's tighten-only merge lets a
// later overlay only ADD or TIGHTEN, so a user- or market-installed plugin can
// refine a builtin's targets but can never weaken them.
func LoadFromEnv(env paths.Env) *Registry {
	r := New()

	// Built-in agents as one plugin.
	builtins := registry.Builtins(env)
	// Convert registry.Agent back to domain.Agent for the plugin interface.
	domains := make([]domain.Agent, 0, len(builtins.Agents()))
	for _, a := range builtins.Agents() {
		domains = append(domains, a.Agent)
	}
	r.Add(Static(Manifest{ID: "builtin", Name: "Built-in agents", Source: "builtin"}, domains))

	// User agents.d
	userDir := filepath.Join(env.Config(), "sensesearch", "agents.d")
	plugins, statuses := LoadDir(userDir)
	for _, p := range plugins {
		r.Add(p)
	}
	for _, s := range statuses {
		r.AddStatus(s)
	}

	// Installed plugin packages. A corrupt store is not fatal: it is reported
	// as one failed status and the rest of the scan proceeds.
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
		// AddPlugin registers without a synthesized "ok" status: InstalledPlugins
		// already returned one authoritative Status per installed plugin (ok or
		// failed), so adding both would double-count it in Statuses().
		r.AddPlugin(p)
	}
	for _, s := range ist {
		r.AddStatus(s)
	}

	// Also check a project-local agents.d (./agents.d) for dev convenience —
	// but only if explicitly present. We skip it by default to avoid surprises;
	// the CLI can pass --agents-dir.

	return r
}

// LoadedPlugins is a lower-level variant used by the installer so it can also
// close native plugin subprocesses explicitly. Most callers want LoadFromEnv.
// Close, when non-nil, is called with every native plugin that was spawned.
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

// ValidateFile validates a declarative plugin file and returns a human-readable report.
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

// ErrShadowed is returned in Status.Why when a plugin's agent was overridden.
var ErrShadowed = fmt.Errorf("shadowed")
