// Package plugin 为 SenseScrub 提供扩展机制。
//
// 两层（见 docs/PLUGINS.md）：
//   - P0 声明式：agents.d/*.yaml 文件编译为 static plugin
//   - P1 运行时：一个 Registry，它聚合插件、验证它们，并向 scan/cli/gui 暴露合并后的 agent 定义
//
// 安全不变性：插件只能 ADD 或 TIGHTEN。它们不能把 protected/sensitive 路径降级为 safe、
// 不能绕过 policy/safety，也不能注册修改磁盘的 hook。
// 所有插件输出都流经与内建定义相同的安全门。
package plugin

import (
	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
)

// Manifest 描述一个已加载的插件。
type Manifest struct {
	ID      string `json:"id" yaml:"id"`
	Name    string `json:"name" yaml:"name"`
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	Source  string `json:"source" yaml:"source"` // "builtin" | "agents.d" | "native"
	Path    string `json:"path,omitempty" yaml:"path,omitempty"`
}

// Plugin 是一个扩展单元。声明式 agents.d 文件成为 staticPlugins；
// 原生插件 (M3b) 直接实现本接口。
type Plugin interface {
	Manifest() Manifest
	// Agents 返回该插件提供的 agent 定义。env 被传入使插件可以解析路径，
	// 但声明式插件不得执行超出定义路径所需的 I/O。
	Agents(env paths.Env) []domain.Agent
}

// Status 报告插件的加载状态。
type Status struct {
	Manifest Manifest `json:"manifest"`
	State    string   `json:"state"` // "ok" | "failed" | "shadowed"
	Why      string   `json:"why,omitempty"`
	Agents   []string `json:"agents,omitempty"` // agent IDs it contributes
}
