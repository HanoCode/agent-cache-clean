package plugin

// The native plugin protocol: newline-delimited JSON-RPC over the plugin
// subprocess's stdin/stdout.
//
// Transport shape (one JSON object per line, no framing):
//
//	host  -> {"id":1,"method":"initialize","params":{...}}
//	plug  <- {"id":1,"result":{...}}
//	host  -> {"id":2,"method":"agents"}
//	plug  <- {"id":2,"result":{"files":[{"name":"x.yaml","yaml":"..."}]}}
//	either<- {"id":3,"error":"human-readable reason"}
//
// The lock-step, one-request-at-a-time discipline keeps the host concurrency-free
// and the protocol trivially inspectable and fuzzable. It deliberately does NOT
// use net/rpc: its reflection-based method table is awkward over an os/exec pipe
// pair and forces an exported service object into the SDK.
//
// THE HARD BOUNDARY: there is no delete, remove, clean or write method. A native
// plugin cannot delete or modify a file. Deletion remains exclusively
// policy->clean. A "hooks" capability only ever RECEIVES read-only plan data and
// may return annotations; its output can only tighten. The SDK exposes no method
// a plugin could use to mutate disk, so there is nothing for a hostile plugin to
// call.

import "encoding/json"

// ProtocolVersion is the native protocol version the host speaks. The host sends
// it in initialize and a plugin may refuse an incompatible version.
const ProtocolVersion = 1

// request is a host->plugin call.
type request struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// response is a plugin->host reply.
type response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// InitParams is the initialize payload. FAKE_ROOT is forwarded so a plugin under
// test stays inside the fixture too.
type InitParams struct {
	Protocol int    `json:"protocol"`
	PluginID string `json:"pluginId"`
	Dir      string `json:"dir"` // absolute install path
	GOOS     string `json:"goos"`
	GOARCH   string `json:"goarch"`
	FakeRoot string `json:"fakeRoot,omitempty"`
}

// InitResult is the plugin's initialize reply.
type InitResult struct {
	OK       bool     `json:"ok"`
	Protocol int      `json:"protocol"`
	Caps     []string `json:"capabilities,omitempty"`
}

// agentFile is one declarative-file byte payload a native plugin returns from
// the "agents" method. The host compiles each through the SHARED validator
// (CompileDeclarativeBytes) exactly as if a human had written the file.
type agentFile struct {
	Name string `json:"name"` // used only for error text; e.g. "builtin.yaml"
	YAML string `json:"yaml"` // sensesearch/v1 declarative file bytes (YAML or JSON)
}

type agentsResult struct {
	Files []agentFile `json:"files"`
}
