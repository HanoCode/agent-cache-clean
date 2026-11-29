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

### P2 — 安装 / 存储 / 仓库（M3，已实现）

插件包（plugin package）是一个含 `plugin.yaml` 的目录。安装态存在
`<Config>/sensesearch/plugins/installed.json`（原子写 temp+rename）。受 magpie
`internal/plugin/store.go`/`market.go`/`dist.go` 启发，但**不移植其 Bun/JS 运行时**。

- **包格式**：`plugin.yaml`（apiVersion `sensesearch-plugin/v1`、kind `declarative|native`、
  id 须等于目录名）。manifest 内所有路径必须锁在包内；包内任何 symlink → 拒绝。规范见
  [plugins.md](../plugins.md)。
- **安装态**：`Entry{ID,Name,Version,Kind,Spec,Enabled,InstallPath,Sha512,Capabilities,Entry}`。
  路径经 `paths.Env.Config()` 派生 ⇒ FAKE_ROOT 自动整体重定向。
- **仓库**：`registry.json`（`Listing`，download 带固定 sha512）+ `//go:embed market.json`
  内置离线兜底；`SENSESSEARCH_MARKET_URL` 可覆盖，`=off` 仅用内置副本；成功抓取缓存到
  `Cache()/sensesearch/market/`。
- **网络**：唯一网络面是叶子包 `internal/netfetch`（stdlib `net/http`，GET-only、无 body/凭据/
  cookie、响应上限）。一条 import 守卫测试强制"除 `netfetch` 外无人 import `net/http`"。仅在
  显式 `install`/`update`/`market refresh` 时联网；`scan`/`plan`/`agents`/`schema`/`plugins list`
  与原生宿主从不联网。
- **完整性**：只接受 `.tar.gz`，流式算 sha512、常量时间比对固定值；tar 加固（拒绝对路径/`..`/
  symlink/hardlink/device/越界成员/超大小）；解到 `<id>.tmp-*` 再 rename 到 `<id>/`；解包后重跑包校验
  （完整性 ≠ 可信）。缺固定 hash 的 artifact 永不安装。
- **安装来源**：`local:<path>`（无网络）、`http(s)://…tar.gz`（需 `--sha512`）、`market:<id>`。
  git 来源暂缓（避免第二处 `os/exec`）。
- **卸载安全**：`Uninstall` 只删 `PluginDir/<id>`（插件代码/数据，非用户数据）；记录路径若漂移出
  `PluginDir` → 拒绝（守卫测试 `TestUninstallOnlyTouchesPluginDir`）。

### P3 — 原生插件运行时（M3，已实现）

- **进程隔离 + stdio JSON-RPC**：每个原生插件一个子进程，换行分隔 JSON（仅 `encoding/json`+
  `bufio`，零反射，刻意不用 `net/rpc`）。lock-step 一问一答。
- **能力位**：`agents`（贡献定义）、`detect`（只读检测）、`hooks`（只读清理通知）、`ui`（面板，桥实现后启用）。
- **硬边界：无删除权**。协议无 delete/remove/clean 方法，`pluginsdk` 也无对应调用；删除仍只走
  `policy→clean`。`hooks` 只**接收** plan 数据副本，输出只能收紧。
- **同一闸门**：原生插件返回的 agent 定义是**声明式字节**，经 `CompileDeclarativeBytes` —— 与手写
  `agents.d` **字面上同一套**校验器；降级尝试被拒、插件 fail-closed（`failed` 且不贡献 agent）。
- **启动安全**：entry 须 `Within(installPath)`、`Lstat` 为普通文件（非 symlink）、**每次启动重验
  sha512**，篡改 → 拒绝启动；子进程 env 用最小 allow-list（PATH/HOME/插件ID/FAKE_ROOT），不泄漏 secret；
  stderr 进环形缓冲供 `Status.Why`，绝不占 stdout；`Close()` kill+Wait 收割。
- **公共 SDK**：`pluginsdk`（仓库根，仅 stdlib，不 import `internal/*`，外部作者可独立构建），
  提供 `Handler{Init; Agents}` + `Serve(h)`。

## 安全不变量（插件不得违反）

- 插件**不能**把 `RiskProtected` / `RiskUnknown` 项变成可选（只能收紧；声明式与原生走同一套校验）。
- 插件**不能**注册 `os.Remove` / 直接写盘的钩子；清理仍只走 `policy→clean`。原生插件**无删除权**
  （协议与 SDK 都不暴露）。
- 插件**不能**扩大扫描范围到 OS 受保护目录树（`safety.deniedByOSTree` 仍然拦截）。
- 插件定义的 `protected` 条目会被合并进 safety 守卫（只增不减）。
- 声明式插件无网络、无执行能力，只是数据。
- **永不主动联网/回传扫描数据**：网络只在显式 install/update/market refresh 时发生，GET-only，
  不发送任何被扫描路径或内容。

## 加载顺序（收紧-only 的承重结构）

`LoadFromEnv`：**内置 → 用户 `agents.d` → 已安装声明式 → 已安装原生**。安装在最后是刻意的：
`Build` 的收紧-only 合并让后到叠加只能增/收紧，故用户/仓库插件可细化内置但**不能削弱**。
每个坏插件成为一条 `failed` 状态、不贡献 agent（隔离失败、fail-closed）；`Build`/`tightenMerge`
本身不改 —— 收紧-only 仍只在一处强制。

## CLI

```
sensesearch plugins list [--json]                 # 已加载插件及状态
sensesearch plugins validate <file|dir>           # 校验声明式文件或插件包
sensesearch plugins dir                           # 插件目录 + 记录路径
sensesearch plugins install <spec> [--sha512 H]   # 联网(market/https)或本地
sensesearch plugins uninstall <id>                # 卸载
sensesearch plugins update [id] [--check]         # 更新（--check 只列）
sensesearch plugins market [list|refresh|show]    # refresh 联网
sensesearch plugins enable|disable <id>           # 仅改 store，不删文件
```

只有 `install`/`update`/`market refresh` 联网，且都需显式输入；无后台、无自动。

## 迁移

- `internal/registry.Builtins()` 保留为内置定义来源，但被 `internal/plugin`
  包装。对外 API 逐步从 `registry.Registry` 迁到 `plugin.Registry`。
- `scan.Scanner` 接受 agent 列表，不关心来源——无需改动。
- 开发者向规范（包格式/协议/能力位/发布）：[plugins.md](../plugins.md)。
