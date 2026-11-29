# FEATURES.md — SenseScrub 功能清单与 AI 缓存清理清单

> 架构师视角的**功能全景** + **面向 AI agent/CLI/工具的缓存清理清单**。
> 数据来源：① 5 个参考项目逐文件分析（magpie 按要求排除）② 本机实测 ③ 官方文档（见文末）
> 本机实测关键发现见 §5，是整个清单的"现实锚点"。

---

## 1. 参考项目的功能矩阵（去重后的合并结论）

5 个项目各自最强的一面，合并成 SenseScrub 的功能基线：

| 能力维度 | 最强参考 | 采纳结论 |
|---|---|---|
| 风险分级 | cleanzo(5级) · 390(5级) · purrge(3级) | **五级 + unknown**（本工具已实现于 `domain.Risk`） |
| **"如何恢复"分类** | **cleanzo `Recovery`**（rebuild/download/leftover/gone） | ✅ **采纳**——比单纯风险更告诉用户"删了会怎样回来" |
| 冻结计划删除 | **cx-clear `DeletionPlan` + inode 身份复核** | ✅ **采纳**——最强 TOCTOU 防御 |
| AI-first CLI | **cx-clear**（stdout 单行 JSON + `schema` 命令） | ✅ **已实现** |
| 旧版本清理 | **390 `old_versions` + semver 正则** | ✅ **采纳**（Electron updater 残留关键） |
| Chromium 缓存助手 | **390 `chromium_caches()`**（~20 子目录） | ✅ **采纳**——一个函数覆盖所有 Electron 应用 |
| 未知目录发现 | **390 `UNKNOWN_KEYWORDS` >20MB 扫描** | ✅ **已实现**（⚪未识别只展示不清理） |
| 年龄分桶/滑块 | **390 `AGE_STEPS`** | ✅ **已实现**于 UI |
| nvm 默认版本保护 | **cleanzo `nvmKeep()`**（别名链解析） | ✅ **采纳**——绝不删在用的 Node 版本 |
| **引用检查 + 盘外备份门** | **sansheng `triage.py`** | ✅ **采纳**——agent 驱动清理最重要的安全思想 |
| 多 AI 执行器抽象 | **purrge `engines.py`**（AI 只分类不删除） | ⏳ M4 可选 advisor 层 |
| 运行进程阻断 | 全员 | ✅ **已实现**于 `policy` |
| 回收站默认 | cleanzo/390/purrge | ✅ **已实现**（硬删除 opt-in） |
| 树图/占比视图 | 390(treemap) · cx-clear(3D 柱) | ✅ **增强为可下钻磁力树**（见 §6） |

### 1.1 参考项目"踩坑"给我们的硬约束

- **cx-clear**：`TargetKey(toolId, targetId)` 必须成对，否则不同工具同名项串删 —— 已实现。
- **cx-clear**：`OPTIONAL` 永不默认勾选 —— 已实现（`Risk.DefaultSelected()`）。
- **cleanzo**：`/library`、`Documents`、`Desktop` 等永不触碰 —— 已实现于 `safety.deniedByOSTree`。
- **sansheng**：生产目录红线 + "同盘归档不算备份" —— M1 引用门采纳。
- **390**：`UNKNOWN_MIN_SIZE >20MB` 才扫未知目录，避免噪音 —— 采纳阈值。

---

## 2. 功能清单（按模块）

### A. 识别与打标
- ★ 自动识别已安装 AI agent / CLI / 桌面应用（home 存在 + PATH 可执行 + 桌面 App 三要素）
- ★ 五级风险打标 + **新增 Recovery 恢复方式打标**（rebuild/download/leftover/gone）
- ✚ 桌面应用形态识别（CLI 与桌面 App 分开定位缓存）
- ✚ **孤儿目录识别**（agent 已卸载但缓存残留 → 整目录可回收）
- ✚ MCP server 归属识别（`mcpServers` JSON/TOML → 关联 `npm/_npx`、`uv` 的包）
- ✚ 依赖工具 ↔ agent 复用度（被几个 MCP 共用决定风险）
- ✚ codegraph / 索引缓存识别（仓库是否还在、索引是否过期）
- ✚ skill 本体 vs skill 运行缓存区分
- ✚ **引用检查门**（谁还在引用这个目录 —— AGENTS.md/README/脚本/ledger）
- ✚ 未知 AI 目录发现（`UNKNOWN_KEYWORDS` + 体积阈值，只展示不清理）

### B. 扫描与统计
- ★ 并行只读扫描（有界线程池 + 取消 + 进度）
- ★ 体积/文件数统计 + 风险分级
- ✚ **存储占比视图（磁力树，见 §6）**
- ✚ 年龄分桶 + "删 N 天前的能省 X" 滑块
- ✚ **旧版本清理**（`old_versions`：同名 runtime/updater 只留最新）
- ✚ Top 占用榜、累积最快榜

### C. 清理与安全（纵深防御）
- ★ 明细勾选清理、按 agent 清理、智能建议
- ★ 冻结计划 + inode 身份复核 + 漂移中止（cx-clear）
- ★ 符号链接监狱、近 24h 保护、默认废纸篓、历史撤销
- ✚ **引用检查门**（引用中 → 阻断并要求确认）
- ✚ **特殊降级**：`thread_history_*.sqlite` 只建议原生 `codex delete`，工具不手删
- ✚ 自定义排除规则、硬删除 opt-in + 二次确认

### D. 常驻与自动化
- ✚ 菜单栏常驻 + 低磁盘守护
- ✚ AI-first CLI（`scan/plan/clean/history/undo/schema`）
- ✚ 启动自动扫描、清理完成通知、每周健康报告

### E. 视图与信任
- ★ 存储占比磁力树（CPU 结构图式，见 §6）
- ★ 清理确认弹窗逐条列路径 + 后果说明
- ★ 生命体健康度 + 情绪引擎
- ✚ 首次运行只读诊断报告

---

## 3. AI 缓存清理清单（按类别）

> 风险定义：`⛔protected` 不可清理 · `🔴sensitive` 逐项/逐月提供，近24h保护 · `🟡regret` 建议归档 · `🟠confirm` 影响小 · `🟢safe` 默认可清 · `⚪unknown` 只展示

### 3.1 AI 编码 Agent 缓存

| Agent | 路径 | 内容 | 风险 |
|---|---|---|---|
| Claude Code | `~/.claude/projects/` | 会话记录（逐项目） | 🔴 |
| | `~/.claude/cache/` | 运行缓存 | 🟢 |
| | `~/.claude/shell-snapshots/` | shell 快照 | 🟢 |
| | `~/.claude/statsig/` | 实验/遥测 | 🟢 |
| | `~/.claude/.credentials.json` `settings.json` `skills/` | 凭证/配置/能力 | ⛔ |
| Codex | `~/.codex/sessions/` | 会话（逐月） | 🔴 |
| | `~/.codex/computer-use/` | 运行截图/操作缓存 | 🟢(run_safe) |
| | `~/.codex/plugins/cache` | 插件缓存 | 🟠 |
| | `~/.codex/packages/.../releases/` | 旧 release | 🟢(old_ver) |
| | `~/.cache/codex-runtimes/` | 运行时依赖（常比 ~/.codex 大） | 🟠(unknown→confirm) |
| | `~/.codex/thread_history_*.sqlite` | 会话库（**仅原生 `codex delete`**） | 🔴(降级) |
| | `~/.codex/logs_*.sqlite` | 遥测/日志历史 | 🟢 |
| | `~/.codex/state_*.sqlite` `goals_*.sqlite` `memories_*.sqlite` | **agent 记忆/目标/状态** | 🟡(regret，丢学习上下文) |
| | `~/.codex/.tmp/plugins` bundled-marketplaces | 插件/市场暂存（含 .sha/.lock） | 🟢 |
| | `~/.codex/magpie-models.json` | 模型路由配置（非权重，自定义路由丢失） | 🟠 |
| | `~/.codex/auth.json` `config.toml`(0600) `skills/` | 凭证/配置 | ⛔ |
| Cursor | `~/.cursor/projects/` | 工作区记录 | 🔴 |
| | `~/.cursor/computer-use-sidecar/` | sidecar 缓存 | 🟢 |
| | `~/.cursor/skills-cursor/` | skill 运行缓存 | 🟡 |
| | `%APPDATA%/Cursor/User/globalStorage/state.vscdb` | 会话 sqlite（原地编辑，不删文件） | ⛔ |
| | `~/Library/Caches/cursor-compile-cache` | 编译缓存 | 🟢 |
| Gemini | `~/.gemini/cache/` `tmp/` | 运行缓存 | 🟢 |
| | `~/.gemini/antigravity-cli/conversations` `brain` | 对话/工作记忆 | 🔴 |
| | `~/.gemini/settings.json` `oauth_creds.json` `skills/` | 凭证/配置 | ⛔ |
| **Grok CLI** | `~/.grok/downloads/grok-macos-*` | **自更新二进制（182M，大赢家）** | 🟢 |
| | `~/.grok/bundled/skills` workflows/roles | 捆绑技能/人格（更新恢复，自定义丢失） | 🟠 |
| | `~/.grok/docs/` completions/ | 捆绑文档/补全缓存 | 🟢 |
| | `~/.grok/settings_cache.json` models_cache.json | 缓存（名字即说明） | 🟢 |
| | `~/.grok/auth.json` config.toml version.json | 凭证/配置 | ⛔ |
| OpenCode | `~/.local/share/opencode/opencode.db` | **主会话库（48M，删了丢全部聊天）** | 🔴 |
| | `~/.local/share/opencode/snapshot/` | 文件快照（恢复用） | 🟠 |
| | `~/.local/share/opencode/log/` | 日志 | 🟢 |
| | `~/.config/opencode/service.json` opencode.jsonc | 服务令牌/配置 | ⛔ |
| Copilot CLI | `~/.copilot/cache/` | 运行缓存 | 🟢 |
| Goose / Continue / Aider / Qwen / Grok / Hermes | 各 home 下 `sessions/` `cache/` `tmp/` | 会话/缓存 | 🔴/🟢 |
| 通用 | `%LOCALAPPDATA%/<agent>-cli-nodejs/Cache` | CLI node 缓存 | 🟢 |

### 3.2 AI 桌面应用缓存（常被忽略的大头）

| 应用 | 路径 | 风险 |
|---|---|---|
| Claude Desktop | `%LOCALAPPDATA%/Claude-Data/*` `%APPDATA%/Claude` `AnthropicClaude` | 🟠 |
| ChatGPT Desktop | `%LOCALAPPDATA%/Packages/OpenAI.ChatGPT-Desktop_*` | 🟠 |
| Codex Desktop | `%LOCALAPPDATA%/Packages/OpenAI.Codex_*` `OpenAI/Codex` | 🟠 |
| Trae / Trae CN / Kiro / Qoder / Orca / WorkBuddy | 各 `~/Library/Caches/<app>` + `%APPDATA%` | 🟠 |

### 3.3 ★ Electron 更新器残留（本机实测最大头，见 §5）

| 模式 | 路径 | 风险 |
|---|---|---|
| ShipIt / Squirrel 更新暂存 | `~/Library/Caches/*ShipIt` | 🟢(old_ver) |
| 各家 updater | `~/Library/Caches/*-updater` | 🟢(old_ver) |
| BundleMigration | `~/Library/Caches/*BundleMigration` | 🟢 |
| Chromium 通用缓存 | `Cache`/`Code Cache`/`GPUCache`/`Service Worker`/`Partitions/*/` | 🟢 |

### 3.4 AI 模型运行时（模型权重强制保护）

| 运行时 | 路径 | 风险 |
|---|---|---|
| Ollama | `~/.ollama/models` | 🔴(模型，重下几十GB) |
| LM Studio | `~/.lmstudio/models` `~/.cache/lm-studio` | 🔴 |
| HuggingFace | `~/.cache/huggingface/hub` `datasets` `xet` | 🔴 |
| 扩展名保护 | `.safetensors .ckpt .pt .pth .onnx .gguf` | ⛔ |

### 3.5 开发工具依赖缓存（AI MCP 复用，按复用度调风险）

| 工具 | 路径 | 风险 | 复用说明 |
|---|---|---|---|
| npm | `~/.npm/_npx` | 🟢 | MCP 用 npx 启动的临时包 |
| npm | `~/.npm/_cacache` `_logs` | 🟢 | |
| pnpm | `~/Library/pnpm` | 🟢 | |
| uv | `~/.cache/uv` | 🟢 | 很多 Python MCP 用它启动 |
| pip | `~/.cache/pip` | 🟢 | |
| Go | `~/go/pkg/mod` `~/Library/Caches/go-build` | 🟢 | |
| Cargo | `~/.cargo/registry` | 🟢 | |
| nvm | 在用版本经别名链保护 | ⛔(在用) / 🟢(旧版本) | cleanzo `nvmKeep()` |
| Playwright | `~/Library/Caches/ms-playwright` | 🟠 | |

### 3.6 Skills / MCP / codegraph

| 类别 | 路径 | 风险 |
|---|---|---|
| Skill 本体 | `~/.claude/skills` `~/.codex/skills` `~/.gemini/skills` `~/.agents/skills` 等 | ⛔ |
| Skill 运行缓存 | 各 `skills-*` cache 子目录 | 🟡 |
| MCP 配置 | `mcp.json` `mcp_config.json` `.mcp.json` | ⛔ |
| MCP 运行缓存 | `npm/_npx` `uv` 里对应 server 的包 | 🟢(标注归属) |
| codegraph | `~/.codegraph` + 项目内 `.codegraph/` | 🟢(过期/孤儿) |

### 3.7 系统临时（agent 相关）

| 路径 | 风险 |
|---|---|
| `$TMPDIR/claude*` `node-compile-cache` `pytest-of-*` | 🟢 |
| `$TMPDIR/*-worktree-<pid>` | ⛔(pid 活跃/有锁) |

### 3.8 官方文档校准（区分"文档确认"与"实测确认"）

对 11 个工具拉取了官方文档逐条核对，分三档置信度标注。**关键修正：**

**🔴 重要架构约束 —— 凭证可能在 Keychain 而非文件：**
- **Claude Code** macOS 用 **Keychain** 存凭证；`.credentials.json` 只是 Linux/Windows 回退。
- **Codex** `cli_auth_credentials_store` 可设为 `keyring`（Keychain）。
- **结论：只扫文件的扫描器会漏掉这些凭证**。macOS 版必须同时把 Keychain 项标为 ⛔保护，
  否则可能误判"没有凭证文件"而放行清理。已记为 `registry` 的待办。

**各 agent 补充（文档确认的受保护项，比实测更多）：**
| Agent | 文档确认的 ⛔配置/凭证 |
|---|---|
| Claude Code | `CLAUDE_CONFIG_DIR` 可整体重定位；`commands/ subagents/ agents/ hooks/ rules/ workflows/` 全是配置；`.claude.json`(全局状态)、`CLAUDE.md`(记忆) |
| Codex | `history.jsonl`(提示历史，🔴) · `requirements.toml`(托管配置) · `log/codex-tui.log`(🟢) |
| Copilot CLI | `COPILOT_HOME` 可重定位；**`providers.json`(可能明文 API key)** · `mcp-oauth-config/` · `mcp-secrets/` 全 ⛔凭证；`session-state/`(🔴) |
| Gemini | `tmp/<project_hash>/shell_history`(🔴) · `oauth_creds.json`(文档未给文件名，实测确认) |
| Ollama | `~/.ollama/models`(blobs+manifests, ⛔模型) · `OLLAMA_MODELS` 可重定位 |
| HuggingFace | `hub/models--*/`(refs/snapshots/blobs, ⛔模型) · `.locks/` xet 暂存(🟢) |

**置信度标注（写入 registry 时带 tag）：**
- **文档确认**：npm(`_cacache`/`_npx` 官方明说"纯缓存删了安全") · uv(全 bucket 🟢) ·
  HF hub · Ollama models · LM Studio models · Copilot 配置树
- **实测确认但文档未列**：Codex `sessions/` · Gemini `oauth_creds.json` ·
  OpenCode `~/.local/share/opencode`（**官方文档完全没提 data 目录**）
- **完全未验证**：Goose（官方文档全部 404，本机也未装）—— registry 里标 `unverified`，
  只展示不清理

**一个真实约束（uv 官方警告）：** uv 文档明确"**never safe to modify the cache
directly**"，应引导用 `uv cache clean`/`prune`。npm 同理推荐 `npm cache clean`。
→ 对这类缓存，工具应**优先调用原生命令**而非手删文件，与 `thread_history sqlite`
的降级策略一致。记为 M1 的"原生命令优先"规则。

---

## 4. 风险分级 × 恢复方式（Recovery）二维矩阵

借鉴 cleanzo 的 `Recovery`，给每项同时标注**风险**和**如何恢复**：

| 风险 | rebuild（自动重建） | download（重新下载） | leftover（残渣，不需恢复） | gone（找不回） |
|---|---|---|---|---|
| 🟢safe | ✅ 多数缓存 | 旧版本/updater | ✅ ShipIt/日志 | — |
| 🟠confirm | — | 依赖缓存 | ✅ BundleMigration | — |
| 🟡regret | — | ✅ prompt历史/快照 | — | 部分 |
| 🔴sensitive | — | 模型权重 | — | ✅ 会话记录 |
| ⛔protected | — | — | — | — |

UI 文案据此生成："删除后自动重建" / "下次使用重新下载" / "无影响" / "找不回，建议归档"。

---

## 5. 本机实测发现（现实锚点，2026-11-29，逐目录 `du`/`ls` 实测）

这组数字颠覆了"清理 agent dotfolder 就够了"的直觉：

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

**结论一：updater 残留比所有 agent 缓存加起来大 13 倍，且全 🟢。** 这是相对"只扫
dotfolder"工具的核心价值。`*ShipIt`/`*-updater` 里的 `update.zip` 是已应用完的
暂存下载，删除零风险。

**结论二：依赖缓存是主战场**（7.6G），但因 MCP 复用必须按复用度调风险。

**结论三：dotfolder 只是入口**，真正空间在 `~/Library/Caches` 和 `go/pkg/mod`。

**结论四（关键安全区分）：App 数据 ≠ 缓存。** 例如 `com.qoder.app.stable/` 1.6G
里 `main.sqlite` 1.5G 是**会话库(🔴)** 而非缓存，`Code Cache`/`logs` 才是 🟢。
必须按子目录区分，不能整目录删。同理 orca 的 `ai-vault/`(会话搜索库)是 🔴。
JetBrains 是反例：`Caches/JetBrains` 783M 全是可再生的索引缓存(🟢)。

---

## 6. 存储占比视图（CPU 结构图式磁力树）

详细设计见 [STORAGE_MAP.md](./STORAGE_MAP.md)。要点：

- **可下钻嵌套 treemap（squarify）**：面积 ∝ 占用，颜色 = 风险/agent/类型（可切换）
- **点击下钻 + 面包屑回退**：`[整盘] › [用户] › [AI 相关 15GB] › [Codex 185M] › [computer-use 65M]`
- 默认根 = "AI 相关占用"聚合根，避免一进来全是无关系统大文件
- 点矩形 → 右侧出该节点下所有 Candidate 明细，可直接勾选清理
- 含 ⛔ 的节点加锁标记；"只看可清理"开关灰掉不可清子树
- 三视图：AI 占用 / 单 agent / 整盘概览（整盘只看不删）
- 纯函数布局 O(n)，小节点折叠为"其他"，ResizeObserver 响应式

---

## 7. 数据来源

- 本机实测：`du`/`ls` on macOS（2026-11-29），见 §5
- 参考项目逐文件：cleanzo(`aitools.go`/`junk.go`/`paths.go`/`toolchains.go`) · cx-clear(`core/.../tools/*Paths.kt`/`Cleaner.kt`/`Model.kt`) · 390(`rules.py`/`engine.py`/`web/app.js`) · purrge(`registry.json`/`classify.py`/`engines.py`) · sansheng(`triage.py`/`cards/agent-junk-locations.md`)
- 官方文档：Claude Code / Codex CLI / Cursor / Gemini CLI / Copilot CLI / OpenCode / Goose / Ollama / LM Studio / Hugging Face（各 agent 缓存 vs 配置 vs 凭证位置）
