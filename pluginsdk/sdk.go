// Package pluginsdk 是原生 SenseScrub 插件导入的 Go 库，用于遵循插件协议。
//
// 它刻意只依赖标准库，不导入任何 internal/* 包，因此外部插件作者无需
// SenseScrub 模块即可基于它构建。原生插件是一个普通程序，其 main() 会以一个
// Handler 调用 Serve；SDK 从 stdin 读取请求并向 stdout 写出回复（每行一个
// JSON 对象），直到 stdin 关闭。
//
// 这里再次向插件作者重申那条硬边界：SDK 不暴露任何删除、写入或修改文件的
// 方法，宿主也不会接受这类请求。插件只贡献数据（agent 定义、检测信号、只读
// 注解），仅此而已。删除始终是宿主的 policy->clean 路径独占的职责。参见
// plugins.md（"Safety model"）。
package pluginsdk

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
)

// Protocol 是本 SDK 所遵循的原生协议版本。宿主会在 initialize 中发送其版本；
// 无法支持该版本的插件应从 Init 返回错误。
const Protocol = 1

// InitParams 对应宿主 initialize 载荷的结构。
type InitParams struct {
	Protocol int    `json:"protocol"`
	PluginID string `json:"pluginId"`
	Dir      string `json:"dir"`
	GOOS     string `json:"goos"`
	GOARCH   string `json:"goarch"`
	FakeRoot string `json:"fakeRoot,omitempty"`
}

// AgentFile 是插件从 Agents 返回的一份数据文件载荷。宿主会用与手写 agents.d
// 文件完全相同的校验器来编译它，因此它必须是一份 sensesearch/v1 的 Agent 或
// AgentList 文档（YAML 或 JSON）。
type AgentFile struct {
	// Name 仅用于错误文本（例如 "builtin.yaml"）。
	Name string `json:"name"`
	// YAML 是 sensesearch/v1 文档的字节内容。
	YAML string `json:"yaml"`
}

// Handler 是插件对外表现的行为。每个方法都是可选的：未实现的方法返回
// ErrUnsupported，宿主会将该能力视为缺失。
type Handler interface {
	// Init 报告插件是否支持宿主的协议版本。
	Init(InitParams) error
	// Agents 返回本插件贡献的数据文件。仅当插件声明了 "agents" 能力时才会被调用。
	Agents() ([]AgentFile, error)
}

// ErrUnsupported 表示插件未实现某个方法。宿主会将其映射为该能力对应的协议
// 错误，而非致命失败。
var ErrUnsupported = errUnsupported{}

type errUnsupported struct{}

func (errUnsupported) Error() string { return "method not supported by this plugin" }

// request/response 对应线上传输格式。
type request struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Serve 运行插件：从 in 读取请求并向 out 写出回复，每行一个 JSON 对象，直到
// in 到达 EOF。除非在测试中，否则应传入 os.Stdin/os.Stdout（Serve(h) 的默认
// 行为）。它会阻塞直到 stdin 关闭。
//
// 请求严格按一次一个（lock step）的方式处理，以符合宿主的预期，并让插件保持
// 无并发。
func Serve(h Handler) error { return serve(h, os.Stdin, os.Stdout) }

func serve(h Handler, in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(bufio.NewReader(in))
	enc := json.NewEncoder(out)
	for {
		var req request
		if err := dec.Decode(&req); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		result, callErr := dispatch(h, req.Method, req.Params)
		resp := response{ID: req.ID}
		if callErr != nil {
			resp.Error = callErr.Error()
		} else if result != nil {
			b, err := json.Marshal(result)
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.Result = b
			}
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
}

func dispatch(h Handler, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var p InitParams
		if len(params) > 0 {
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
		}
		if err := h.Init(p); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "protocol": Protocol}, nil
	case "agents":
		files, err := h.Agents()
		if err != nil {
			return nil, err
		}
		if files == nil {
			files = []AgentFile{}
		}
		return map[string]any{"files": files}, nil
	default:
		return nil, errUnsupported{}
	}
}
