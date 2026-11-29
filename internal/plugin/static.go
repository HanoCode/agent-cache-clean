package plugin

import (
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// staticPlugin 包装一个固定集合的 agent 定义（内建定义，或一个成功解析的
// 声明式文件）。
type staticPlugin struct {
	manifest Manifest
	agents   []domain.Agent
}

func (p *staticPlugin) Manifest() Manifest                { return p.manifest }
func (p *staticPlugin) Agents(_ paths.Env) []domain.Agent { return p.agents }

// Static 从一个 manifest 和一份固定 agent 列表创建 plugin。用于内建定义和测试。
func Static(m Manifest, agents []domain.Agent) Plugin {
	return &staticPlugin{manifest: m, agents: agents}
}
