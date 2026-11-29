package plugin

// 原生插件协议：插件子进程 stdin/stdout 之上的按行分隔 JSON-RPC。
//
// 传输形状（每行一个 JSON 对象，无分帧）：
//
//	host  -> {"id":1,"method":"initialize","params":{...}}
//	plug  <- {"id":1,"result":{...}}
//	host  -> {"id":2,"method":"agents"}
//	plug  <- {"id":2,"result":{"files":[{"name":"x.yaml","yaml":"..."}]}}
//	either<- {"id":3,"error":"给人看的原因"}
//
// 逐步、一次一个请求的纪律使宿主免于并发，协议平凡可检查、可 fuzz。
// 它刻意不使用 net/rpc：其反射式方法表在 os/exec 管道对上很别扭，
// 并会迫使一个导出的 service 对象进入 SDK。
//
// 硬边界：没有 delete、remove、clean 或 write 方法。原生插件不能删除或修改文件。
// 删除仍然只属于 policy->clean。一个 "hooks" capability 只会接收只读 plan 数据并
// 可以返回注解；它的输出只能 tighten。SDK 不暴露任何插件可用于变更磁盘的方法，
// 因此对敌意插件来说没有东西可调用。

import "encoding/json"

// ProtocolVersion 是宿主使用的原生协议版本。宿主在 initialize 时发送它，
// 插件可以拒绝不兼容的版本。
const ProtocolVersion = 1

// request 是宿主->插件调用。
type request struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// response 是插件->宿主回复。
type response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// InitParams 是 initialize 载荷。FAKE_ROOT 被转发，使受测试的插件也留在 fixture 内。
type InitParams struct {
	Protocol int    `json:"protocol"`
	PluginID string `json:"pluginId"`
	Dir      string `json:"dir"` // 绝对安装路径
	GOOS     string `json:"goos"`
	GOARCH   string `json:"goarch"`
	FakeRoot string `json:"fakeRoot,omitempty"`
}

// InitResult 是插件的 initialize 回复。
type InitResult struct {
	OK       bool     `json:"ok"`
	Protocol int      `json:"protocol"`
	Caps     []string `json:"capabilities,omitempty"`
}

// agentFile 是原生插件通过 "agents" 方法返回的一个声明式文件 byte 载荷。
// 宿主通过共享验证器 (CompileDeclarativeBytes) 逐个编译它们，
// 完全如同人手写了该文件。
type agentFile struct {
	Name string `json:"name"` // 只用于错误文本；例如 "builtin.yaml"
	YAML string `json:"yaml"` // sensesearch/v1 声明式文件字节 (YAML 或 JSON)
}

type agentsResult struct {
	Files []agentFile `json:"files"`
}
