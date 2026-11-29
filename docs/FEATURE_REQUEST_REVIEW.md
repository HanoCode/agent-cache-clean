# FEATURE_REQUEST_REVIEW.md — 外部功能需求清单评审

> 评审对象：一份外部提供的功能需求清单（核心清理能力 + 工具覆盖矩阵 + UI 交互）。
> 结论：**吸收 ~70%**，采纳其「策略 B」并落成可执行 backlog。
> 关联：[docs/REFERENCES.md](docs/REFERENCES.md)（参考项目调研）、
> [docs/SCOPE_EXPANSION.md](docs/SCOPE_EXPANSION.md)、[AGENTS.md](AGENTS.md)。
> 评审日期：2026-11-29。

---

## §0 决策记录（Decision B）

需求清单 §1.1 主张「官方命令优先，路径删除兜底」——即对 Ollama/npm/HF/brew 等**代为执行
第三方 CLI**。经评审，这与 AGENTS.md 的多条不可协商不变量冲突，故**不完全采纳**。

**采用策略 B（混合动作模型）**：

> - **官方命令类工具**（`ollama` / `brew` / `hf` / `huggingface-cli` / `runway` / `docker`）
>   → **measure-only**：只读测量体积 + 在 UI 里**复制官方命令引导**用户自行执行。**绝不 shell out**。
> - **自修复 / 可重建缓存类**（`npm` / `uv` / `pip` / pnpm / ComfyUI `temp/` / SD WebUI `cache/`）
>   → 走现有 `TargetContents` 路径删除（幂等、可重建，安全）。
> - **模型 blob / manifest / 索引类** → **永不手删**（与需求清单 §四 自身一致）。

### 为什么不 shell out（不变量依据）

| 不变量 | 冲突点 |
|---|---|
| 无网络、无任意代码执行 | 运行第三方 CLI = 执行任意二进制；PATH 上的 `ollama` 被替换即被利用 |
| 绝不 phone home | `hf cache rm` / `brew` 会联网；`brew cleanup` 可触发下载/升级 |
| 纯核心、薄边缘 | policy/safety 是纯函数；shell out 把不可 mock 的子进程 I/O 注入安全核心 |
| 删除必经 policy→clean 门控 | `ollama rm` 在子进程内直接改盘 → 产生**第二条删除路径**（明令禁止） |

需求清单自身给出了正确出路——其 UI 功能 #3「一键复制官方命令，让愿意用终端的用户自行执行，
**降低了工具自身的权限风险**」。这与 `SCOPE_EXPANSION.md` 已定的「检测 + 测量 + 引导官方 CLI、
本体只读呈现」完全一致。策略 B 正是把这一点制度化。

---

## §1 逐条评审结论

### §1.0 需求清单里已实现、且比清单更严格的部分（无需重做）

| 清单要求 | SenseScrub 现状 | 证据 |
|---|---|---|
| 风险分级 + 隔离区 | ✅ **超出**：6 级风险，不止清单 5 类 | `domain.go` `RiskProtected…RiskUnknown` |
| 隔离区 + 恢复 | ✅ 已实现：废纸篓 + `Undo()` + 撤销窗口 | `clean.go:197` / `history.go:92 Reversible` |
| Dry-run 预览 | ✅ 已实现 | `plan` / `PreviewOnly` 策略模式 |
| unknown 永不删 | ✅ 结构性锁定 | `Risk.Unknown.DefaultSelected()==false` |
| 保护登录态 | ✅ 按名/扩展名 force-protect | `registry.go` 各 agent `Protected` |
| 「不建议做的事」整节 | ✅ 独立复述了 AGENTS.md 不变量 | ——（外部验证我们守对了） |

> 关键洞察：清单建议「先做风险分级 + 隔离区」，但**这两项已做完**——它们正是 SenseScrub
> 领先 6 个参考项目的地方（见 REFERENCES.md §3.3）。因此实际次序应从**模型权重核心**起。

### §1.1 「官方命令优先」→ 采纳策略 B（见 §0）

不代为执行官方 CLI。改为 measure-only + 复制命令引导。**这是全清单唯一与架构冲突项，
也是最需要拍板的岔路口。**

### §1.2 「重复」类需要字节级判重 → **降级为 P2+，P0 不做**

清单 §1.2 主张把「字节级相同的文件（同一模型被 LM Studio 和 oMLX 各下载一份）」单列一类。
但当前扫描基于 **size + mtime**，无内容 hash。跨工具判重要么对数十 GB 模型做昂贵的内容 hash，
要么依赖 Ollama 的 SHA-in-filename（仅 Ollama 内有效，跨工具无效）。

→ **P0 不做跨工具判重**。改为：
- 单工具内可判重（如 Ollama 同 digest 多 tag 共享 blob）→ 引用计数处理（见 §1.4）。
- 跨工具疑似重复 → 仅**只读提示**「疑似重复，请用 `hf cache rm` 等官方工具核对」，不自动判定。

### §1.3 Agent 工作区 + 未提交变更保护 → 采纳，P0（已规划）

清单要求识别 worktree、拒绝清理含未提交 git 变更或 `.env` 的目录、区分构建产物 vs 源码。
这已在 `SCOPE_EXPANSION.md:87` 规划（新 `worktree` Kind，「有未提交变更 = 绝不删」落在
`regret`/`sensitive` + recency-guard）。**本评审确认为 P0**，与需求对齐。

### §1.4 共享缓存感知（HF 硬链接）→ 采纳，P0

清单正确指出：HF Hub 的 blob 被多工具共享，按文件夹大小估算会**高估**可释放空间；清理后需
`hf cache prune` 清孤立数据。

采纳，落为两项：
- **计算可释放空间时考虑硬链接/共享 blob 引用计数**（`depCacheDef` 注释已承诺的「复用度调险」）。
- **清理后提示**运行 `hf cache prune`（measure-only：只提示，不代为执行）。

cleanzo 的 digest 感知 blob 回收（`aimodels.go`）是现成蓝图。

### §1.5 UI 交互四项 → 全部采纳

- **Dry-run 预览**：已有，补「释放空间 vs 实际释放」的区分（见 §1.5-d）。
- **按工具分组**：现有 `.nav` 侧栏已支持，补分类筛选（模型/包管理器/工作区）。
- **一键复制官方命令**：新增，是策略 B 的关键承载——官方命令类工具的主 CTA 就是它。
- **清理后重新扫描验证**：补「**不以扫描时大小作承诺**」——Homebrew 显示大小 ≠ `brew cleanup`
  实际移除量。完成后重扫报告**实际**释放。

### §1.6 「不建议做的事」→ 全部接受，且部分已在不变量里

接受全部四条。其中「不删 Cursor/VS Code 的 IndexedDB/Local Storage」「不手删 Ollama blobs/」
「HF 缓存不 `rm -rf`」「无隔离区不给一键全清」——前三条已被 force-protect + measure-only 覆盖，
第四条由「默认废纸篓 + `Undo`」结构性满足。

---

## §2 三处必须偏离清单的地方（违反安全不变量）

清单本身有质量，但以下三行会违反不变量，需偏离：

| # | 清单原意 | 偏离为 | 理由 |
|---|---|---|---|
| 1 | **Draw Things**「模型文件可直接删」 | **measure-only / App 内管理** | 路径在 `~/Library/Containers/`（App Store 沙箱容器，存登录态）。`TODO.md:142` 已把 Containers 列为待加 OS 保护；`SCOPE_EXPANSION.md` 已明确 Draw Things **不注册清理目标**。清单自己也说「App 内管理更优」。 |
| 2 | **Runway**「检测 SQLite 索引损坏并提示重建」 | **只读诊断**：检测→警示 + 引导 | 「重建索引」= 修改应用状态。我们的边界是「只读观察 + 隔离区删除」，**不修别人的数据库**。 |
| 3 | 「官方命令优先」 | **策略 B**（§0） | 见 §0 不变量冲突表。 |

> 这三处偏离不是否定清单，而是把它纳入 AGENTS.md 的边界内。清单的价值在矩阵与「不要做的事」，
> 不在突破安全边界。

---

## §3 工具矩阵展开 = 可执行 backlog

> 每行 = 检测项 + 默认动作。**动作类型**只有三种：
> `M` = measure-only（测量 + 复制官方命令）、`C` = `TargetContents` 路径清理（可重建）、
> `X` = 永不清理（仅呈现/保护）。
>
> ⚠️ **路径可验证性**：本机（macOS）抽查结果标注。**absent 不代表清单错**，只代表未在本机
> 验证——落实现前须逐条在目标机器确认（仓库既有纪律，见 SCOPE_EXPANSION「动手前需逐条确认磁盘路径」）。

### §3.1 本地大模型运行器 —— **P0（当前完全未覆盖）**

| 工具 | 检测路径 | 动作 | 注意 | 本机 |
|---|---|---|---|---|
| Ollama | `~/.ollama/models` | **M** + 引导 `ollama rm <model>` / `ollama ps` | 不手删 `blobs/`/`manifests/`；blob 多 tag 共享需引用计数 | absent |
| LM Studio | `~/.cache/lm-studio` | **C**（关应用后） | 含 KV 缓存，可安全重建 | absent |
| oMLX (Mac) | `~/.omlx/cache/`、`~/.omlx/models/...` | `cache/`=**C**；`models/`=**M** | 观测到 41GB | **EXISTS** ✅ |
| llama.cpp | `~/Library/Caches/llama.cpp`（或 `LLAMA_CACHE`） | **M**（停 server 后删 `.gguf`） | 模型需重下 | absent |
| Hugging Face Hub | `~/.cache/huggingface/hub` | **M** + 引导 `hf cache rm` / `prune` | 硬链接共享，勿 `rm -rf`；见 §1.4 | **EXISTS** ✅ |
| HF Datasets | `~/.cache/huggingface/datasets` | **M** + 引导（可 `HF_DATASETS_CACHE` 重定向） | | 待测 |
| Transformers | `~/.cache/huggingface/transformers` | **M** + 引导 | | 待测 |

- [ ] 注册 `ollama` / `lmstudio` / `hf` / `omlx` / `llamacpp` 五个 measure/clean 目标。
- [ ] Ollama blob 引用计数（多 tag 共享同一 digest → 只报真正可回收的孤儿 blob）。
- [ ] HF 共享 blob 度量（按 inode 去重后算真实可释放，勿按目录大小高估）。
- [ ] 清理后提示 `hf cache prune`（仅提示，不代执行）。

### §3.2 生图 / 视频工具 —— **P2**（部分已在 SCOPE_EXPANSION）

| 工具 | 检测路径 | 动作 | 注意 |
|---|---|---|---|
| ComfyUI | `models/` 各子目录；`temp/` | `temp/`=**C**；`models/`=**M**/置信度 | 孤儿模型 <60% 置信度 → 提示确认 |
| SD WebUI | 根 `cache/`、`tmp/` | **C** | 可 `--clean-cache` |
| Fooocus | `%LocalAppData%\Temp\fooocus` | **C** | 可 `--temp-path` 重定向 |
| Draw Things (Mac) | `~/Library/Containers/Draw Things/...` | **X / measure-only** | 沙箱容器，见 §2偏离#1 |
| Runway (Mac) | `~/.runway/cache` | **M**（只读诊断）+ 引导 `runway clean` | 索引损坏→仅警示，见 §2偏离#2 |

- [ ] ComfyUI `temp/` 注册 `TargetContents`（安全重建）。
- [ ] ComfyUI `models/` 只读呈现 + 置信度标注（对标 cx-clear 置信度逻辑）。
- [ ] Draw Things / Runway 按偏离结论仅 measure-only。

### §3.3 编程 Agent —— **P0/P1**（部分已覆盖）

| Agent | 检测目标 | 动作 | 现状 |
|---|---|---|---|
| Claude Code | `~/.claude` 工作区/会话 | 不碰 transcripts/checkpoints；仅清构建产物 | ✅ 已覆盖（projects/cache/snapshots/telemetry） |
| Cursor / Windsurf | `CachedData`/`GPUCache`/`logs` | **C**；跳过 IndexedDB/Local Storage | ⚠️ Cursor 已覆盖，Windsurf 未 |
| Codex worktree | `~/.codex/worktrees/` + `node_modules` | 新 `worktree` Kind | ⏳ 已规划（P0） |
| Kiro / Qoder / OpenCode 等 | 参见支持列表 | 扩展适配器 | OpenCode 已有，Kiro/Qoder 未 |

- [ ] Codex worktree Kind + 未提交 git 变更守卫（P0，对齐 §1.3）。
- [ ] 工作区区分「构建产物（可删）」vs「源码/配置（保留）」vs「`.env`（永不碰）」。
- [ ] Windsurf 注册（走 `agents.d` 声明式，无需改引擎）。
- [ ] Kiro / Qoder 适配器（P1，走 `agents.d`）。

### §3.4 包管理器与运行时 —— **P1**（现仅 npm+uv）

| 工具 | 官方命令 | SenseScrub 动作 | 备注 |
|---|---|---|---|
| npm | `npm cache clean --force` | **C**（`~/.npm/_cacache` 已有） | 自修复，仅回收空间时清 |
| Yarn | `yarn cache clean` | **M**（Mac `~/Library/Caches/Yarn`） | 可设上限 |
| pnpm | `pnpm store prune` | **M** + 引导（仅删未引用包） | |
| Homebrew | `brew cleanup` / `--prune=all` | **M** + 引导 | `--prune=all` 会删当前版本下载 |
| pip | `pip cache purge` | **C**（先 `pip cache dir` 定位） | |
| uv | `uv cache clean` | **C**（`~/.cache/uv` 已有） | 目录锁文件保留 |
| Docker | `docker system/builder prune` | **M** + 引导 | **不删虚拟磁盘**；build cache 单独 |

- [ ] 扩展 `depcache`：新增 yarn/pip（**C**）+ pnpm/Homebrew/Docker（**M**，引导命令）。
- [ ] Docker 明确**永不删虚拟磁盘**，只呈现 build cache。

### §3.5 UI 四项 —— **P1**

- [ ] Dry-run 补「扫描大小 vs 实际释放」区分（不以扫描大小作承诺）。
- [ ] 分类筛选（模型 / 包管理器 / 工作区 / 生图视频）。
- [ ] 官方命令类工具的主 CTA = **一键复制命令**（策略 B 承载点）。
- [ ] 清理后重扫报告**实际**释放空间。

---

## §4 排期建议（修正需求清单的优先级）

需求清单建议「先做风险分级 + 隔离区 + 三模型核心」。**修正**：风险分级与隔离区**已完成**，
故实际次序：

| 优先级 | 项 | 依据 |
|---|---|---|
| **先决** | **策略 B 已拍板**（§0）——它决定模型核心的设计形态 | 不定则后面全返工 |
| **P0** | 模型权重核心：Ollama / HF / LM Studio（§3.1，走 M/C 混合） | 最大可回收池；oMLX/HF 本机已验证存在 |
| **P0** | Codex worktree + 未提交变更守卫（§3.3） | 编程 agent 磁盘大头；已规划 |
| **P0** | HF 硬链接共享度量（§1.4） | 避免「高估可释放空间」的诚实性问题 |
| **P1** | 包管理器扩展 + UI 四项（§3.4/§3.5） | 多为纯路径 + `TargetContents`，便宜 |
| **P2** | 生图/视频工具 + 跨工具判重（§3.2 / §1.2） | 判重是未解问题，降级 |
| **P3** | AI 会话保留清理 | 正交能力，大工程 |

**跨工具判重（清单「重复」类）与跨工具引用计数是不同的两件事**：后者（HF/Ollama 单生态内
inode/digest 去重）P0 做；前者（LM Studio vs oMLX 字节级判重）P2+ 做。

---

## §5 与既有文档的关系

- 本文的 P0–P3 与 [docs/REFERENCES.md](docs/REFERENCES.md) §5 的 ROI 表**一致且互补**：
  REFERENCES 回答「对标参考项目缺什么」，本文回答「外部需求要什么 + 哪些不能做」。
- §3 矩阵展开后应回填 [TODO.md](TODO.md) 的「参考调研驱动的覆盖缺口」区（勾选项）。
- 三处偏离（§2）与策略 B（§0）若与 `AGENTS.md`/`SCOPE_EXPANSION.md` 冲突，以后者为准。

---

## 附录：本机验证抽查（2026-11-29，macOS）

| 目标 | 结果 |
|---|---|
| `~/.omlx/cache` | **EXISTS** ✅（oMLX 是真实消耗） |
| `~/.cache/huggingface/hub` | **EXISTS** ✅（HF 是真实消耗） |
| `~/.ollama/models` / `~/.cache/lm-studio` / `~/Library/Caches/llama.cpp` / `~/.runway/cache` / `Draw Things` | absent（未在本机安装；**不代表清单错**，落实现前须在目标机器实测） |
| CLI 在 PATH | `npm`/`pnpm`/`brew`/`uv` FOUND；`ollama`/`yarn`/`pip`/`hf`/`docker`/`runway` absent |

> 这份抽查本身印证了策略 B 的一个好处：**measure-only + 复制命令**对「CLI 不在 PATH」的工具
> （如 `hf`、`runway`）天然优雅降级——我们只需呈现路径体积与推荐命令，不依赖该 CLI 存在。
