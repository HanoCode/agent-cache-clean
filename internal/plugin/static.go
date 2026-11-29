package plugin

import (
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// staticPlugin wraps a fixed set of agent definitions (built-ins, or a
// successfully parsed declarative file).
type staticPlugin struct {
	manifest Manifest
	agents   []domain.Agent
}

func (p *staticPlugin) Manifest() Manifest                { return p.manifest }
func (p *staticPlugin) Agents(_ paths.Env) []domain.Agent { return p.agents }

// Static creates a plugin from a manifest and a fixed agent list. Used for
// built-in definitions and tests.
func Static(m Manifest, agents []domain.Agent) Plugin {
	return &staticPlugin{manifest: m, agents: agents}
}
