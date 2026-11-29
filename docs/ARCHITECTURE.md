# ARCHITECTURE.md — SenseScrub 架构设计

> 本文档是 SenseScrub 的**完整设计说明**：做什么、怎么分层、为什么这样分层、
> 以及附录 A 里支撑整套缓存拓扑的真实磁盘样本。短版速览见
> [project-overview.md](../project-overview.md)，交互与"感觉如何"见
> [EXPERIENCE_UX.md](./EXPERIENCE_UX.md)。
>
> **阅读顺序**：本文定义"做什么 / 怎么安全"；[EXPERIENCE_UX.md](./EXPERIENCE_UX.md)
> 定义"感觉如何"。

---

## 目录

- [1. 项目定位与核心承诺](#1-项目定位与核心承诺)
- [2. 竞品与参考项目分析](#2-竞品与参考项目分析)
- [3. 六层架构](#3-六层架构)
  - [3A. 孤儿目录（orphan）](#3a-孤儿目录orphan)
- [4. 领域模型：Agent → Component → Target → Candidate](#4-领域模型)
- [5. 安全不变量与纵深防御](#5-安全不变量与纵深防御)
- [6. 策略层（policy）与能力模型](#6-策略层policy与能力模型)
  - [6.3 子系统建模与复用度调险](#63-子系统建模与复用度调险)
- [7. 平台边界：trash / proc](#7-平台边界trash--proc)
- [8. AI-first CLI 契约](#8-ai-first-cli-契约)
- [9. 测试策略](#9-测试策略)
- [10. GUI 与托盘（M2）](#10-gui-与托盘m2)
- [11. 插件系统（M3）](#11-插件系统m3)
- [12. 打包与签名（M5）](#12-打包与签名m5)
- [13. 里程碑](#13-里程碑)
- [附录 A：真实磁盘样本](#附录-a真实磁盘样本)

---

## 1. 项目定位与核心承诺

**SenseScrub** 是一个 macOS / Windows 桌面工具，用于发现、打标、并安全回收
AI 编码 agent 留下的缓存 —— **Claude Code、Codex、Cursor、Gemini CLI、
Copilot、OpenCode**，外加它们拉取的共享 **MCP / skill / codegraph /
依赖工具**缓存。

Agent 缓存不是通用垃圾。一个 agent 把数据散落在 config、credentials、
sessions、plugins、temp 各处，每一处**安全等级都不同**。通用磁盘清理器要么
完全跳过 agent 缓存，要么直接把你的登录状态和配置一起抹掉。

**一句话承诺：**

> **它绝不会销毁任何你无法找回的东西。** 删除默认进废纸篓、可撤销；凭据 /
> 配置 / 模型权重在**领域层就被结构性锁死**，而不是只在 UI 上打钩。

完整不变量见 [PROJECTS.md#non-negotiable-invariants](../PROJECTS.md#non-negotiable-invariants)。

---

## 2. 竞品与参考项目分析

设计综合了 6 个参考项目各自最强的一面（逐文件分析，见
[FEATURES.md §1](./FEATURES.md#1-参考项目的功能矩阵去重后的合并结论)）：

| 参考项目 | 最强的那一面 | SenseScrub 的采纳 |
|---|---|---|
| **magpie** | registry + per-agent 构造器 + `Detected()`；原子编辑；stash/undo | registry 模式 + 撤销账本 |
| **cleanzo** | 5 级风险阶梯；**`Recovery` 恢复方式分类**（rebuild/download/leftover/gone）；OS 保护树 | 五级 + OS 保护树 + Recovery 打标 |
| **cx-clear** | 规则结构；**symlink jail**；两阶段删除 + inode 身份复核；`schema` AI-first CLI | symlink jail + 两阶段 + AI-first CLI |
| **390** | 年龄分桶 + treemap；`old_versions` + semver；Chromium 缓存助手；未知目录扫描 | treemap（增强为磁力树）+ 旧版本 + 未知发现 |
| **purrge** | **AI 只分类、绝不删除**（`engines.py`） | adviser 分离（M4 可选） |
| **sansheng** | 出处判断；引用检查 + "同盘归档不算备份" | M1 备份门 |

### 2.1 参考项目"踩坑"换来的硬约束

- **cx-clear**：`TargetKey(toolId, targetId)` 必须成对，否则不同工具同名项会
  串删 —— 已实现。
- **cx-clear**：`OPTIONAL` 永不默认勾选 —— 已实现（`Risk.DefaultSelected()`）。
- **cleanzo**：`/library`、`Documents`、`Desktop` 等永不触碰 —— 已实现于
  `safety` 的 OS 保护树。
- **sansheng**：生产目录红线 + "同盘归档不算备份" —— M1 引用门采纳。
- **390**：未知目录只在 >20MB 才扫，避免噪音 —— 采纳该阈值。

---

## 3. 六层架构

`internal/` 严格分层：**一个包只能 import 更低的层**。绝不向上、绝不横向。

```
        ┌──────────────────────────────────────────────┐
  edges │   cli            gui (M2)       tray (M2)    │
        └───────┬───────────────────────────────────────┘
                │
  M1 治理       │   clean  ←── policy ──→ plan
                │            │
                │            ▼
  只读          │         scan ──→ registry
                │                       │
  安全核心      │              safety ──┴── paths
                │                       │
  词汇表        │                     domain
                └──────────────────────────────────────────────┘
  平台 I/O      (接口，位于核心之后)
                    trash.Trash        proc.Procs
```

- **`domain`** —— 所有层共享的词汇表。无 I/O。
- **`paths` / `safety`** —— 纯函数：路径解析 + 删除守卫。
- **`registry`** —— 内置 agent 定义 + 安装检测。
- **`scan`** —— 只读文件系统遍历，产出 `Candidate`。
- **`policy`**（M1）—— **唯一**授权破坏性动作的地方。
- **`clean`**（M1）—— 真正触碰磁盘的执行器。

所有磁盘 I/O 与进程枚举都藏在接口之后，核心因此可在任意主机上单测。

### 3A. 孤儿目录（orphan）

一种边角情况：agent 的可执行文件已经不在了，但 home 目录还留着（残留目录）。
`registry` 会区分"二进制缺失但 home 仍在"，扫描器默认跳过它们；带
`IncludeOrphans` 选项时才报告，这样不会把"看起来像 AI 相关"的目录悄悄列进来。
这类目录归入 `RiskUnknown` —— 展示其体积，但**永不提供清理**。

---

## 4. 领域模型

所有东西都汇成一个形状：**Agent → Component → Target → Candidate**。

**`Risk`** —— 整个产品最重要的语义，唯一决定一个 candidate 是被预选、提供、
还是锁死。五级 + unknown：

| 级别 | 含义 | 预选？ | 恢复方式（Recovery） |
|---|---|---|---|
| `protected` | config、凭据、密钥、插件/skill 本体、在用版本 | **永不** | gone（不可恢复） |
| `sensitive` | 会话记录、本地模型、VM 镜像 | 否 | gone |
| `regret` | 便宜重下的（提示历史、文件快照、生成图） | 否 | download |
| `confirm` | 日志、旧版本、temp | 否 | download / leftover |
| `safe` | 自动重建的纯缓存 | **是** | rebuild |
| `unknown` | 看着像但无规则 | **永不**（仅展示） | — |

- `Risk.Selectable()`：`protected` / `unknown` 返回 false —— 锁死在领域层。
- `Risk.DefaultSelected()`：只有 `safe` 返回 true。
- `Target.DefaultSelected *bool`：非 nil 时覆盖上者，用于"safe 但重建很贵"的
  例外（设为 false，不预勾）。

**`Kind`** —— 数据*是什么*，与归属哪个 agent 无关：`session`、`plugin`、
`skill`、`mcp`、`codegraph`、`depcache`、`log`、`temp`、`model`、`config`、
`credential`、`other`。驱动 UI 分组与按类别的安全规则。

**`TargetKind`** —— *怎么删*：`directory`（删目录本身）、`contents`（清空但
保留目录 —— 很多工具启动时要求目录存在）、`file`、`glob`、`stale_versions`
（按 name-version 分组只留最新，用于 Electron updater 残留）。

**`Target`** 其余字段：`AgeBy`（`"entry"` 用顶层子目录最新 mtime；
`"file"` 用文件自身 mtime）、`Age`（最小年龄门槛）、`RunSafe`（agent 运行中
也可删，仅限真正的安全 temp）。

**`Candidate`** —— 扫描产出的、已计体积、已安全分级的具体条目。与
`web/src/types.ts` 的 `Candidate` 一一对应。

---

## 5. 安全不变量与纵深防御

`safety.SafetyGuard` 是一个纯 oracle，返回 `VerdictOK` / `VerdictDenied` /
`VerdictNeedsReview`。它实现四道守卫（详见
[DESIGN.md §II](../DESIGN.md#part-ii--permissions--capabilities-model)）：

1. **Symlink jail** —— 从 root 走到 candidate 的**父目录**，任一中间段是软链
   即中止；只有**末级条目**是软链才放行（删软链只删链接本身，安全）。计体积时
   绝不跟随软链。
2. **`ProtectedNames`** —— 凭据 / auth / 配置 / keybindings / `AGENTS.md` /
   `.env` / SSH 密钥等，按 basename 全局强保护。
3. **`ProtectedExtensions`** —— 模型权重（`.safetensors`、`.ckpt`、`.pt`、
   `.pth`、`.onnx`、`.gguf`）。`.bin` **刻意**不做全局屏蔽（太常见于普通缓存
   二进制）；模型目录改用 `RiskProtected` 自我标记。
4. **`Recency`（24h）** —— 近期改动过的项绝不被预选；用户仍可显式勾选。

外加 OS 级保护树：`~/.ssh`、`Documents`、`Desktop`、CloudStorage 等
（`safety.deniedByOSTree`）。用户还可追加自定义排除路径。

---

## 6. 策略层（policy）与能力模型

`policy` 是**唯一**授权破坏性动作的地方，且是纯的（无 I/O）。它位于
"用户选了"和"执行器碰磁盘"之间。纵深防御四道门：

```
rule gate → safety gate → policy gate → (确认发生在更上层)
```

一次拒绝对该 item 在该次运行中是最终的；执行器必须跳过，绝不强行删除。

- **能力（Capability）** —— `read.home`、`trash.move`、`trash.harddelete`、
  `proc.list`、`guard.autostart`、`ui.notify`。由 host 授予，policy 绝不假设
  某个能力存在。
- **`Mode`** —— `trash`（默认，可逆）/ `harddelete`（需开启 + 二次确认）。
- **`Effect`** —— `Allow` / `Skip` / `NeedsConfirm`（sensitive / regret 还需
  一层单独确认）。
- **运行中进程锁** —— 把 `proc.Procs` 的结果交给 policy：agent 正在运行时，
  拒绝删除其非 `RunSafe` 数据（避免扫描/删除竞态破坏会话）。
- **`ConfirmToken`** —— 只有用户显式确认（UI 点击或 `clean --yes`）后执行器才
  提供；没有它，什么都不删。

### 6.3 子系统建模与复用度调险

系统级子系统（MCP、codegraph、依赖缓存）被**建模成 agent**，从而走同一条
scan/plan/clean 流水线，而不是写特例分支。

依赖缓存（npm / pnpm / uv / pip / go / cargo）有个特殊性质：**它们被多个
AI agent 的 MCP 复用**。因此打标器会**按复用度上调风险** —— 一个被多个 agent
共享的依赖缓存，删掉影响面更大，风险等级更高，不轻易预选。这是本机实测得出的
关键区分（见附录 A）。

---

## 7. 平台边界：trash / proc

- **`trash.Trash`** —— 移入系统废纸篓，**绝不**硬删除。后端按 build tag 选择：
  `trash_darwin.go`（直接移动 —— 无头环境下用 AppleScript 驱动 Finder 会超时，
  AppleEvent `-1712`）、`trash_windows.go`、`trash_other.go`（干跑后备，供
  测试/CI）。`Available()` 返回 false ⇒ **什么都不提供**，绝不退回硬删除。
  `Entry` 记录每次移动，供 M1 的撤销账本使用。
- **`proc.Procs`** —— 报告哪些 agent 进程在运行，驱动运行中进程锁。绝不需要
  提权；枚举失败时调用方把该 agent 视为"未知"，policy 据此**拒绝**而非冒险。
  `proc.Matcher` 是纯函数，后端与测试共用。

---

## 8. AI-first CLI 契约

（cx-clear 模式）

- **stdout 每次只输出一个机器可读 JSON 文档**；人类可读诊断走 stderr。
- **默认只读**；删除需显式 `--yes`。
- **每次调用独立**，不依赖上一次的扫描状态。
- **`schema`** 输出完整的自描述命令表面，可被程序安全驱动。

命令：`agents [--all]`、`scan [--agent] [--pretty] [--workers]`、`schema`、
`version`。退出码：`0` 成功 · `2` 坏参数 · `3` 未知命令 · `4` 扫描错误。

---

## 9. 测试策略

安全代码的测试门槛高于仓库其余部分：

- **每条拒绝路径都有测试。** 碰 `internal/safety` 必须补一个用例证明该守卫会触发。
- **破坏性路径证明自己拒绝受保护输入。** `clean` 测试必须断言
  `RiskProtected` / `Locked` 的 candidate 绝不被触碰。
- **竞态检测**：凡并发的都跑 `make race`。
- **`FAKE_ROOT`** 端到端不碰真实 home。
- **纯核心靠注入避免真实 I/O**：`safety_test.go` 注入 `fakeFS` 模拟软链；
  `scan_test.go` 把 `Env.Home` 指向 `t.TempDir()` 并用 `os.Chtimes` 模拟年龄；
  `trash` / `proc` 藏在接口后喂 fake。

---

## 10. GUI 与托盘（M2）

Wails 外壳承载设计系统（`web/src/App.tsx` 已有脚手架）。在 `vite` dev 下没有
Wails 后端，`App.tsx` 用 `web/src/fixture.ts` 兜底，使 UI 能在纯浏览器里预览。
视图与交互见 [EXPERIENCE_UX.md](./EXPERIENCE_UX.md)；存储占比视图见
[STORAGE_MAP.md](./STORAGE_MAP.md)（需后端提供
`Aggregate(root, candidates) StorageNode`）。

## 11. 插件系统（M3）

声明式 `agents.d/`（规则文件，无需重编译）+ 原生 `pluginrt` 运行时。**API
表面须先在 `docs/` 里设计好**再实现 —— 不临时随手引入（见
[AGENTS.md](../AGENTS.md)）。

## 12. 打包与签名（M5）

macOS 公证（notarization）+ Windows Authenticode 签名。

---

## 13. 里程碑

| M | 范围 | 状态 |
|---|---|---|
| M0 | 核心引擎：domain、paths、safety、registry、只读 scan、AI-first CLI | ✅ 完成，已测 |
| M1 | 治理脚手架、权限/策略层、trash 后端、plan + clean + undo | 🚧 进行中 |
| M2 | Wails GUI + 菜单栏托盘（体验稿的 React 实现） | ⏳ |
| M3 | 插件系统（声明式 `agents.d/` + 原生 `pluginrt`） | ⏳ |
| M4 | 常驻托盘、低磁盘守卫、顾问（可选 AI） | ⏳ |
| M5 | 打包 + 签名（macOS 公证、Windows Authenticode） | ⏳ |

---

## 附录 A：真实磁盘样本

以下缓存拓扑**基于一份真实 macOS 磁盘样本**（逐目录 `du` / `ls` 实测，
2026-11-29，完整数字见 [FEATURES.md §5](./FEATURES.md#5-本机实测发现现实锚点2026-11-29逐目录-du-ls-实测)）。
每个 agent 只列出真正可清理或真正值得展示的组件；受保护的配置与凭据文件在
`Protected` 里点名，因此永不被提供。

### A.1 实测的三层分布（颠覆直觉）

```
① Electron 更新器残留                  ~8.8 GB  ← 最大可回收池，全 🟢safe
   kiro ShipIt 2.4G · kirocrew-updater 1.7G(含937M update.zip) · Trae CN 1.0G
   orca ShipIt 774M · orca-updater 597M · zcodedesktop/opencodedesktop 583M×2
   quickwork 531M · qoder 486M

② 开发依赖缓存（MCP 复用）             ~7.6 GB  ← 最大合法可回收池
   .npm/_cacache 3.6G · go/pkg/mod 3.1G · .cargo/registry 2.2G · .npm/_npx 792M
   uv 494M · go-build 205M · node-gyp 125M · Homebrew 146M · bun 72M

③ agent dotfolder（用户以为的全部）     ~672 MB
   .grok 197M · .claude 193M · .codex 185M · opencode.db 48M · .cursor 9.6M
   .copilot 496K · .codegraph 80K
```

**结论一**：updater 残留比所有 agent 缓存加起来还大 13 倍，且全 🟢。
`*ShipIt` / `*-updater` 里的 `update.zip` 是已应用完的暂存下载，删除零风险。
这是相对"只扫 dotfolder"工具的核心价值。

**结论二**：依赖缓存是主战场（7.6G），但因 MCP 复用必须按复用度调风险（§6.3）。

**结论三**：dotfolder 只是入口，真正空间在 `~/Library/Caches` 和 `go/pkg/mod`。

**结论四（关键安全区分）**：**App 数据 ≠ 缓存。** 例如 `com.qoder.app.stable/`
1.6G 里 `main.sqlite` 1.5G 是**会话库(🔴)** 而非缓存，`Code Cache` / `logs`
才是 🟢 —— 必须按子目录区分，不能整目录删。同理 orca 的 `ai-vault/`（会话搜索
库）是 🔴。反例是 JetBrains：`Caches/JetBrains` 783M 全是可再生的索引缓存(🟢)。

### A.2 内置 agent 的缓存拓扑（registry 编码）

`registry.Builtins` 把上述实测编成 agent 定义。以 **Claude Code** 为例
（`claudeDef()`）：

- `Home: ~/.claude`，`Bin: claude`，运行进程前缀 `claude` / `claude-code`。
- **Protected**（点名，永不清）：`settings.json`、`settings.local.json`、
  `.credentials.json`、`keybindings.json`、`.claude.json`、`skills`、
  `plugins/blocklist.json`。
- **组件**：
  - `projects`（会话记录，`KindSession`）—— `projects`，`TargetContents`，
    `RiskSensitive`，`AgeBy: entry`。删除不可找回，最近 24h 受保护。
  - `cache`（缓存）—— `cache`，`TargetContents`，`RiskSafe`。运行缓存，自动重建。

其余 agent（Codex、Cursor、Gemini CLI、Copilot、OpenCode）以及系统级子系统
（MCP、codegraph、依赖缓存）按同一模式定义，全部在
[internal/registry/registry.go](../internal/registry/registry.go) 中。
每个组件的 `Description` 字段用人类可读的文字说明"这是什么 + 删了会怎样"，
直接呈现在 UI 上。
