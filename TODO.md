# TODO.md — SenseScrub 待办清单

> 按里程碑拆解的待办事项。状态以 [PROJECTS.md](PROJECTS.md#milestones) 为准;
> 每一项都受 [AGENTS.md](AGENTS.md) 中的不变量约束。
>
> 📚 对 `temp/` 下 6 个参考项目的调研 + AI/编程工具缓存**覆盖分析**见
> [docs/REFERENCES.md](docs/REFERENCES.md)（含覆盖缺口 ROI 排序表）。

## M0 — 核心引擎 ✅ 已完成

- [x] 领域模型(agent → component → target → candidate,五级风险)
- [x] 跨平台路径(macOS + Windows,`~` 展开,`FAKE_ROOT`)
- [x] 安全核心:symlink jail、受保护文件名/扩展名、OS 受保护目录树、
      24 小时近期守卫、用户自定义排除规则
- [x] Agent 注册表 + 安装检测(home / PATH / 桌面应用)
- [x] 并行只读扫描器(有界 worker、可取消、绝不跟随软链接)
- [x] AI-first CLI(`agents` / `scan` / `schema`)

## M1 — 治理、策略层、清理 + 撤销 ✅ 已完成

- [x] **`clean` 执行器** —— `internal/clean`: 冻结计划 + 身份复核
      (inode/size/mtime TOCTOU) + 通过 `trash.Trash` 移动；只读预览
      与 `--yes` 确认强制分离；后端不可用则拒绝（绝不退回硬删）。
- [x] **`plan`** —— `internal/plan` 只读冻结差异；`PreviewOnly` 策略
      模式让 plan 能枚举「将会发生什么」而不授予删除权限。
- [x] **废纸篓后端** —— `trash_darwin.go`(直接移入 ~/.Trash) /
      `trash_windows.go`(诚实标记 Available=false, 待 Win32 shell) /
      `trash_other.go`(拒绝删除)。遵守 `Available()`。
- [x] **运行中进程锁** —— 把 `proc.Procs` 喂给策略层,某个 agent 正在运行时,
      拒绝删除它的非 `RunSafe` 数据。CLI `clean`/`plan` 经 `queryRunningAgents`
      把检测结果注入 `policy.Input.RunningAgents`；policy 对枚举失败保守地
      当作「正在运行」；e2e 已验证真实运行中的 agent 其数据被锁定。
- [x] **`CapHardDelete`** —— CLI `--hard` 需与 `--yes` 同时传入，policy
      侧要求 `CapHardDelete` 能力；默认仍是移入废纸篓。
- [x] **历史 / 撤销账本** —— `internal/history` append-only JSONL 记录
      每次清理的 moved 项与可逆窗口；`sensesearch history` 可查。
      `sensesearch undo` 从废纸篓还原（已实现，e2e 验证）。
- [x] **失控边界** —— policy 的 `MaxEntries`/`MaxBytes` 均已消费（同一把锁内
      原子核算条目与字节，预览模式旁路以便完整枚举）；CLI 暴露
      `clean --max-entries N --max-bytes B`（默认 0=不限）。
- [x] **测试** —— clean 执行器测试覆盖: 后端不可用拒绝、身份漂移跳过、
      已消失文件 no-op、后端错误记失败；policy 预览/拒绝保护项测试；
      `make all` + win cross-compile + race 全绿。

## M2 — GUI + 托盘 ✅ 已完成

- [x] **Wails 外壳 + 后端绑定** —— `wails.json`(frontend:dir=web,
      build:tags=gui) + 根 `main_gui.go`(package main → 绑定命名空间
      `window.go.main.App`) + `internal/gui` 后端。前端已生成 `Scan`/`Clean`
      绑定(最小暴露)。桌面 App 可构建(`wails build` → SenseScrub.app)。
      **架构**:新增 `internal/engine` 共享层,把 scan→authorize 管道与
      `types.ts` JSON 契约从 CLI 下沉,GUI 与 CLI 复用**同一条 policy 门**
      (结构性保证,不是两份会漂移的复制)。
      **安全**:`Clean(confirm,...)` 不带 confirm 即 dry-run(与 CLI `--yes`
      一致);trash 后端不可用则拒绝,绝不退回硬删;GUI 测试覆盖未确认 dry-run、
      trash 不可用拒绝、预算上限。
- [x] **组件样式表** —— 从原型 `docs/sensesearch-experience.html` 提取全部
      组件规则到 `web/src/components/components.css`(~330 行)，接入 `main.tsx`
      (tokens 先加载)。此前 React 组件引用的类(`.app`/`.tbl`/`.cb`/`.org-*`
      等)完全没有样式，UI 是无样式的。构建产物 CSS 2.8KB→26.66KB。
- [x] **清理主流程(黄金路径)** —— `App.tsx` 接上 `Clean` 绑定:操作栏加
      「清理所选」→ 确认弹窗(按风险分组列路径 + 「进废纸篓·可撤销」承诺 +
      敏感项单独警示)→ `confirm=true` 才真正删除 → 结果 Toast + 刷新。
      `confirm` 只在用户点确认后才传，结构上不可能误删。
- [x] 用真实扫描状态驱动 **Organism**(`web/src/components/Organism.tsx`)，
      替换掉当前的 fixture。
- [x] **菜单栏托盘** —— Wails `v3.0.0-beta.24` 已带完整跨平台 `SystemTray`
      (此前 TODO 记的「v2.16.0 onhold」已过时，项目实际用 v3 beta.24)。新增
      `internal/tray`：纯逻辑菜单/路由 + 守卫生命周期，可单测、**不导入
      `internal/clean`/`internal/policy`**（托盘结构上无删除路径）。左键开窗，
      右键菜单：打开 / 打开并扫描（发 `tray:scan` 事件，前端执行只读扫描）/
      启停低磁盘守卫 / 退出。macOS 用 `ActivationPolicyAccessory` 常驻，
      `SetTemplateIcon` 自适应明暗。
- [x] 移除虚拟数据(`fixture.ts` 已删除)；App 现从 Wails 绑定或
      `web/public/scan.json` 加载真实扫描数据。
- [x] **三视图 + 侧栏导航** —— `App.tsx` 加 `.nav` 侧栏(首页/Agent/缓存明细，
      带 badge 计数) + 视图切换。新增 `store.rollupByAgent`(纯函数，按 agent
      聚合 size/可回收/风险构成，从 `lockReason` 推导 running 态)驱动
      首页 hero 与 `.acard` agent 网格(含 `.stackbar` 风险构成条 + `.legend`)。
      agents-mini 列表点击可下钻到单 agent。
- [x] **历史视图** —— 后端 `internal/gui` 加 `History()`(读 `history.Store.List`
      + `Reversible`)，转发到 `window.go.main.App.History`(最小暴露)；前端加
      `.nav` 历史项 + 懒加载 `HistoryView`(`.hist`/`.hist-s`/`.hist-d`，显示
      回收量/项数/可撤销状态)。与 CLI `history` 共用同一 JSON 契约。
- [x] **存储占比视图** —— 后端 `engine.Aggregate`(把扁平 candidates 按显示路径
      段重建为树，size 向上累加、最高风险 + locked 向上传播;含聚合/传播测试)
      + `internal/gui.Storage()` 绑定。前端加「存储」nav 项 + 可下钻
      `StorageView`(size 占比条、按最坏风险着色、面包屑回退)。复用现有风险色
      调色板，未引入新 CSS 类。(STORAGE_MAP.md 的嵌套 squarify 布局留作后续
      视觉增强；当前用可下钻列表表达同样的「整体→模块→子模块」阅读方式。)

## M4 — 常驻托盘、磁盘守卫、顾问 ✅ 已完成

> 托盘宿主在 `internal/tray` + `main_gui.go`(与 M2 菜单栏托盘是同一组件);
> 守卫/通知/顾问见 `internal/guard`、`internal/notify`、`internal/advisor`。
> 本里程碑把此前「已实现但从未接线」的 guard 与 notify 真正接到常驻托盘上。

- [x] 常驻托盘 —— 与 M2 菜单栏托盘同源,`ActivationPolicyAccessory` 常驻。
- [x] 低磁盘后台守卫(`CapAutostart`)—— 托盘菜单可启停,随托盘常驻运行。
- [x] 操作系统通知(`CapNotify`)—— 守卫发现低磁盘时经 `notify.DefaultSender`
      弹真实 OS 通知(此前 `DefaultSender` 一直是 `noopSender`,托盘首次让它生效)。
- [x] 可选的 AI 顾问 —— **只做分类,绝不删除**。

## M5 — 打包 + 签名 ⏳

- [ ] macOS 公证(notarization)。
- [ ] Windows Authenticode 签名。

## 扩展：生图 / 视频生成 / 更完整的编程 Agent 生态 ⏳ 待确认

> 设计说明见 [docs/SCOPE_EXPANSION.md](docs/SCOPE_EXPANSION.md)。本块为
> **待确认 + 待实施**任务，未排入任何里程碑；动手前需逐条确认磁盘路径（外部
> 调研，未在真实机器验证），并遵守「模型权重只测量、绝不自动删除」原则。

### 待确认（动手前必须解决）
- [ ] 逐条核实外部调研的磁盘路径（Runway `~/.runway/cache`、OpenCode 缓存布局、
      Fooocus 临时目录、Draw Things 容器等），同 ARCHITECTURE.md 附录 A 的做法。
- [ ] 决策：共享模型缓存是否走「检测 + 测量 + 引导官方 CLI」而非直接删除
      （需新增一种「委托官方工具」的动作类型，见 SCOPE_EXPANSION §4）。
- [ ] 决策：是否现在实现复用度调险（`depCacheDef` 注释已承诺但 planner 未实现），
      还是先用 `sensitive` + `Description` 显式标注共享关系。

### 前置条件（属 safety 加固，先于任何 agent 注册）
- [ ] darwin `deniedByOSTree` 加 `Documents` / `Pictures` / `Movies`
      （Windows 已保护 `Documents`，macOS 缺失 → `~/Documents/ComfyUI` 现无 OS 保护）。
- [ ] darwin 加 `Library/Containers` + `Library/Group Containers`（沙箱容器，
      存登录态；Draw Things 据此**不注册**清理目标）。
- [ ] `ProtectedNames` 加 `extra_model_paths.yaml`、`config.txt`、`ui_config.json`。
- [ ] 实现 `Agent.HomeByOS map[string]string`（Fooocus/ComfyUI 锚定临时目录，
      现有 `Target.RelPath` 无按 OS 路径）。
- [ ] 为每条新增保护补测试（AGENTS.md：动 `internal/safety` 必须证明每个 guard 生效）。

### 第一条线：运行时缓存 / 工作区（低风险高价值）
- [ ] ComfyUI temp / logs / 重定向输出目录。
- [ ] A1111 `cache/` + `tmp/`。
- [ ] Fooocus 临时目录（依赖 `HomeByOS`）。
- [ ] Runway `~/.runway/cache` + 显式「强制清空」路径（覆盖索引损坏场景）。
- [ ] Cursor / Windsurf 应用数据：保护 `IndexedDB` / `Local Storage` /
      `workspaceStorage`；安全清理 `CachedData` / `Cache` / `GPUCache` / `logs`。
- [ ] Codex `~/.codex/worktrees/` —— 新 `worktree` Kind；有未提交变更绝不删。
- [ ] OpenCode 包缓存并入现有 `depcache`。

### 第二条线：本地模型文件 + 共享缓存层（需上方决策）
- [ ] `genmodelcache` 子系统 agent（HF / Torch / CLIP / imaginAIry / llama.cpp）——
      只读呈现，删除委托官方 CLI。
- [ ] ComfyUI / A1111 模型目录注册为 `protected`，只读呈现体积（权重已被
      `ProtectedExtensions` 双锁，无需新 safety 代码）。

### 推迟到 M3/M4
- [ ] 孤儿模型发现（解析工作流图 / 引用计数）——只读分析功能，不挂 `registry`。

## 扩展：参考调研驱动的覆盖缺口 ⏳ 待排期

> 依据 [docs/REFERENCES.md](docs/REFERENCES.md) §3.2/§5 对 6 个参考项目的代码调研。
> **安全模型无需补**（已是领先项）；这里只补**覆盖广度**，且全部「只增不减」——
> 新 agent 直接加进 `internal/registry`，天然过同一 safety gate（不违反任何不变量）。

### P0（枚举/模式已就绪，ROI 最高）
- [x] 实现 `TargetGlob` / `TargetStaleVersions` 扫描 —— `scan.go` 新增 `scanGlob`
      / `scanStaleVersions`（glob 必须在 `os.Stat` 前分流；stale 按 `<name>-<version>`
      分组保最新，无法解析版本绝不删）。**顺带激活了死字段 `AgeBy`**：新增
      `entryAge()` 取"条目内容最新 mtime"（`newest` 初值必须为零值，否则"目录刚写入
      + 内容很旧"被误判为"目录很新"），并接 `applyAgeGate()` 应用 `Target.Age`。
      4 个测试 + race + 全仓回归全绿。
- [x] 本地模型权重缓存（策略 B：measure-only）—— 新增 `RiskMeasureOnly` 风险级别
      （与 protected/unknown 同样在 domain 层 `Selectable()==false`，结构性杜绝进
      policy→clean 删除流水线），全链路落地（domain/advisor/engine-storage/
      前端 types.ts+App.tsx+CSS）。新增 `modelcache` 子系统 agent
      （Home `~` + 绝对 RelPath，照 `depcache` 范式），四组件：Ollama / LM Studio /
      HF Hub / oMLX，全部 measure-only。policy 对 measure-only 候选即使有确认令牌
      +硬删 capability 也 Skip。
      domain + policy 各有测试锁定"永不删除"。遵守「权重只测量、绝不自动删除」原则。
- [x] HF 硬链接共享度量（诚实性修复）—— `sizeTree` 按 inode 去重：同一 inode 被
      树内多路径引用（HF hub 的 blobs/ + snapshots/<rev>/）时，`size` 仍逐文件累加
      （显示体积），重复引用计入新字段 `Candidate.SharedSize`，**可回收量 =
      size - sharedSize**（删除后真正释放）。新增平台辅助 `hardlinkKey`（Unix 用
      dev+inode，Windows 无稳定 inode → 诚实回退 sharedSize=0）。JSON 契约 +
      前端 types.ts + 详情视图均暴露 sharedSize（>0 渲染"硬链接共享，删除后不释放，
      实际可回收 X"）。2 个测试（含真实 `os.Link` 造 5 路径引用同 inode）+ race +
      前端 tsc 全绿。

### P1
- [ ] 扩展 `depcache`（现仅 npm + uv）→ pnpm / yarn / bun / cargo / go-build / pip /
      Xcode DerivedData / Playwright。多为纯路径 + `TargetContents`，工作量小。
- [ ] 扩展 agent 家族（Windsurf / Trae / Kiro / Qoder / Antigravity / ChatGPT Desktop）——
      390/cleanzo 覆盖；直接加进 `internal/registry`，无需改引擎。

### P2
- [ ] 中文生态 AI 应用（豆包 / 文心 / 星火 / 剪映）—— 中文用户真实需求，当前为零
      （对标 c-ai- 的 config 驱动路径）。

### P3（大工程，正交能力）
- [ ] AI 会话保留清理（对标 cx-clear `chats/`）—— 按规则删单条对话、甚至原地编辑
      Cursor `state.vscdb`。与「清缓存」正交，差异化加分但非缓存清理本体。

### 可借鉴的实现技巧（细节见 REFERENCES.md §4）
- [ ] 清空废纸篓前检测 bin 是否变更（cleanzo `native_trash.go:58`，TOCTOU 守卫）。
- [ ] 进程不可确认 ⇒ 保守跳过（sansheng `act.py:780`，与现有「枚举失败当运行中」对照校准）。
- [ ] 时间分桶体积预览（390 `AGE_STEPS`，删除前给「清 7 天前可释放 X」）。

---

## 任何一项「完成」前的固定检查

`make vet` 干净、`make test` 通过(凡是涉及扫描器或安全的改动还要
`make race` 通过)、安全不变量没有被削弱,且每条破坏性路径都有测试证明它
会拒绝受保护输入 —— 一项改动才算完成。
