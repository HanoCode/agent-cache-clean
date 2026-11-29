// Package plugin provides the extension mechanism for SenseScrub.
//
// Two layers (see docs/PLUGINS.md):
//   - P0 declarative: agents.d/*.yaml files compiled into static plugins
//   - P1 runtime: a Registry that aggregates plugins, validates them, and
//     exposes the merged agent definitions to scan/cli/gui
//
// Safety invariant: plugins can only ADD or TIGHTEN. They cannot downgrade
// a protected/sensitive path to safe, cannot bypass policy/safety, and
// cannot register disk-mutating hooks. All plugin output flows through the
// same safety gates as built-in definitions.
package plugin

import (
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// Manifest describes a loaded plugin.
type Manifest struct {
	ID      string `json:"id" yaml:"id"`
	Name    string `json:"name" yaml:"name"`
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	Source  string `json:"source" yaml:"source"` // "builtin" | "agents.d" | "native"
	Path    string `json:"path,omitempty" yaml:"path,omitempty"`
}

// Plugin is a unit of extension. Declarative agents.d files become
// staticPlugins; native plugins (M3b) implement this directly.
type Plugin interface {
	Manifest() Manifest
	// Agents returns the agent definitions this plugin provides. The env is
	// passed so a plugin can resolve paths, but a declarative plugin must
	// not perform I/O beyond what's needed to define paths.
	Agents(env paths.Env) []domain.Agent
}

// Status reports the load state of a plugin.
type Status struct {
	Manifest Manifest `json:"manifest"`
	State    string   `json:"state"` // "ok" | "failed" | "shadowed"
	Why      string   `json:"why,omitempty"`
	Agents   []string `json:"agents,omitempty"` // agent IDs it contributes
}
