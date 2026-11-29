# REFERENCES.md — 参考项目调研与覆盖分析

> 对 `temp/` 下 6 个参考项目的**真实代码**调研（非 README 宣称），用于校准
> SenseScrub 的功能完整度与 agent/缓存覆盖面。每条结论都附 `文件:行` 证据。
> 调研日期：2026-11-29。

## 阅读指引

- §1 跨项目对比矩阵 —— 一眼看清谁实现了什么。
- §2 六个项目逐个剖析 —— 技术栈、覆盖、安全模型、缺口。
- §3 **覆盖分析**（重点）—— SenseScrub 当前覆盖了哪些 AI 缓存 / 编程工具缓存，
  对标参考项目**缺了什么**、**多了什么**。
- §4 值得借鉴的实现技巧。
- §5 结论：SenseScrub 的差异化定位。

---

## §1 跨项目对比矩阵

| 功能 | SenseScrub<br>(基线) | 390 | c-ai- | cleanzo | cx-clear | purrge | sansheng |
|---|---|---|---|---|---|---|---|
| Agent 注册表 + 安装检测 | ✅ 9 | ✅ 17 | ⚠️ 配置 | ✅ 硬编码 | ✅ 5 声明式 | ⚠️ 部分 | ✅ 60+ |
| 只读扫描 | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| 风险分级（≥3 级） | ✅ 6 级 | ✅ 5 级 | ❌ 仅扩展名 | ✅ 5 级 | ⚠️ 仅 2 级 | ✅ AI 分级 | ✅ 3 级 |
| 保护项永不删 | ✅ | ✅ | ⚠️ 仅扩展名 | ✅ | ✅ 强 | ✅ | ✅ 极强 |
| **unknown 永不删** | ✅ | ✅ | ❌ **会自动删** | ✅ | ⚠️ | ✅ keep | ✅ |
| Symlink 监狱 | ✅ | ✅ 含 junction | ❌ | ✅ | ✅ 强 | ⚠️ 部分 | ✅ O_NOFOLLOW |
| 近期守卫 | ✅ 24h | ✅ 时间分桶 | ❌ | ✅ 24h | ⚠️ 仅版本 | ⚠️ 仅建议 | ✅ 24h |
| Plan/preview 与 clean 分离 | ✅ | ⚠️ | ⚠️ | ⚠️ 隐式 | ✅ 冻结计划 | ✅ | ✅ **摘要密码学** |
| **废纸篓可逆（默认）** | ✅ | ✅ Win 回收站 | ❌ **硬删** | ✅ **全程** | ❌ **硬删** | ⚠️ 仅 optional | ⚠️ **默认硬删** |
| **撤销 + 历史账本** | ✅ | ❌ | ❌ 坏 stub | ⚠️ 有账本无撤销 | ❌ 仅统计 | ❌ | ⚠️ 有记录无恢复 |
| 进程锁（阻断） | ✅ 拒绝 | ⚠️ 仅警告 | ❌ | ✅ **失败即拒** | ✅ 整批阻断 | ⚠️ 仅警告 | ✅ **不可确认即跳过** |
| 硬删门控 + 上限 | ✅ | ⚠️ 深度地板 | ❌ | ⚠️ 容量检查 | ❌ | ❌ | ⚠️ 默认可硬删 |
| 托盘 / 常驻 | ✅ | ❌ | ❌ | ✅ **常驻** | ❌ | ❌ LaunchAgent | ❌ |

图例：✅ 实现 · ⚠️ 部分/有条件 · ❌ 缺失

**一句话**：没有任何一个参考项目"全部实现"。**SenseScrub 已领先的恰恰是它们最普遍的弱点**——
默认可逆 + 撤销账本 + unknown 永不删 + 进程枚举失败即拒绝。

---

## §2 六个参考项目逐个剖析

### 2.1 390_ai-cache-cleaner（Python · 功能最全面）

- **栈**：纯 Python 3 stdlib，Windows 优先（`SHFileOperationW` 回收站、`tasklist`）。
  入口 `app.py`：`--report`/`--browser`/`--serve`/`--fake-root`（后者对标 SenseScrub 的 FAKE_ROOT）。
- **覆盖**（`aicleaner/rules.py` `TOOLS`）：17 个 agent——Claude Code、Claude Desktop、Codex、
  ChatGPT Desktop、Cursor、Windsurf、Trae/Trae CN、Kiro、Qoder、Antigravity、Gemini CLI、
  VS Code(Copilot/Cline/Roo)、GitHub Copilot、Ollama、LM Studio + 各编辑器扩展规则。
  另有 tier-5「未识别」启发式扫描（`scanner.py:185`）：在 `~`/`%APPDATA%` 等 50+ 关键字
  匹配且 ≥20MB 的目录归为「未识别」。
- **安全**：5 级风险（`rules.py:20-26`），仅 `priority<=3` 可清理；`is_link()` 同时识别
  symlink 与 Windows junction（`fsutil.py:16-29`）；保护文件名集（`engine.py:26`）；
  **时间分桶近期守卫**（`AGE_STEPS=[0,1,3,7...365]`，`engine.py:184`）；
  `is_safe_target()` 深度地板（`engine.py:198`，绝不删 base 本身）。
- **清理**：默认回收站（`FOF_ALLOWUNDO` `0x0040`，`fsutil.py:208`），硬删需 opt-in；
  非 Windows 抛 `OSError`（`fsutil.py:224`）——**清理路径 Windows-only**。
- **缺口**：无撤销账本（只信 OS 回收站）；**进程检测仅警告不阻断**（`scanner.py:15`）；
  无真正 dry-run 预览文件清单；无托盘；无用户自定义排除。

### 2.2 c-ai-（Python + PyQt5 · 最危险）

- **栈**：PyQt5 + PyYAML，Windows。纯 GUI，无 CLI。入口 `main.py`。
- **覆盖**（`config/config.yaml` `ai_software`）：7 个——Stable Diffusion(A1111+ComfyUI)、
  Ollama、LM Studio、豆包、文心一言、讯飞星火、剪映。**面向 LLM/模型工具 + 中文应用，
  不是编码 agent**。
- **安全**：**极弱**。硬删（`os.remove` `cleaner.py:61` / `shutil.rmtree` `cleaner.py:81`），
  无回收站。保护仅按扩展名（`scanner.py:174`）。`os.walk` **跟随 symlink**（无 `followlinks=False`）。
  近期时间收集了但**从不用于过滤**（`scanner.py:212`）。无进程检测。
- **致命缺陷**：`_categorize_file` 把未识别文件归「其他」，自动全选删除（`main_window.py:386`）
  ——**没有「unknown ⇒ 永不删」不变量**。
- **撤销是坏的**：`show_undo_dialog`（`main_window.py:538`）只是 `explorer.exe shell:RecycleBinFolder`
  打开回收站，而文件**从未进过回收站**——根本无法恢复。
- **可借鉴**：配置驱动的 agent 定义（path+cache-ext+protect-ext）干净地数据/代码分离；
  「傻瓜式」3 按钮 UX + 分类体积明细。

### 2.3 cleanzo（Go · 成熟度最高）

- **栈**：Go 1.27，242 个文件**全是 `package main`**（扁平无分层）。GUI-first，无 CLI。
  `mygo`（Wails-like WebView）+ `purego`（免 cgo 调 ObjC/Win32）。入口 `main.go:2016`。
- **覆盖**：**深**——Claude Code 有 **17 个组件**（sessions/file-history/prompt-history/
  debug/telemetry/paste-cache/shell-snapshots/cache/statsig/plugins/skills/backups/todos/
  settings/CLAUDE.md/credentials，`aitools.go`）；Codex（sessions/tmp/worktrees）；Trae。
  **模型权重**：Ollama（digest 感知 blob 回收）、Hugging Face（**symlink-aware，只清 blobs/ 因
  snapshots/ 用 symlink**，`aimodels.go:29`）、LM Studio。**MCP 配置管理**（Claude/Codex/Gemini/
  OpenCode 四端，`mcp_configs.go`）。**Skills 管理**（Claude/Codex/OpenCode，`skills.go`）。
  **Agent worktree** 作为一等清理单元（`worktrees.go`）。另有庞大系统清理目录（`rules.go`）。
- **安全**：分层且无处不在——分类门（protected/unknown/sensitive 拒绝）→ 路径门
  （`safeToClean`/`safeResolved` `main.go:259`）→ **占用/运行门**（`lsof`/`ps`/`lsappinfo`，
  探测失败返回 `errUsageUnknown` 即拒绝，`main.go:504`）→ 24h 近期（`aitools.go:52`）→
  **全程只进废纸篓**（`mygo.Shell.TrashItem`，`aimodels.go:21`「本页从不删除」）。
  **清空废纸篓前检测 bin 是否变更**（`native_trash.go:58`）—— 一个 TOCTOU 守卫。
- **缺口**：**无 undo/restore**（有账本 `clean_history.go` 留一年，但无恢复）；GUI-only 无 CLI；
  规则硬编码无插件 API；plan/preview 是隐式的（靠 GUI 选择，无独立 plan 对象）。

### 2.4 cx-clear（Kotlin · profile 抽象最优雅）

- **栈**：Kotlin/JVM，三模块 `:core`/`:cli`/`:gui`。GUI 是 Compose Desktop，**Windows-only**。
  Core 是真引擎，CLI/GUI 都是薄客户端。原生启动器 `cxclear.exe` shell `java.exe`。
- **覆盖**（`tools/AllProfiles.kt:15`）：5 个——Codex、Claude（~17 target）、Cursor、
  OpenCode、DeepSeek Hermes。
- **profile 抽象（最值得学）**：双层声明式——`ToolProfile`（`Model.kt:63`：id/baseDir lambda/
  `List<CleanTarget>`/processPrefixes/protectedPaths lambda）+ `CleanTarget`（`Model.kt:47`：
  `MatchKind` ∈ `DIRECTORY`/`DIRECTORY_CONTENTS`/`FILE`/`GLOB`/`STALE_VERSIONS`）。
  加 agent = 写一个 profile 文件，不改引擎。测试 `ProfileRiskTest` 强制不变量。
- **安全**：symlink 监狱强（`PathSafety.kt:41`：base 及每个中间目录必须 PLAIN，仅末项可为 link）；
  保护路径 fail-closed（`Cleaner.kt:86` 无法校验即拒绝）；**进程运行 ⇒ 删除前整批阻断**
  （`Cleaner.kt:179`）并逐目标复查；plan 冻结 + `sameIdentity`（path/kind/fileKey/creationTime
  必须匹配，目录 mtime 漂移即中止，`Cleaner.kt:41`）。
- **致命缺口**：**永久删除**（`Files.delete` `Cleaner.kt:140`），**无废纸篓/无撤销**；
  仅 2 级风险；无用户排除；无大小/条目上限；无托盘。
- **独有**：**`chats/` 会话保留清理**——按规则删**单条 AI 对话**（`RetentionModels.kt:17`
  条件类型，最多 50 规则×20 条件 AND/OR），甚至**原地编辑 Cursor 的 `state.vscdb`** 删
  `composerData:`/`bubbleId:` 键。另有 AI 生成保留策略（`RetentionAiPrompt.kt`）、
  计划任务自启动跑 `autoclean run --yes`。

### 2.5 purrge（纯 Python · 纠正预设：非 Electron/Go）

- **栈**：**纯 Python 3.8+ CLI**（`runtime/bin/purrge` → `python3 runtime/lib/dg.py`）。
  GUI 是本地 HTTP 服务（`server.py`，127.0.0.1 + 一次性 token）+ `web/review.html`。
  **无 Electron/TypeScript/package.json/Go**。打包的 Node 仅用于安装 AI CLI 引擎
  （Claude/Codex/WorkBuddy/DeepSeek）。后台是 LaunchAgent，非托盘。
- **覆盖**（`rules/registry.json` ~27 规则）：Cursor、Codex、WorkBuddy、HyperFrames +
  通用 dev（npm/pnpm/pip/uv/cargo/go-build/gradle/Xcode/Playwright/Docker）+ 浏览器 + Homebrew。
  **`~/.claude`/`~/.codex` 被列为保护（不清理其数据目录）**；未覆盖 Claude 缓存/Gemini/Copilot/OpenCode/MCP。
- **安全**：`keep` tier 与保护项跳过（`clean.py:40`）；无文件名/扩展名守卫；symlink 部分
  （`follow_symlinks=False` + realpath 去重，但无显式越狱）；**进程与近期守卫只是建议文案**
  （`ai-rules.md`）；用户排除走 `config protect`（`common.py:107`）。
- **突出且存疑的设计**：**风险分级由 LLM 决定**（`classify.py:37` tiers `primary/optional/keep`，
  规则仅作兜底）。对安全优先的本地工具不合适——LLM 延迟/不可用/非确定性却决定什么能删。
  **`primary` 级直接硬 `rmtree`、跳过废纸篓**（`clean.py:65`）；仅 `optional` 级进废纸篓。
- **缺口**：无 undo/无审计账本；无文件名守卫；无显式 symlink 监狱；无硬删上限；无托盘。

### 2.6 sansheng-disk-cleanup（纯 Python stdlib · 安全架构最深）

- **栈**：**纯 Python stdlib**（40+ 模块），**以 Claude Code 插件/skill 形态交付**
  （`.claude-plugin/plugin.json`、`SKILL.md`）。破坏性核心不是 LLM——Python 强制契约，
  `protect.py` 文档写明「Agent 不能放行」。流程密封多阶段：
  `scan.py`(只读) → `plan.py check` → `plan.py seal`(写 `seal.json` 指纹) → `act.py run --seal DIGEST`。
  **执行体只信 seal，摘要不匹配即停——plan/preview 密码学级分离**。
- **覆盖**（`producers.json` 60+ 工具）：claude/codex/cursor/gemini(antigravity)/grok/MCP 会话目录
  + dev 缓存（npm/pnpm/yarn/bun/cargo/gradle/maven/pip-uv/xcode/playwright/ollama/lmstudio/docker/brew）。
- **安全**：**极强**——symlink 双查（词法归一化 **且** realpath 都查，`protect.py:319`）+
  `finalize_trash.py` 用 `O_NOFOLLOW` 逐组件打开；保护规则覆盖 Documents/Desktop/.ssh/.gnupg/
  .aws/.config/.claude.json/.codex/auth.json/.Trash 本身（`protect.py:18`）；
  24h 近期（`plan.py:51`）；**进程锁**（`ps`+`lsof -d txt`，`pgrep 超时…保守跳过` `act.py:780`）；
  `ancestor` vs `self` 保护粒度（`protect.py:334`，不整删仅含保护内容的目录）；
  删除前每条再复查保护（`act.py:13`）。
- **关键风险**：`delete`（永久 `os.unlink`）是**默认处置**（`act.py:242` `delete_mode` 缺省 delete），
  废纸篓需 opt-in（`--trash`），且**废纸篓不可用时不拒绝而是回退硬删**。明确禁 `rm -rf`/`rmtree`。
- **缺口**：无原生 GUI/托盘；无真正删除文件恢复（废纸篓是唯一网）。
- **可借鉴**：`archive` 模式（拷到外置盘 + sha256 校验后再处置原件）；进程不可确认即保守跳过；
  seal 摘要门控；保护粒度；`finalize_trash.py` 认证的永久清除（只碰先前 receipt 证明已进废纸篓的文件）。

---

## §3 覆盖分析：SenseScrub 当前覆盖了什么，缺了什么

### 3.1 SenseScrub 当前实际覆盖

`internal/registry/registry.go` 的 `Builtins()` 编码了 **9 个内置 agent**（6 编码 agent + 3 子系统），
共 **18 个清理 target**：

| Agent | 组件/目标 | 清理 target | 保护项 |
|---|---|---|---|
| **claude** | Claude Code `~/.claude` | projects(会话) / cache / shell-snapshots / telemetry | settings*.json / .credentials.json / .claude.json / skills / plugins/blocklist.json |
| **codex** | Codex `~/.codex` | computer-use / plugins / sessions | config.toml / auth.json / skills |
| **cursor** | Cursor `~/.cursor` | computer-use-sidecar / projects / skills-cursor | extensions |
| **gemini** | Gemini CLI | cache / tmp | settings.json / oauth_creds.json / skills |
| **copilot** | GitHub Copilot | cache | hosts.json |
| **opencode** | OpenCode | （home 整体） | config.json / auth.json |
| **mcp** | MCP 依赖缓存 `~/.npm` | _npx | — |
| **codegraph** | CodeGraph 索引 | （home 整体） | — |
| **depcache** | 依赖工具缓存 `~` | ~/.npm/_cacache / ~/.cache/uv | — |

风险枚举 6 级（`domain.go`）：`protected/sensitive/regret/confirm/safe/unknown`，
`DefaultSelected()` 仅 `safe` 为真——**protected 与 unknown 结构上不可选**。

### 3.2 对标参考项目，SenseScrub 的覆盖缺口

按重要性排序（缺口 = 参考项目有、SenseScrub 无）：

1. **本地模型权重缓存（Ollama / LM Studio / Hugging Face）—— 完全未覆盖。**
   cleanzo（`aimodels.go`）、c-ai-（SD/Ollama/LM Studio）、sansheng 都覆盖。这常是**最大的
   可回收池**（数 GB～数十 GB），且 cleanzo 已验证了两处难点：Ollama 的 **digest 感知 blob 回收**
   （多模型共享 blob，需引用计数）与 HF 的 **symlink-aware 度量**（snapshots/ 用 symlink，只能清 blobs/）。
   → **最高价值的补齐项**。
2. **编程编辑器 / IDE agent 覆盖偏窄。** 390 覆盖 Windsurf、Trae/Trae CN、Kiro、Qoder、
   Antigravity、ChatGPT Desktop、Claude Desktop；cleanzo 覆盖 Trae。SenseScrub 只有六大编码
   agent。这些是真实存在且体积可观的 agent 家族。
3. **共享依赖工具缓存只有 npm + uv。** 参考项目普遍覆盖 pnpm / yarn / bun / cargo /
   go-build / pip / gradle / maven / Xcode / Playwright / Docker / Homebrew（sansheng 60+，
   purrge ~27）。SenseScrub 的 `depcache` 仅 2 项——而注释自己说这是「最大的可回收池」。
4. **通用开发缓存（非 AI）未触及。** 构建产物、Xcode DerivedData/Simulators、Docker 镜像层、
   浏览器缓存等，参考项目（cleanzo `rules.go`、purrge）作为独立目录覆盖。SenseScrub 聚焦 AI，
   这是**范围取舍**（见 §5），但意味着「磁盘清理」整体价值小于 cleanzo。
5. **AI 会话/对话保留清理（cx-clear `chats/`）未覆盖。** 按规则删单条对话、甚至原地编辑
   Cursor `state.vscdb`——这是与「清缓存」正交的能力，cx-clear 独有。
6. **`TargetGlob` / `TargetStaleVersions` 枚举已定义但扫描未实现。**
   `domain.go` 定义了这两种 TargetKind（注释直接写「对应 390 与 cx-clear 已验证的清理模式」），
   但 `scan.go:171` 的 `default` 分支明确标注「将在 M2 引入」，目前 fallback 到抛单个根候选。
   即「保最新版本」「glob 批量」这两类清理**当前不可用**——而 390 的 `old_versions` 模式与
   cx-clear 的 `STALE_VERSIONS` 已验证其价值（Electron 更新器残留、旧运行时）。
7. **中文生态 AI 应用未覆盖。** c-ai- 的豆包/文心/星火/剪映、390 的 Trae CN/Kiro/Qoder。
   对中文用户是真实需求，SenseScrub 当前为零。

### 3.3 SenseScrub 已覆盖、部分参考项目反而缺的

反过来，SenseScrub 在以下项**领先多数参考项目**，是护城河而非缺口：

- **默认可逆（废纸篓）+ 撤销账本**：c-ai-/cx-clear 是**硬删无撤销**；purrge 的 `primary` 级
  跳过废纸篓；sansheng **默认硬删**、废纸篓不可用回退硬删；390 无撤销账本。**只有 cleanzo
  同样做到「全程只进废纸篓」**，但 cleanzo 也无 undo。
- **unknown 永不删**：c-ai- **会自动删未识别文件**（`main_window.py:386`），这是最危险的缺陷。
- **进程枚举失败即拒绝**：390/purrge 仅警告文案；SenseScrub 与 cleanzo/sansheng/cx-clear 一样
  采取 fail-closed。
- **纯核心 + 薄边缘 + 能力模型**：SenseScrub 的 `internal/` 分层、声明式能力、policy 门控，
  优于 390/c-ai-/purrge 的内联过程式守卫，也优于 cleanzo 的扁平 `package main`。
- **菜单栏托盘**：仅 cleanzo 有常驻托盘；SenseScrub 现也已实现（`internal/tray`）。

---

## §4 值得借鉴的实现技巧

1. **cleanzo「清空废纸篓前检测 bin 是否变更」**（`native_trash.go:58`）—— 比 SenseScrub 现有
   TOCTOU 复核更进一步：清空系统废纸篓前扫描比对，bin 已变则拒绝。
2. **sansheng「进程不可确认 ⇒ 保守跳过」**（`act.py:780`）—— 与 SenseScrub「枚举失败当运行中」
   同向，可对照校准；另其 `archive` 模式（外置盘 + sha256 校验后处置原件）是硬删的安全替代。
3. **cx-clear 的 `DIRECTORY_CONTENTS` / `STALE_VERSIONS` 匹配原语**（`Model.kt:47`）——
   「删内容留目录」「保最新版本」比裸 glob 更表达、更安全。SenseScrub 已在 `TargetKind`
   枚举里预留，**应优先把这两个真正接到 `scan.go`**（当前是 fallback stub）。
4. **cleanzo 的 digest 感知 blob 回收 + HF symlink-aware 度量**（`aimodels.go`）——
   补齐模型权重覆盖时的现成蓝图。
5. **390 的时间分桶预览**（`AGE_STEPS` × 每规则桶）—— 删除前给用户「清理 7 天前可释放 X」，
   比二元近期守卫信息量更大。
6. **cx-clear 的 `ProfileRiskTest`** —— 用测试强制「OPTIONAL 不可默认选」「每 profile 必声明
   进程名」「Codex 活动 sqlite 永久保护」等不变量，是好的安全回归网（SenseScrub 已有同类测试）。

---

## §5 结论：SenseScrub 的定位

**安全模型已是领先项，不需要从参考项目补功能。** SenseScrub 的核心承诺——
「默认进废纸篓、可撤销、protected/unknown 结构性锁定、进程枚举失败即拒绝、纯核心 + policy 门」——
恰好是 6 个参考项目**最普遍的短板**：除 cleanzo 外几乎都把硬删当默认或在废纸篓不可用时回退硬删，
且多数无撤销账本。这条差异化必须守住（AGENTS.md 不可协商不变量）。

**真正该补的是「覆盖广度」，且按 ROI 排序：**

| 优先级 | 补齐项 | 依据 | 工作量 |
|---|---|---|---|
| **P0** | 实现 `TargetGlob` / `TargetStaleVersions` 扫描 | 枚举已定义，`scan.go:171` 是 stub；解锁「保最新版本」类清理 | 小（枚举/模式已就绪） |
| **P0** | 本地模型权重缓存（Ollama/HF/LM Studio） | 最大可回收池；cleanzo 已验证难点解法 | 中（blob 引用计数 + symlink 度量） |
| **P1** | 扩展 depCache（pnpm/yarn/cargo/go-build/pip/Xcode/Playwright） | 注释自认「最大可回收池」却仅 2 项 | 小（多为纯路径 + TargetContents） |
| **P1** | 扩展 agent 家族（Windsurf/Trae/Kiro/Qoder/Antigravity） | 390/cleanzo 覆盖，真实体积 | 小（声明式 agents.d 即可，无需改引擎） |
| **P2** | 中文生态 AI 应用（豆包/文心/星火/剪映） | 中文用户真实需求，当前为零 | 小 |
| **P3** | AI 会话保留清理（cx-clear chats/） | 正交能力，差异化加分但非缓存清理 | 大（需 per-app 会话手术） |

**注意**：扩展 agent/缓存**只增不减**，且新 agent 走 `agents.d` 声明式加载即天然过同一 safety gate
（AGENTS.md：插件只能增加保护项、只能收紧风险，不能降级 protected/绕过 policy）。这不违反任何不变量。

---

## 附录：调研方法与可信度

- 每个参考项目由独立子代理**只读**深入源码，要求 `文件:line` 证据，禁止采信 README。
- purrge 的技术栈预设（Electron/Go）被证据推翻为纯 Python —— 见 §2.5，体现「证据优先于预设」。
- SenseScrub 自身覆盖数据取自 `internal/registry/registry.go`、`internal/domain/domain.go`、
  `internal/scan/scan.go` 的实际代码，并经 `TargetKind`/`Risk` 枚举与 `scan.go` 实现状态交叉核实。
- 本文档不含任何参考项目的代码复制，仅记录行为结论与文件位置。
