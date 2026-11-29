# SCOPE_EXPANSION.md — 清理能力扩展设计说明（生图 / 视频生成 / 更完整的编程 Agent 生态）

> 把 SenseScrub 的覆盖面从「编码 agent 缓存」扩展到 **AI 生图、视频生成、
> 更完整的编程 Agent 生态**，并按**本地模型文件**与**运行时缓存/工作区**
> 两条线重新梳理。
>
> 本文档是**设计说明**，不是实施记录。里面的磁盘路径来自外部调研，尚未像
> [ARCHITECTURE.md 附录 A](./ARCHITECTURE.md) 那样在真实机器上验证；落成
> `RelPath` 前必须逐条核实。所有机制性描述均基于当前 Go 源码。

---

## 0. 一句话结论

绝大部分扩展内容能直接套进现有 `Agent / Component / Target` 模型，**不需要新增任何一层**。
唯一真正会冲击现有安全设计的是：**生图工具的模型目录落在 OS 保护 / 沙箱区域**（macOS 的
`~/Documents/ComfyUI`、Draw Things 的 `~/Library/Containers`）。这必须在
`safety` 层先加固，**然后**才能注册这些 agent。

**核心原则（不可动摇）**：SenseScrub 可以为模型权重**测量体积并呈现**，但**绝不自动删除**。
这正是产品承诺「它绝不会销毁任何你无法找回的东西」，也是它区别于
`agent-gc` / `zclean` / `AI Cache Manager` 的地方。

---

## 1. 现有机制盘点（扩展会踩到什么）

扩展前先确认现有代码已经保证了什么、还缺什么。以下均有源码依据：

| 机制 | 位置 | 现状 | 对本次扩展的意义 |
|---|---|---|---|
| 模型权重扩展名强制保护 | `safety.ProtectedExtensions` ([safety.go:50](../internal/safety/safety.go)) | `.safetensors .ckpt .pt .pth .onnx .gguf` 在**任意位置**拒绝（`Judge` 第 2 步） | ✅ 注册生图 agent 后，权重天然双锁（风险级 + 扩展名），**无需新 safety 代码** |
| 模型类型 | `domain.KindModel` ([domain.go:73](../internal/domain/domain.go)) | 已存在 | ✅ 直接复用 |
| 五级风险 + 可选性 | `domain.Risk.Selectable()` ([domain.go:44](../internal/domain/domain.go)) | `protected`/`unknown` 结构性不可勾选 | ✅ 模型目录标 `protected` 后 UI/CLI 都无法解锁 |
| Target 路径模型 | `Target.RelPath` + `Env.ResolveUnder` ([paths.go](../internal/paths/paths.go)) | 单条斜杠路径，锚定在 `Agent.Home` | ❌ **无按 OS 区分路径**——Fooocus/ComfyUI 需每 OS 不同锚点 |
| OS 受保护树（darwin） | `deniedByOSTree` ([safety.go:202](../internal/safety/safety.go)) | 仅 `Library/{Keychains,Mobile Documents,CloudStorage,Mail,Messages}` | ❌ **未保护 `~/Documents`**（Windows 保护了）；未保护 `Library/Containers` |
| OS 受保护树（windows） | `deniedByOSTree` ([safety.go:220](../internal/safety/safety.go)) | `Documents/Desktop/Pictures/Music/Videos` + AppData 凭据角 | ✅ Windows 侧已覆盖用户文档树 |
| 复用度调险 | 注释见 [registry.go:362](../internal/registry/registry.go) | **只在文档里**；`grep -i reuse internal/plan/plan.go` 为空 | ❌ 共享缓存最关键的机制尚未实现 |

> ⚠️ 文档/代码不一致：`depCacheDef` 注释称 tagger 会「基于复用度调险（ARCHITECTURE §6.3）」，
> 但 planner 里并无 reuse 逻辑。对依赖缓存是潜在隐患，对共享模型缓存则是**关键缺口**（见 §4）。

---

## 2. 第一条线 —— 本地模型文件

### 2.1 缺口（必须先补）

1. **macOS 未保护 `~/Documents`**。`~/Documents/ComfyUI/models` 今天只靠规则标 `protected`
   才安全。鉴于最高准则，应把 `Documents`（可含 `Pictures`/`Movies`）加入 darwin 保护树，
   作为**前置条件**而非可选优化。先注册 ComfyUI 桌面版再加保护 = AGENTS.md 要求拒绝的那类改动。
2. **沙箱容器未保护**。Draw Things 模型在 `~/Library/Containers/...`，`Library/Containers`
   与 `Library/Group Containers` 都不在 darwin 保护列表。它们存应用状态 + 登录态，
   应加入保护树，并**不注册 Draw Things 清理目标**（最多只读呈现）。高风险换近零回收。
3. **孤儿模型发现是另一个产品**。`ComfyUI-Model-Cleaner` / `modelhog` / `AI Cache Manager`
   的能力（找出工作流不再引用的模型）需解析工作流图 / 引用计数，属**只读分析功能**，
   排进 M3/M4，不挂到 `registry`。

### 2.2 各工具姿态

| 工具 | 模型位置 | 姿态 |
|---|---|---|
| ComfyUI | `ComfyUI/models/**`（checkpoints/loras/vae）；桌面版 `~/Documents/ComfyUI/models` | 注册目录 **protected**，只读呈现体积 |
| ComfyUI `model_manager_cache/` | 孤儿模型 | **sensitive**，绝不预选；权重仍被扩展名保护；推荐官方 CLI / 手动 |
| A1111 | `<webui>/models/**` | protected；webui 根靠 env/PATH 检测（无固定 home） |
| Fooocus | 权重打包在应用内 | 无需注册 |
| Draw Things | App 容器 | 不注册；把 `Library/Containers` 加入保护树 |
| llama.cpp | `~/Library/Caches/llama.cpp`（`.gguf`） | **可放心呈现**——`Library/Caches` 不在保护范围，`.gguf` 又被扩展名保护 |

---

## 3. 第二条线 —— 运行时缓存 / 工作区

多为在既有模式上加 `TargetContents` / `TargetDirectory`，低风险高价值：

- **ComfyUI**：临时图像、日志、重定向输出目录 → `temp`/`log`，`safe`/`confirm`。
  `extra_model_paths.yaml` 属 `config.toml` 一类 → 加进 `ProtectedNames`。
- **A1111**：`cache/`、`tmp/` → `safe`；`--clean-cache` 本质即「这些安全可清」。
- **Fooocus**：`%LocalAppData%\Temp\fooocus`（Win）/ `$TMPDIR/fooocus`（Mac）→ `temp`，
  `safe`，可考虑 `RunSafe: true`（同 Cursor temp）。**锚定临时目录、非 home** → 见 §5 前置条件。
- **Runway**：`~/.runway/cache` → `safe`，但索引损坏（`runway clean` 失效、缓存暴涨却显示
  「无条目」）需一条显式「强制清空 `~/.runway/cache`」路径。坏掉的正是「清空目录内容」这个
  常规心智模型，值得 `Description` 注明 + 专门 confirm。
- **AnimateDiff**：无全局缓存——模型在 SD/ComfyUI 的 `animatediff_models` 下，已被这些
  agent 的保护模型目录覆盖。无需新增。
- **编程 Agent**：
  - Codex `~/.codex/worktrees/`（重复 `node_modules`）→ **新 `Kind` 候选 `worktree`**。
    「有未提交变更 = 绝不删」已落在 `regret`/`sensitive` + recency-guard 范畴。
  - OpenCode `~/.cache/opencode/packages/**/node_modules` → 并入现有 `depcache`。
  - Cursor / Windsurf：保护 `IndexedDB` / `Local Storage` / `workspaceStorage`；
    安全清理 `CachedData` / `Cache` / `GPUCache` / `logs`。
  - 其余（Gemini CLI、Aider 等）沿用现有 agent / 检测机制。

### 3.1 前置条件：`Target` 无按 OS 路径

Fooocus/ComfyUI 需**每 OS 不同锚点**（`%LocalAppData%\Temp` vs `$TMPDIR` vs `~/Documents`）。选项：

1. 每平台变体各做一个 agent（难看，重复）。
2. **给 `Agent` 加 `HomeByOS map[string]string`**（与已按 OS 区分的 `DesktopAppSpec` 一致）。← 推荐
3. 在 `Target` 上加 `RelPathWin`/`RelPathDarwin` 覆盖项。

选 **#2**：一个 agent、按 OS 的 home，与 `Desktop` 现有做法一致。

---

## 4. 共享模型缓存层 —— 最需认真设计

HuggingFace（`~/.cache/huggingface/hub`）、Torch（`~/.cache/torch`）、CLIP、imaginAIry、
llama.cpp 是跨工具**共享**缓存。

1. **复用度风险只在文档里，代码未实现**（见 §1 末）。删 `~/.cache/huggingface/hub` 不只影响
   A1111，会同时打断 ComfyUI、Fooocus 及任何 `transformers` 脚本。**在**把这些注册为可清之前，
   要么实现 reuse 维度，要么把共享关系显式写进 `Description` + 标 `sensitive`。
   **先做后者**，前者单独立项。
2. **扩展名保护让整缓存清理「安全但没用」**。对 `~/.cache/huggingface/hub` 做 `contents` 时，
   里面 `.safetensors`/`.gguf` 被 `Judge` 拒绝 → 只释放小元数据，多 GB 权重留在原地。
   诚实答案与外部调研一致：**不要对共享缓存 `rm -rf`；引导到 `hf cache rm` /
   `huggingface-cli delete-cache` / `hf cache prune`**。故 SenseScrub 在此扮演
   **检测 + 测量 + 说明 + 引导到官方 CLI**，而非删除。这是一种新的**动作类型**
   （「委托给官方工具」），也是本次扩展唯一真正隐含的新机制，可干净套进能力模型
   （`policy.Capability`）。

---

## 5. 建议推进顺序（遵守 AGENTS.md「添加前先问」）

**前置条件（先做，属 safety 非功能）**
- darwin `deniedByOSTree` 加 `Documents`/`Pictures`/`Movies`。
- darwin 加 `Library/Containers` + `Library/Group Containers`。
- `ProtectedNames` 加 `extra_model_paths.yaml`、`config.txt`、`ui_config.json`。
- 实现 `Agent.HomeByOS`（为锚定临时目录的工具）。

**第一条线（低风险高价值）**
ComfyUI temp/logs → A1111 cache/tmp → Fooocus temp → Runway cache（+强制清空）→
Cursor/Windsurf 应用数据 → Codex worktrees（新 `worktree` Kind）→ OpenCode depcache 并入。

**第二条线共享缓存（需 reuse / 官方 CLI 决策）**
为 HF/Torch/CLIP/imaginAIry/llama.cpp 建一个 `genmodelcache` 子系统 agent——
只读呈现，删除委托官方 CLI。

**模型目录回收（孤儿发现、Draw Things）**
推迟到 M3/M4，作为只读分析功能。

---

## 6. 依据说明

- **机制部分已验证**：读自 `domain` / `safety` / `registry` / `paths` / `policy` / `plan`
  的实际 Go 源码。
- **较新工具的具体磁盘路径未验证**：Runway `~/.runway/cache`、OpenCode 缓存布局、
  Fooocus 临时目录、Draw Things 容器等来自外部调研，非本仓库。`ARCHITECTURE.md` 附录 A
  只验证了最初那批编码 agent 的拓扑。**路径写错的后果**：要么漏掉目标、要么走进无关用户数据。
  落成 `RelPath` 前需在真实机器上逐条核实（同附录 A 的做法）。
