# PLUGINS.md — 插件系统设计（M3）

> 目标：让 SenseScrub 的 agent/缓存规则**可扩展**，无需重新编译即可识别新 agent，
> 同时为后续原生插件（检测器、清理钩子、UI 面板）预留运行时。

## 设计原则

1. **声明式优先**：90% 的新 agent 只是"知道它的目录在哪、哪些受保护"——用数据文件解决。
2. **内置=默认插件**：内置 agent 定义与外部插件走同一套加载路径，保证一致性。
3. **安全不变量不可被插件削弱**：插件只能*增加*受保护项、只能*收紧*风险；不能把
   `protected` 降级，不能绕过 `policy`/`safety`。插件输出经过同一 safety gate。
4. **隔离失败**：一个坏插件不拖垮扫描；它被标记为 failed，错误上报给 UI/CLI。
5. **无网络、无任意代码执行**（声明式阶段）。原生插件（M3b）才引入沙箱运行时。

## 两层结构

### P0 — 声明式 `agents.d/`（本次实现）

目录：`<config>/sensesearch/agents.d/*.yaml`（也支持 `.yml`/`.json`）

每个文件定义一个或多个 agent。格式与 `domain.Agent` 一一对应：

```yaml
apiVersion: sensesearch/v1
kind: Agent
metadata:
  id: windsurf
  name: Windsurf
  color: "#0ea5e9"
  home: "~/.windsurf"
  bin: windsurf
  desktopApp:
    darwin: ["/Applications/Windsurf.app"]
    windows: ["%LOCALAPPDATA%\\Programs\\Windsurf\\Windsurf.exe"]
spec:
  components:
    - id: cache
      label: 运行缓存
      kind: other
      targets:
        - id: cache
          relPath: "Cache"
          kind: other
          risk: safe
          description: "运行缓存，删除后自动重建"
          cleanup: contents
    - id: sessions
      label: 会话记录
      kind: session
      targets:
        - id: sessions
          relPath: "sessions"
          kind: session
          risk: sensitive
          description: "历史会话，删除后无法找回"
          cleanup: contents
  protected:
    - "settings.json"
    - "config.json"
```

**加载顺序**：内置 → 系统 `agents.d` → 用户 `agents.d`。同 id 后加载覆盖先加载
（用户可覆盖内置 agent 的某个目标风险——但只能收紧，不能放松；见校验）。

**校验规则（加载时强制）：**
- `id` 必填、`[a-z0-9][a-z0-9-]*`
- `risk` 必须是已知枚举
- **不允许降级保护**：若内置定义某路径为 protected/sensitive，插件不能改成 safe/confirm
- `relPath` 不允许绝对路径、不允许 `..` 逃逸
- `cleanup` 仅允许 `contents|directory|file|glob|stale_versions`
- 解析失败 → 该文件标记 failed，记录原因，不影响其他文件

### P1 — 插件运行时（manifest + registry，受 magpie pluginrt 启发）

Go 接口，供内置和未来原生插件统一使用：

```go
// Plugin is a unit of extension. Declarative agents.d files are compiled into
// a staticPlugin; native plugins (M3b) implement this interface directly.
type Plugin interface {
    Manifest() Manifest
    Agents(env paths.Env) []domain.Agent
}

// Manifest describes a plugin.
type Manifest struct {
    ID      string // "builtin.claude", "user.windsurf", "community.foo"
    Name    string
    Version string
    Source  string // "builtin" | "agents.d" | "native"
    Path    string // file path for declarative plugins
}
```

`plugin.Registry` 持有加载后的插件列表，暴露 `Agents(env)` 聚合所有 agent 定义，
并应用安全校验（收紧-only）。Scanner/CLI/GUI 只依赖 `plugin.Registry`，不再
直接调 `registry.Builtins()`。

### P2 — 原生插件（M3b，未来）

- 独立进程/wasm 沙箱，JSON-RPC 通信（不在本进程内执行任意代码）
- 能力声明：`detect`、`scan.extra`、`clean.hook`、`ui.panel`
- 签名/来源信任策略
- `docs/PLUGINS_NATIVE.md` 单独设计后再做（遵守 AGENTS.md：先设计后引入）

## 安全不变量（插件不得违反）

- 插件**不能**把 `RiskProtected` / `RiskUnknown` 项变成可选。
- 插件**不能**注册 `os.Remove` / 直接写盘的钩子；清理仍只走 `policy→clean`。
- 插件**不能**扩大扫描范围到 OS 受保护目录树（`safety.deniedByOSTree` 仍然拦截）。
- 插件定义的 `protected` 条目会被合并进 safety 守卫（只增不减）。
- 声明式插件无网络、无执行能力，只是数据。

## CLI

```
sensesearch plugins list           # 已加载插件及状态（ok/failed/shadowed）
sensesearch plugins validate <f>   # 校验一个 agents.d 文件
sensesearch plugins dir            # 打印 agents.d 目录路径
```

## 迁移

- `internal/registry.Builtins()` 保留为内置定义来源，但被 `internal/plugin`
  包装。对外 API 逐步从 `registry.Registry` 迁到 `plugin.Registry`。
- `scan.Scanner` 接受 agent 列表，不关心来源——无需改动。
