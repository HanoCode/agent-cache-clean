// Package proc 把"哪些 agent 进程正在运行"抽象到一个接口背后。
//
// 检测结果驱动运行中进程锁：如果某个 agent 正在运行，policy 会拒绝删除其
// 非 RunSafe 数据（扫描/删除之间的竞争会损坏会话）。该接口让进程枚举保持可
// 测试——在测试中核心被喂入一个伪造的进程列表，而不是真正去调用系统命令。
//
// 平台实现由 build tag 选择（proc_darwin.go、proc_windows.go）；
// 测试也可以直接提供一个静态的 Procs。
package proc

import "context"

// Procs 报告正在运行的进程。
type Procs interface {
	// Running 报告当前存活的那组进程名前缀，与传入的 prefixes 进行
	// （大小写不敏感的）匹配。它返回 policy 层所需的 agent 级别答案：
	// 对每个 agent，是否有名字匹配其某个前缀的进程正在运行？
	//
	// 实现绝不能要求提升的权限；如果枚举失败，它们返回一个错误，调用方将该
	// agent 视为 "unknown"（随后 policy 会选择拒绝，而不是冒竞争的风险）。
	Running(ctx context.Context, prefixes []string) (map[string]bool, error)
}

// Matcher 是平台后端与测试都会使用的纯辅助函数：live 中的任意进程名是否匹配
// 任意 prefix？匹配是对进程命令行做大小写不敏感的子串匹配，与 cleanzo 的
// 归一化方式保持一致。
func Matcher(live []string, prefixes []string) map[string]bool {
	out := make(map[string]bool, len(prefixes))
	for _, p := range prefixes {
		out[p] = false
		for _, name := range live {
			if containsFold(name, p) {
				out[p] = true
				break
			}
		}
	}
	return out
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || indexOfFold(s, sub) >= 0
}

func indexOfFold(s, sub string) int {
	n, m := len(s), len(sub)
	if m == 0 {
		return 0
	}
	if m > n {
		return -1
	}
	for i := 0; i+m <= n; i++ {
		if equalFold(s[i:i+m], sub) {
			return i
		}
	}
	return -1
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
