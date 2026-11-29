//go:build !darwin && !windows

package proc

import (
	"context"
	"errors"
)

// OtherProcs 是非 darwin/非 windows 的回退实现（例如 Linux CI host，
// 我们能在其上编译，但无法有意义地枚举 AI-agent 进程）。
//
// 它刻意报告"无法枚举"而不是"没有运行中的进程"。依据 AGENTS.md（"unknown 绝不等于
// 安全"），调用方必须把一次枚举失败视为该 agent 正在运行 —— policy 随后会锁定它的
// 非 RunSafe 数据。这既让 Linux 构建编译通过，又拒绝授权它无法验证的删除，
// 与 trash_other.go 的"宁可什么都不提供也不冒风险"立场一致。
type OtherProcs struct{}

func New() Procs { return OtherProcs{} }

func (OtherProcs) Running(_ context.Context, _ []string) (map[string]bool, error) {
	return nil, errors.New("process enumeration not supported on this platform; treat agents as running (unknown is never safe)")
}
