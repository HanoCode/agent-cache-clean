// Package domain 定义所有层共享的核心词汇：
// scan、plan、clean、report、GUI 和 CLI。
//
// 这里的类型刻意不涉及任何 I/O 与平台细节，
// 以便独立推理和单元测试。
package domain

import "time"

// Risk 是五级安全分类，外加一个 "unknown"（未知）桶。
//
// 它是产品中最重要的语义：它是唯一决定一个候选项
// 是被预选、被提供还是被锁定的东西。UI、CLI、plan 和 executor
// 必须在这一点上完全一致。
type Risk string

const (
	// RiskProtected：配置、凭证、密钥、skill/plugin 本体、正在使用的
	// 版本。绝不作为清理项提供。UI 锁定它。
	RiskProtected Risk = "protected"

	// RiskSensitive：会话历史、本地模型、虚拟机镜像。
	// 按项目/月提供，绝不预选，最近 24h 受保护。
	RiskSensitive Risk = "sensitive"

	// RiskRegret：会廉价重新生成或重新下载的（提示词历史、文件
	// 快照、生成图片）。提供，但不预选。
	RiskRegret Risk = "regret"

	// RiskConfirm：日志、旧版本、临时文件。提供，但不预选。
	RiskConfirm Risk = "confirm"

	// RiskSafe：会自动重新生成的纯缓存。预选。
	RiskSafe Risk = "safe"

	// RiskUnknown：看起来与 AI 相关但没有匹配规则。连同大小一起列出，
	// 不隐藏任何东西，但绝不作为清理项提供。
	RiskUnknown Risk = "unknown"

	// RiskMeasureOnly：模型权重 / 共享 blob 层（Ollama、Hugging Face、LM Studio、
	// oMLX）。它们是磁盘上最大的可回收池，但**绝不通过路径删除**：Ollama 的
	// blobs/manifests 有 digest 索引且被多 tag 共享，硬链接层被多工具引用 —— 手删
	// 会破坏索引或误删保留模型。策略 B：本体只做**只读测量 + 引导官方命令**
	// （如 `ollama rm` / `hf cache rm`），由用户在终端自行执行。因此它和
	// protected/unknown 一样在 domain 层结构性不可勾选，从根上杜绝它进入
	// policy→clean 删除流水线。
	RiskMeasureOnly Risk = "measure_only"
)

// Selectable 报告某个风险等级是否允许被用户勾选。
// Protected、Unknown 和 MeasureOnly 在结构上不可勾选 —— 这一约束在这里、在
// domain 层强制执行，从而任何 UI 或 CLI 路径都无法意外解锁它们。
func (r Risk) Selectable() bool {
	switch r {
	case RiskProtected, RiskUnknown, RiskMeasureOnly:
		return false
	default:
		return true
	}
}

// DefaultSelected 报告该风险等级下某个目标的复选框初始状态。
// 只有 RiskSafe 会被预选（cx-clear 的 `defaultSelected` 规则），
// 但在 target 层处理一个已记录的例外：重建代价高的 Safe 项
// 会把自己的 defaultSelected 设为 false。
func (r Risk) DefaultSelected() bool { return r == RiskSafe }

// Kind 描述某个数据是什么，与它属于哪个 agent 无关。
// 它驱动 UI 分组、标签系统和按 kind 的安全规则
// （例如凭证无论属于哪个 agent 都强制保护）。
type Kind string

const (
	KindSession   Kind = "session"    // 会话 / 转写历史
	KindPlugin    Kind = "plugin"     // plugin / marketplace 缓存
	KindSkill     Kind = "skill"      // skill 本体（受保护）与运行时缓存的区分
	KindMCP       Kind = "mcp"        // MCP 服务器缓存、npx/uv 临时包
	KindCodegraph Kind = "codegraph"  // codegraph 索引目录
	KindDepCache  Kind = "depcache"   // npm/pnpm/uv/pip/go/cargo 依赖缓存
	KindLog       Kind = "log"        // 日志、崩溃转储
	KindTemp      Kind = "temp"       // 临时目录、computer-use 草稿
	KindModel     Kind = "model"      // 模型权重（强制保护）
	KindConfig    Kind = "config"     // 配置文件（强制保护）
	KindCred      Kind = "credential" // 凭证 / 密钥（强制保护）
	KindOther     Kind = "other"
)

// TargetKind 描述 Target 的路径应当如何被解释，
// 以及删除时如何处理它。它们对应 390 与 cx-clear 已验证的清理模式。
type TargetKind string

const (
	// TargetDirectory 删除目录本身。
	TargetDirectory TargetKind = "directory"
	// TargetContents 清空目录但保留目录。很多工具要求目录在启动时存在。
	TargetContents TargetKind = "contents"
	// TargetFile 删除单个文件。
	TargetFile TargetKind = "file"
	// TargetGlob 删除匹配某个 glob 模式的每条路径。
	TargetGlob TargetKind = "glob"
	// TargetStaleVersions 按 name-version 给条目分组，只保留最新的
	// （Electron 更新器残留、旧运行时）。
	TargetStaleVersions TargetKind = "stale_versions"
)

// Target 是 agent 主目录下一个可清理的路径。一个 component 拥有
// 多个 target，每个都被独立判断。
type Target struct {
	ID          string     // 稳定 id，在 component 内唯一
	RelPath     string     // 相对 agent 主目录，"/" 分隔，可含 glob
	Kind        TargetKind // 如何解释 RelPath
	Risk        Risk
	Description string // 给人看的文字：它是什么 + 删除后会怎样

	// AgeBy 控制时间过滤器。"" 表示禁用；"entry" 用每个顶层子目录内容中
	// 最新的 mtime；"file" 用文件自身的 mtime。
	AgeBy string
	// Age 是候选项被视为可清理前的最小年龄（相对当前时间）。
	// 零表示"任意年龄"。
	Age time.Duration

	// DefaultSelected 在非 nil 时覆盖 Risk.DefaultSelected()。用于那个
	// 已记录的例外：重建代价高的 Safe 项把它设为 false，从而不被预勾。
	DefaultSelected *bool

	// RunSafe 标记一个即便所属 agent 进程正在运行也可以删除的 target
	// —— 专用于真正安全的临时目录。
	RunSafe bool

	// OfficialCommand 是策略 B（见 docs/FEATURE_REQUEST_REVIEW.md §0）的 UI 引导。
	// 对 measure-only 目标（模型权重、共享 blob 层），本工具绝不路径删除，只读测量后
	// 把清理动作交给官方 CLI。此字段存放那条可一键复制的官方命令（如 "ollama rm <model>"）。
	// 它是纯展示字符串：宿主没有任何执行它的代码路径，与"无任意代码执行"不变量一致。
	OfficialCommand string
}

// AgentComponent 把同一个 agent 下同一类可清理数据归为一组
// （例如 codex.sessions、codex.plugins）。它是 UI 的按 agent 视图
// 所展开的单位。
type AgentComponent struct {
	ID      string // 在 agent 内唯一，例如 "sessions"
	Label   string // 显示名，例如 "会话记录"
	Kind    Kind
	Targets []Target
}

// DesktopAppSpec 定位 agent 的桌面端形态，桌面端通常维护
// 与 CLI 形态分离的独立缓存。
type DesktopAppSpec struct {
	MacApp      string // e.g. "ChatGPT.app"
	MacBundleID string // e.g. "com.openai.codex"
	WinLocalApp string // e.g. `Programs\MyAgent`
	WinMSIX     string // e.g. "OpenAI.Codex_"
}

// Agent 描述一个 AI agent 的 CLI 与桌面两种形态。这是 magpie 的
// Agent 概念的复用：不再是"magpie 编辑的配置文件"，
// 而是"SenseScrub 清理的缓存目录"。
type Agent struct {
	ID      string
	Name    string
	Icon    string // emoji 或单个字形
	Color   string // 十六进制，供 UI 使用
	Aliases []string

	Home string // 点目录，例如 "~/.claude"
	Bin  string // PATH 上的可执行文件名，用于检测

	Desktop DesktopAppSpec

	// RunningProcessPrefixes 是用于检测运行中实例的进程名前缀
	// （运行中的实例会锁定其非 run-safe 的 target）。
	RunningProcessPrefixes []string

	Components []AgentComponent

	// Protected 是（相对 Home 的）强制保护路径，
	// 无论任何 target 怎么说都受保护。
	Protected []string
}

// TargetKey 在整个系统中唯一标识一个可清理 target。
//
// 这是一条硬性要求（来自 cx-clear 的教训）：target ID 只在 component
// 内唯一，因此只用裸 target ID 会让不同 agent 的同名 target
// 发生交叉勾选和交叉删除。始终用这个二元组做 key。
type TargetKey struct {
	AgentID     string
	ComponentID string
	TargetID    string
}

func (k TargetKey) String() string {
	return k.AgentID + "." + k.ComponentID + "." + k.TargetID
}

// Candidate 是一个已扫描、已打标签的可清理单元 —— UI 列出、
// 用户勾选的那个东西。它是 Agent + Component + Target 的组合，
// 再加上 scanner 和 tagger 在磁盘上了解到的全部信息。
type Candidate struct {
	Key          TargetKey
	AgentName    string
	AgentColor   string
	Kind         Kind
	ComponentID  string
	TargetID     string
	ResolvedPath string // 磁盘上的绝对路径
	DisplayPath  string // 给 UI 用的 "~/.codex/computer-use/" 风格

	Risk  Risk
	Size  int64
	Files int

	// SharedSize 是 Size 中因硬链接被同一棵树内其他路径引用、删除该候选项后
	// **不会**真正释放的字节数。可回收量是 Size - SharedSize。
	//
	// 典型来源是 Hugging Face hub：一个 blob 文件被硬链接进 blobs/ 和多个
	// snapshots/<rev>/ 目录。朴素地逐文件累加会把同一 inode 算多次，从而**高估**
	// 可释放空间。sizeTree 按 inode 去重后，重复出现的那部分计入 SharedSize。
	//
	// 在没有稳定 inode 的平台（Windows，HasInode=false）上，去重被跳过，
	// SharedSize 恒为 0 —— 此时 Size 是"逐文件累加"的诚实上界，只是没有硬链
	// 修正。UI 应把 SharedSize > 0 渲染为"其中 X 共享、删除不会释放"。
	SharedSize int64

	ModTime   time.Time
	AgeBucket AgeBucket

	Selected bool // 复选框初始状态

	Description string // 给人看的后果说明文字

	// Locked 报告一个结构上不可勾选的候选项（protected、unknown，
	// 或受运行中进程保护）。UI 把它渲染为禁用；executor 直接拒绝它。
	Locked bool
	// LockReason 解释原因，供 UI tooltip 使用。
	LockReason string

	// RunSafe 标记一个即便所属 agent 运行也可删除的 target
	// （仅限真正安全的临时目录）。policy 层读取它来决定是否施加
	// 运行中进程锁。
	RunSafe bool

	// OfficialCommand 是策略 B 的 UI 引导（docs/FEATURE_REQUEST_REVIEW.md §0）：
	// 对 RiskMeasureOnly 目标携带一条可一键复制的官方清理命令（如 "ollama rm <model>"）。
	// 它是纯展示字符串——宿主没有任何执行它的代码路径；命令由用户在用户自己的
	// shell 里跑，与"无任意代码执行"不变量一致。
	OfficialCommand string
}

// FileIdentity 是某条路径在磁盘上的身份，在 plan 冻结时捕获，
// 并在删除前立即重新验证（cx-clear 的两阶段删除）。
// 它防御 TOCTOU 竞争：如果文件在 scan 与 clean 之间被创建、替换或移动，
// 身份将不匹配，executor 会中止该 target，而不是删错字节。
//
// 在 Unix 上，Dev+Inode 来自 os.Stat 的 Sys() (*syscall.Stat_t)。在 Windows 上，
// Inode 是文件索引，Dev 是卷序列号（如可用）；当平台无法提供稳定身份时，
// IsZero() 会报告这一点，executor 回退到仅用 path+size+mtime+ctime 匹配。
type FileIdentity struct {
	Dev      uint64
	Inode    uint64
	Size     int64
	ModTime  time.Time
	CTime    time.Time
	HasInode bool // 当 Dev/Inode 在此平台上有意义时为 true
}

// IsZero 报告是否没有捕获到有意义的身份。executor 将零值身份视为
// "仅按 path+size+mtime 验证"，并更加保守（任何 size 或 mtime 漂移都中止）。
func (f FileIdentity) IsZero() bool { return !f.HasInode }

// AgeBucket 按新近程度给候选项分桶，以便 UI 提供
// "清理超过 N 天的所有内容"并给出实时大小估算。
type AgeBucket int

const (
	AgeToday AgeBucket = iota
	AgeWeek
	AgeMonth
	AgeQuarter
	AgeOlder
)

// BucketFor 返回给定年龄对应的 AgeBucket。
func BucketFor(age time.Duration) AgeBucket {
	d := age / (24 * time.Hour)
	switch {
	case d < 1:
		return AgeToday
	case d < 7:
		return AgeWeek
	case d < 30:
		return AgeMonth
	case d < 90:
		return AgeQuarter
	default:
		return AgeOlder
	}
}

// Tag 是多维标签系统中的一个条目。标签彼此正交，
// 因此 UI 可以按任意组合过滤（agent x kind x risk x
// age x reuse x provenance x form）。
type Tag struct {
	Dimension string // "agent" | "kind" | "risk" | "age" | "reuse" | "provenance" | "form"
	Value     string
}

// PathSnapshot 冻结 plan 打算删除的一条路径，以及冻结时捕获的身份。
// executor 在触碰任何东西之前会重新验证身份（两阶段删除，
// cx-clear 的 TOCTOU 防御）。
type PathSnapshot struct {
	Path     string
	Kind     TargetKind // directory / contents / file / glob / stale_versions
	Identity FileIdentity
	Size     int64
	Files    int
}

// CleanupPlan 是对"将被删除什么"的冻结、自包含描述。
// 它由 planner 生成一次，经用户审阅，并且是 executor 唯一会执行的东西。
// 它不携带对活 scanner 状态的引用，因此每次调用都是独立的。
type CleanupPlan struct {
	CreatedAt time.Time
	// Mode 是删除策略（默认 trash；harddelete 需显式选择）。
	Mode string
	// Entries 是要删除的冻结快照，按依赖安全顺序排列
	// （先 contents，再删除容纳它们的目录，等等）。
	Entries []PathSnapshot
	// TotalSize 和 TotalFiles 是对 Entries 的汇总，用于报告。
	TotalSize  int64
	TotalFiles int
}

// CleanupRecord 是一次已完成清理的持久化历史条目。
// 它记录每个条目去了哪里，以便 undo 能恢复它，
// 以及 undo 可能的时间窗口。
type CleanupRecord struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Mode      string    `json:"mode"`
	TrashName string    `json:"trash_backend"`
	// Reclaimed 是移动的总字节数（对成功移动的条目求和）。
	Reclaimed int64 `json:"reclaimed"`
	// MovedCount / FailedCount 报告移动成功与出错的条目数。
	MovedCount  int `json:"moved"`
	FailedCount int `json:"failed"`
	// Items 将原始路径映射到回收站目标位置（用于 undo）。
	Items []CleanupItem `json:"items"`
	// ReversibleUntil 是回收站保留期限的到期时间（尽力而为；
	// OS 可能更早清除）。
	ReversibleUntil time.Time `json:"reversible_until"`
}

// CleanupItem 是 CleanupRecord 中一条被移动的路径。
type CleanupItem struct {
	Original string `json:"original"`
	Trashed  string `json:"trashed"`
	Size     int64  `json:"size"`
}
