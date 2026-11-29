// Package engine 是 CLI 与 GUI（M2）共用的编排层。它负责 scan → authorize
// 流水线，使 GUI 的 Clean 在结构上与 CLI 的 `clean --yes` 走完全相同的安全策略
// 门控路径——只有一份实现，不会产生分叉。
//
// 这个包存在的原因：AGENTS.md 要求每个破坏性操作都必须经过
// internal/policy → internal/clean，并且 GUI 绝不自行决定权限。把流水线提到
// 这里（位于 cli/gui 边缘层之下），两个前端都被强制经过同一个门。GUI 若想
// 绕过它，必须修改本包，而本包作为安全代码接受评审。
//
// 分层（AGENTS.md）：domain → paths/safety → registry → scan → plan/policy
// → clean → cli/gui。engine 位于 plan/policy 层级，被 cli 和 gui 导入，
// 绝不导入它们。
//
// 本包是安全代码。此处改动可能导致他人机器上的数据丢失。存疑时，拒绝。
package engine

import (
	"context"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/policy"
	"github.com/HanoCode/agent-cache-clean/internal/proc"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
	"github.com/HanoCode/agent-cache-clean/internal/safety"
	"github.com/HanoCode/agent-cache-clean/internal/scan"
)

// SafetyGuard 依据本次运行的环境构建安全判定器。它目前还不携带用户的排除
// 规则（M2 会加入由设置驱动的列表）；但它仍然强制执行受保护名称/扩展名、
// 操作系统受保护目录树，以及"近期文件"保护，后者正是阻止破坏性操作触及
// 凭据的关键。
func SafetyGuard(env paths.Env) *safety.Guard {
	return safety.NewGuard(env, time.Now(), nil)
}

// ScanAndAuthorize 是 plan 与 clean 共用的流水线：先以只读方式扫描，再通过
// 安全策略层对候选进行授权。CLI 与 GUI 都经由这唯一一条路径抵达安全策略门控。
//
// runningAgents 由 proc.Procs 获得，以便安全策略能锁定任何正在运行的 agent 的
// 非 RunSafe 目标。当进程枚举失败时，我们把结果视为"未知"并拒绝，而不是冒
// 竞态风险（见 AGENTS.md 的最高准则）。
//
// confirmToken 证明确认门已通过。GUI 仅在用户显式确认后才会铸造它；CLI 仅在
// 带 --yes 时才铸造它。缺少该令牌时不会授予 CapTrashMove，安全策略会拒绝
// 所有删除操作。
func ScanAndAuthorize(
	ctx context.Context,
	env paths.Env,
	agents []string,
	workers int,
	confirmToken string,
	mode policy.Mode,
	allowSensitive bool,
	preview bool,
	maxEntries int,
	maxBytes int64,
) ([]domain.Candidate, *policy.Authorizer, error) {
	reg := registry.Builtins(env)
	sc := scan.New(scan.Options{Env: env, Workers: workers})
	res, err := sc.Run(ctx, reg, agents)
	if err != nil {
		return nil, nil, err
	}

	// 枚举正在运行的进程。一旦失败，将所有 agent 视为"未知"
	// （保守做法：安全策略会阻止非 RunSafe 目标）。绝不能跳过此检查，
	// 因为"未知绝不等于安全"（AGENTS.md）。
	runningAgents := QueryRunningAgents(ctx, reg)

	granted := map[policy.Capability]bool{
		policy.CapReadHome:    true,
		policy.CapProcessList: true,
		// 仅在已确认的运行中授予 CapTrashMove；回收站后端的可用性
		// 由执行器单独检查。
		policy.CapTrashMove: confirmToken != "",
	}
	if mode == policy.ModeHardDelete && confirmToken != "" {
		granted[policy.CapHardDelete] = true
	}

	in := policy.Input{
		Now:           time.Now(),
		Mode:          mode,
		Granted:       granted,
		RunningAgents: runningAgents,
		ConfirmToken:  confirmToken,
		PreviewOnly:   preview,
		MaxEntries:    maxEntries,
		MaxBytes:      maxBytes,
	}
	auth := policy.New(SafetyGuard(env), in)
	return res.Candidates, auth, nil
}

// QueryRunningAgents 对每个已注册 agent 的前缀调用 proc.New().Running，并返回
// 拥有存活进程的 agent ID 集合。
//
// 出错时，它将该 agent 视为正在运行（从而让安全策略阻止其非 RunSafe 数据）。
// 这是安全的保守选择："未知绝不等于安全"。检测失败绝不能演变为一次删除。
func QueryRunningAgents(ctx context.Context, reg *registry.Registry) map[string]bool {
	out := map[string]bool{}
	p := proc.New()
	for _, a := range reg.All() {
		if len(a.RunningProcessPrefixes) == 0 {
			continue
		}
		results, err := p.Running(ctx, a.RunningProcessPrefixes)
		if err != nil {
			// 枚举失败：将该 agent 视为正在运行（阻止非 RunSafe），
			// 而不是冒扫描/删除竞态的风险。缺少正向信号意味着"不安全"，
			// 而非"未运行"。
			out[a.ID] = true
			continue
		}
		for _, prefix := range a.RunningProcessPrefixes {
			if results[prefix] {
				out[a.ID] = true
				break
			}
		}
	}
	return out
}

// 本节定义 GUI 所绑定的 JSON 契约。它对应 web/src/types.ts，后者是 Go 引擎与
// React 前端之间的唯一契约（见该文件的头部）。CLI 的 `scan` 输出与 GUI 的
// App.Scan 都通过 ToScanJSON 序列化，从而保证只有一份可能产生分叉的映射。

// TargetKeyJSON 对应 types.ts 的 TargetKey。
type TargetKeyJSON struct {
	AgentID     string `json:"agentId"`
	ComponentID string `json:"componentId"`
	TargetID    string `json:"targetId"`
}

// CandidateJSON 对应 types.ts 的 Candidate。
type CandidateJSON struct {
	Key          TargetKeyJSON `json:"key"`
	AgentName    string        `json:"agentName"`
	AgentColor   string        `json:"agentColor"`
	Kind         string        `json:"kind"`
	ComponentID  string        `json:"componentId"`
	TargetID     string        `json:"targetId"`
	ResolvedPath string        `json:"resolvedPath"`
	DisplayPath  string        `json:"displayPath"`
	Risk         string        `json:"risk"`
	Size         int64         `json:"size"`
	// SharedSize 是 Size 中因硬链接被树内其他路径重复引用而虚增的部分。
	// 可回收量 = size - sharedSize。>0 时前端应渲染"其中 X 共享、删除不会释放"。
	SharedSize  int64  `json:"sharedSize"`
	Files       int    `json:"files"`
	ModTime     string `json:"modTime"`
	AgeBucket   string `json:"ageBucket"`
	Selected    bool   `json:"selected"`
	Locked      bool   `json:"locked"`
	LockReason  string `json:"lockReason"`
	Description string `json:"description"`
	RunSafe     bool   `json:"runSafe"`
	// OfficialCommand 是策略 B 的 UI 引导（measure-only 目标）：一条可一键复制的
	// 官方清理命令。纯展示字符串，宿主绝不执行。空串表示无引导。
	OfficialCommand string `json:"officialCommand"`
}

// TotalsJSON 对应 types.ts 的 Totals。
type TotalsJSON struct {
	Candidates   int   `json:"candidates"`
	TotalSize    int64 `json:"totalSize"`
	SelectedSize int64 `json:"selectedSize"`
	GuardedSize  int64 `json:"guardedSize"`
	Locked       int   `json:"locked"`
	ReadErrors   int   `json:"readErrors"`
}

// ScanJSON 是前端读取的完整信封。它对应 types.ts 的 ScanResult，外加 CLI 同样
// 会输出的 `note` 和 `generatedAt`。
type ScanJSON struct {
	GeneratedAt string          `json:"generatedAt"`
	Note        string          `json:"note"`
	Totals      TotalsJSON      `json:"totals"`
	Candidates  []CandidateJSON `json:"candidates"`
	Errors      []string        `json:"errors"`
}

// ToCandidateJSON 将一个 domain.Candidate 映射到前端契约上。
func ToCandidateJSON(c domain.Candidate) CandidateJSON {
	mt := ""
	if !c.ModTime.IsZero() {
		mt = c.ModTime.UTC().Format(time.RFC3339)
	}
	return CandidateJSON{
		Key: TargetKeyJSON{
			AgentID:     c.Key.AgentID,
			ComponentID: c.Key.ComponentID,
			TargetID:    c.Key.TargetID,
		},
		AgentName:       c.AgentName,
		AgentColor:      c.AgentColor,
		Kind:            string(c.Kind),
		ComponentID:     c.ComponentID,
		TargetID:        c.TargetID,
		ResolvedPath:    c.ResolvedPath,
		DisplayPath:     c.DisplayPath,
		Risk:            string(c.Risk),
		Size:            c.Size,
		SharedSize:      c.SharedSize,
		Files:           c.Files,
		ModTime:         mt,
		AgeBucket:       ageBucketName(c.AgeBucket),
		Selected:        c.Selected,
		Locked:          c.Locked,
		LockReason:      c.LockReason,
		Description:     c.Description,
		RunSafe:         c.RunSafe,
		OfficialCommand: c.OfficialCommand,
	}
}

// ageBucketName 将一个 domain.AgeBucket 映射到它在前端使用的字符串。
func ageBucketName(b domain.AgeBucket) string {
	switch b {
	case domain.AgeToday:
		return "today"
	case domain.AgeWeek:
		return "week"
	case domain.AgeMonth:
		return "month"
	case domain.AgeQuarter:
		return "quarter"
	default:
		return "older"
	}
}

// ToScanJSON 将一个扫描 Result 转换为前端信封，并汇总 UI 头部与 Organism 共同
// 读取的总量。
func ToScanJSON(res *scan.Result, generatedAt time.Time) ScanJSON {
	cands := make([]CandidateJSON, 0, len(res.Candidates))
	var totalSize, safeSize, guardedSize int64
	var locked int
	for _, c := range res.Candidates {
		cands = append(cands, ToCandidateJSON(c))
		totalSize += c.Size
		if c.Locked {
			locked++
			guardedSize += c.Size
		} else if c.Selected {
			safeSize += c.Size
		}
	}
	errList := make([]string, 0, len(res.Errors))
	for _, e := range res.Errors {
		errList = append(errList, e.Path+": "+e.Err.Error())
	}
	return ScanJSON{
		GeneratedAt: generatedAt.UTC().Format(time.RFC3339),
		Note:        "read-only scan; nothing was modified or deleted",
		Totals: TotalsJSON{
			Candidates:   len(cands),
			TotalSize:    totalSize,
			SelectedSize: safeSize,
			GuardedSize:  guardedSize,
			Locked:       locked,
			ReadErrors:   len(res.Errors),
		},
		Candidates: cands,
		Errors:     errList,
	}
}

// SplitCSV 拆分一个以逗号或空白分隔的 agent-id 列表，并丢弃空项。它保留了 CLI
// 的原始语义（',' 和空格都可作为分隔符），因此 agent id——它们从不包含空格——
// 不受影响。空输入返回 nil（表示"所有 agent"），两个前端在默认情况下传入的都是
// 这种空输入。
func SplitCSV(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	if len(fields) == 0 {
		return nil
	}
	return fields
}
