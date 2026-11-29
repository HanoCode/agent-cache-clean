// Package pluginsdk is the Go library a native SenseScrub plugin imports to
// speak the plugin protocol.
//
// It is deliberately stdlib-only and imports NO internal/* package, so an
// external plugin author can build against it without the SenseScrub module.
// A native plugin is an ordinary program whose main() calls Serve with a
// Handler; the SDK reads requests from stdin and writes replies to stdout
// (one JSON object per line) until stdin closes.
//
// THE HARD BOUNDARY, restated for plugin authors: the SDK exposes no method —
// and the host accepts no request — that deletes, writes, or modifies a file.
// A plugin contributes DATA (agent definitions, detection signals, read-only
// annotations) and nothing more. Deletion remains exclusively the host's
// policy->clean path. See plugins.md ("Safety model").
package pluginsdk

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
)

// Protocol is the native protocol version this SDK speaks. The host sends its
// version in initialize; a plugin that can't serve it returns an error from
// Init.
const Protocol = 1

// InitParams mirrors the host's initialize payload.
type InitParams struct {
	Protocol int    `json:"protocol"`
	PluginID string `json:"pluginId"`
	Dir      string `json:"dir"`
	GOOS     string `json:"goos"`
	GOARCH   string `json:"goarch"`
	FakeRoot string `json:"fakeRoot,omitempty"`
}

// AgentFile is one declarative-file payload the plugin returns from Agents. The
// host compiles it through the SAME validator as a hand-written agents.d file,
// so it must be a sensesearch/v1 Agent or AgentList document (YAML or JSON).
type AgentFile struct {
	// Name is used only in error text (e.g. "builtin.yaml").
	Name string `json:"name"`
	// YAML is the sensesearch/v1 document bytes.
	YAML string `json:"yaml"`
}

// Handler is the plugin's behavior. Every method is optional: an unimplemented
// one returns ErrUnsupported and the host treats that capability as absent.
type Handler interface {
	// Init reports whether the plugin supports the host's protocol version.
	Init(InitParams) error
	// Agents returns the declarative files this plugin contributes. Only called
	// when the plugin declares the "agents" capability.
	Agents() ([]AgentFile, error)
}

// ErrUnsupported marks a method the plugin does not implement. The host maps it
// to a protocol error for that capability, not a fatal failure.
var ErrUnsupported = errUnsupported{}

type errUnsupported struct{}

func (errUnsupported) Error() string { return "method not supported by this plugin" }

// request/response mirror the wire format.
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

// Serve runs the plugin: it reads requests from in and writes replies to out,
// one JSON object per line, until in reaches EOF. Pass os.Stdin/os.Stdout (the
// default via Serve(h)) unless testing. It blocks until stdin closes.
//
// Requests are handled strictly one at a time (lock step), matching the host's
// expectations and keeping the plugin concurrency-free.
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
