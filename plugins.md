# plugins.md — 插件开发规范（SenseScrub）

> 面向**插件作者**的规范：插件是什么、包格式、声明式参考、原生协议、安全模型、仓库与发布。
> 架构/设计记录见 [docs/PLUGINS.md](docs/PLUGINS.md)。本文件描述「怎么写一个插件」，
> PLUGINS.md 描述「系统为什么这样设计」。

SenseScrub 的插件系统让你**无需重新编译**就能扩展 agent/缓存规则。它受
[magpie](https://github.com/yetone/magpie) 启发，但**不移植 magpie 的 Bun/JS 运行时**：
SenseScrub 是一个会在别人机器上删文件的工具（见 [AGENTS.md](AGENTS.md) 的 prime directive），
因此这里走两条更安全的路：

- **声明式插件** —— 纯数据（YAML/JSON），无代码执行、无网络。覆盖 90% 的需求（"知道某 agent
  的目录在哪、哪些受保护"）。
- **原生插件** —— 一个隔离子进程，通过 stdin/stdout 的 JSON-RPC 与宿主通信。它能贡献 agent
  定义等**数据**，但**永远没有删除权**。

---

## 1. 插件是什么

一个插件是一个**包目录**（plugin package），根有一个 `plugin.yaml`。两种内容形态：

| 形态 | 里面有什么 | 能做什么 | 适合 |
| --- | --- | --- | --- |
| `kind: declarative` | `agents/*.yaml`（`sensesearch/v1` 数据） | 贡献新的 agent/缓存/受保护规则 | 绝大多数插件 |
| `kind: native` | 声明式数据 **+** 一个分平台可执行文件 `bin/<GOOS_GOARCH>/agent` | 通过协议贡献 agent 定义等数据 | 需要计算/外部交互的插件 |

四种**能力位**（capability，仅 `kind: native` 声明）：

| 能力 | 授予 | 删除权 |
| --- | --- | --- |
| `agents` | 贡献 agent 定义 | **无** —— 走与手写文件同一套收紧-only 校验 |
| `detect` | 额外只读检测信号 | 无 |
| `hooks` | 只读的 plan/clean 通知（观察/标注/警告） | **无** —— 硬边界，见 §5 |
| `ui` | 向 GUI 贡献一个面板描述（GUI 桥实现后启用） | 无 |

**插件绝不能做**（由系统强制，不是约定）：

- 不能把 `protected`/`sensitive` 降级为 `safe`/`confirm`（只能收紧）。
- 不能删除、写入或修改任何文件 —— 协议里**没有** delete/remove/clean 方法，SDK 也不暴露。
- 不能绕过 `policy`/`safety`；删除仍只走 `policy → clean`。
- 不能跟随软链接；包内任何 symlink 都会被拒绝。

---

## 2. 包格式

```
my-plugin/
  plugin.yaml          # 必需，恰好一个
  agents/
    something.yaml     # kind: declarative 至少一个；kind: native 可选
  bin/                 # kind: native 才有，分平台
    darwin_arm64/agent
    linux_amd64/agent
    windows_amd64/agent.exe
```

### `plugin.yaml`（精确 schema）

```yaml
apiVersion: sensesearch-plugin/v1   # 唯一接受的值
kind: declarative                   # declarative | native
id: my-plugin                       # [a-z0-9][a-z0-9-]*，必须等于目录名
name: My Plugin
version: 0.1.0                      # 供更新比较（点分数字）
summary: "一句话说明"
author: You
license: MIT

# kind: declarative —— 指向包内的声明式文件（相对包根，禁止绝对路径/..）
agents:
  - agents/something.yaml

# kind: native 才有：
capabilities: [agents]              # agents | detect | hooks | ui 的非空子集
entry:                              # <GOOS>_<GOARCH> -> 相对 bin/ 的可执行文件
  darwin_arm64: bin/darwin_arm64/agent
  linux_amd64: bin/linux_amd64/agent
  windows_amd64: bin/windows_amd64/agent.exe
```

`integrity`（sha512）**不写**在 `plugin.yaml` 里 —— 它由 market 的 `registry.json` 固定，
安装时校验（见 §6）。

### 硬性格式规则（加载时强制）

- 恰好一个 `plugin.yaml`；`apiVersion` 必须是 `sensesearch-plugin/v1`。
- `id` 匹配 `[a-z0-9][a-z0-9-]*` 且**等于包目录名**。
- `manifest` 里每个路径都必须**留在包内**：绝对路径或 `..` 逃逸 → 拒绝。
- 包内**任何** symlink/hardlink/非普通文件 → 拒绝（遍历用 `Lstat`）。
- `agents/*.yaml` 全部经**同一套**校验器（`sensesearch/v1`），与 `agents.d` 完全一致。

---

## 3. 声明式参考（`sensesearch/v1`）

声明式文件与 `agents.d`（见 [docs/PLUGINS.md](docs/PLUGINS.md) P0）**逐字段相同**。最小示例
（取自 [plugins/demo-agent/agents/demoagent.yaml](plugins/demo-agent/agents/demoagent.yaml)）：

```yaml
apiVersion: sensesearch/v1
kind: Agent          # 或 AgentList（用 items: 定义多个）
metadata:
  id: demoagent      # [a-z0-9][a-z0-9_-]*
  name: Demo Agent
  color: "#8b5cf6"
  home: "~/.demoagent"   # 必须以 ~ 或 %ENV% 开头；禁止绝对路径
  bin: demoagent         # 可选
  desktopApp:            # 可选，按 OS
    darwin: ["/Applications/DemoAgent.app"]
    windows: ["%LOCALAPPDATA%\\...\\DemoAgent.exe"]
spec:
  components:
    - id: cache
      label: 运行缓存
      kind: other        # cache|logs|temp|session|model|index|other
      targets:
        - id: cache
          relPath: "Cache"          # 相对 home；禁止绝对路径与 ..
          kind: other
          risk: safe                # 五级风险，见下
          description: "删除后自动重建"
          cleanup: contents         # contents|directory|file|glob|stale_versions
  protected:                        # 永不清理的文件名/模式（只增不减）
    - "settings.json"
```

**风险分级**（`risk`，决定 UI 是否预选/锁定）：

| 值 | 含义 | 可被用户勾选 |
| --- | --- | --- |
| `protected` | 配置/凭据/密钥/正在使用的版本 | 永不 |
| `sensitive` | 会话历史/本地模型 | 可，永不预选，近 24h 守卫 |
| `regret` | 廉价可再生（提示历史、快照） | 可 |
| `confirm` | 日志/旧版本/临时 | 可 |
| `safe` | 自动重建的纯缓存 | 可，预选 |

### 收紧-only 叠加（重要）

多个插件可定义**同一个 agent id**。按加载顺序（内置 → `agents.d` → 已安装插件）叠加时：

| 叠加操作 | 允许？ |
| --- | --- |
| 新增一个 component / target / agent | ✅ |
| 把 target 风险**调高**（safe → confirm → … → protected） | ✅ |
| 把 target 风险**调低** | ❌ 拒绝 |
| 移除一条 `protected` 条目 | ❌ 拒绝 |

所以你**可以**细化内置 agent，但**不能**削弱它。

---

## 4. 原生插件协议

`kind: native` 插件的 `bin/<GOOS_GOARCH>/agent` 是一个**普通程序**：`main()` 调用
[`pluginsdk.Serve(handler)`](pluginsdk/sdk.go)，宿主把它作为隔离子进程运行，通过
stdin/stdout 的**换行分隔 JSON-RPC** 通信（每行一个 JSON 对象，无分帧）：

```
宿主 -> {"id":1,"method":"initialize","params":{"protocol":1,"pluginId":"…","dir":"…","goos":"…","goarch":"…"}}
插件 <- {"id":1,"result":{"ok":true,"protocol":1}}
宿主 -> {"id":2,"method":"agents"}
插件 <- {"id":2,"result":{"files":[{"name":"x.yaml","yaml":"<sensesearch/v1 字节>"}]}}
任一 <- {"id":3,"error":"人类可读原因"}
```

严格一问一答（lock-step），宿主无并发。用 `encoding/json` + `bufio`，零反射 —— 刻意**不用**
`net/rpc`（其反射式方法表在 `os/exec` 管道上很别扭，还迫使 SDK 暴露导出服务对象）。

### 最小 Go 插件

```go
package main

import "github.com/HanoCode/agent-cache-clean/pluginsdk"

type myPlugin struct{}

func (myPlugin) Init(p pluginsdk.InitParams) error { return nil }

func (myPlugin) Agents() ([]pluginsdk.AgentFile, error) {
	return []pluginsdk.AgentFile{
		{Name: "x.yaml", YAML: "<sensesearch/v1 文档>"},
	}, nil
}

func main() { pluginsdk.Serve(myPlugin{}) }
```

交叉编译进各平台 `bin/`（参考 `make plugins-demo-native`）：

```
GOOS=linux GOARCH=amd64 go build -o plugins/my-plugin/bin/linux_amd64/agent .
```

宿主对子进程的安全措施：

- **最小环境变量 allow-list**（`PATH`、`HOME`/`USERPROFILE`、`SENSESSEARCH_PLUGIN_ID`、`FAKE_ROOT`）——
  绝不继承完整 env，避免把 token/secret 泄漏给第三方二进制。
- **每次启动前重验 entry 的 sha512**，且 entry 必须是普通文件（非 symlink）；被篡改/换掉 → 拒绝启动。
- 子进程 stderr 进环形缓冲供 `Status.Why`，绝不占 stdout（stdout 是协议通道）。
- `Close()` kill + Wait 收割 —— 子进程绝不比宿主活得久。

---

## 5. 安全模型（写给插件作者）

SenseScrub 会删文件，所以它的插件系统把"信任"降到最低：

1. **收紧-only**。你的插件贡献的 agent 定义走与手写 `agents.d` **字面上同一套**校验代码。
   一个原生插件返回的字节想降级受保护路径，会被同一个校验器拒绝，插件标 `failed` 并**不贡献
   任何 agent**（fail-closed）。声明式与原生没有第二套标准。
2. **无删除权**。协议里没有 delete/remove/clean 方法，`pluginsdk` 也无对应调用 —— 没有任何东西
   供恶意插件调用。`hooks` 能力只**接收**只读的 plan 数据副本，返回的只能是标注/警告，输出只能
   **收紧**。每一次删除仍然只走宿主的 `policy → clean`。
3. **无任意文件访问**。包内路径全部锁在包目录内；tar 解包拒绝绝对路径/`..`/symlink/hardlink/device；
   native entry 每次启动重验 sha512 且必须是普通文件。
4. **无遥测、无主动联网**。宿主只在用户显式 `install`/`update`/`market` 时联网；`scan`/`plan`/`agents`/
   `schema`/`plugins list` 与原生宿主**从不**联网。一条 import 守卫测试强制"除 `internal/netfetch`
   外无人 import `net/http`"。仓库抓取是 GET-only、无 body/凭据/cookie，**绝不**发送任何被扫描的
   路径或内容。
5. **诚实声明**：`kind: native` 意味着**你在用户机器上运行一个二进制**。安装时会明确提示，且该
   二进制以**用户自身权限**运行。请在插件 README 里说清它做什么、需要什么权限。

---

## 6. 仓库（marketplace）与发布

market 是一份 `registry.json`，列出可安装的插件及**固定的 sha512**。为离线可用，一份副本内嵌进
二进制（`internal/plugin/market.json`，`//go:embed`）。

```json
{
  "plugins": [{
    "id": "demo-agent",
    "name": "Demo Agent",
    "version": "0.1.0",
    "kind": "declarative",
    "summary": {"en": "…", "zh": "…"},
    "download": {
      "universal": {"url": "https://…/demo-agent-0.1.0.tar.gz",
                    "sha512": "<hex，安装时校验>"}
    }
  }]
}
```

- `SENSESSEARCH_MARKET_URL` 可覆盖 registry 地址；设为 `off`/`builtin` 则只用内嵌副本、不联网。
- 成功抓取会缓存到 `Cache()/sensesearch/market/registry.json`，作为二次离线兜底。
- **没有固定 sha512 的 artifact 永不安装**。`installDist` 式校验：流式算 sha512、常量时间比对，
  不符 → 拒绝并删临时目录。
- 安装来源：`local:<path>`（无网络，驱动 FAKE_ROOT e2e）、`http(s)://…tar.gz`（需 `--sha512`）、
  `market:<id>`（解析到带 sha512 的 download）。**git 来源暂未启用**（避免第二处 `os/exec`）。

### 发布流程

1. 把包目录放进 market 仓库。
2. 用 `make plugins-pack` 打包并计算每个包的 sha512。
3. 提 PR，由 market 仓库据此重建 `registry.json`（带上固定 sha512）。

**信任模型（诚实说明）**：固定的 hash 来自**同一个来源**，所以它只防**传输损坏/镜像污染**，
不防发布者作恶 —— 这与 magpie 的经验一致。真正的信任锚是 market 仓库的 **review**。`kind: native`
尤其要审：它在用户机器上跑代码。

---

## 7. 安装位置与 CLI

安装的插件放在（经 `paths.Env`，故 FAKE_ROOT 测试会整体重定向）：

- macOS: `~/Library/Application Support/sensesearch/plugins/`
- Linux: `$XDG_CONFIG_HOME|~/.config /sensesearch/plugins/`
- Windows: `%APPDATA%\sensesearch\plugins\`

安装记录：`<pluginsDir>/installed.json`（原子写，temp+rename）。

```
sensesearch plugins list [--json]           # 已加载插件及状态（ok/failed）
sensesearch plugins validate <file|dir>     # 校验声明式文件或插件包
sensesearch plugins dir                     # 打印插件目录与记录路径
sensesearch plugins install <spec> [--sha512 H]   # 联网（market/https）或本地
sensesearch plugins uninstall <id>          # 只删插件自身目录，绝不碰用户数据
sensesearch plugins update [id] [--check]   # 更新（--check 只列不装）
sensesearch plugins market [list|refresh|show <id>]   # refresh 联网
sensesearch plugins enable|disable <id>     # 仅改 store，不删文件
```

只有 `install`/`update`/`market refresh` 联网，且都需用户显式输入；无后台、无自动。

---

## 8. 内置 demo

| 包 | 形态 | 说明 |
| --- | --- | --- |
| [`plugins/demo-agent`](plugins/demo-agent) | declarative | 最小可用插件：一个 `plugin.yaml` + 一个 `agents/*.yaml`。 |
| [`plugins/demo-native`](plugins/demo-native) | native | 通过协议贡献一个虚构 agent；`make plugins-demo-native` 构建分平台二进制。 |
| [`plugins/demo-native-src`](plugins/demo-native-src) | — | demo-native 二进制的源码（用 `pluginsdk`）。 |

试一下（本地、无网络）：

```
sensesearch plugins install local:./plugins/demo-agent
sensesearch plugins list
sensesearch agents --all          # demoagent 出现
sensesearch plugins uninstall demo-agent
```

两个 demo 都指向**虚构**的 agent（`~/.demoagent`、`~/.demonative`，真实机器上不存在），
安装与扫描不会碰任何真实数据。
