// demo-native is the source for the demo-native plugin package's executable.
// It is an ordinary Go program whose main() calls pluginsdk.Serve with a
// Handler; the host runs the compiled binary as an isolated subprocess and
// speaks the stdio JSON-RPC protocol with it (see plugins.md).
//
// This demo contributes ONE fictional agent ("demonative", ~/.demonative)
// through the protocol, returning it as sensesearch/v1 declarative-file bytes.
// Because the host compiles those bytes through the SAME validator as a
// hand-written agents.d file, this plugin can only add/tighten — it has no way
// to downgrade a protected path, and no ability to delete anything.
//
// Build into each platform's bin/ dir:
//
//	make plugins-demo-native
package main

import (
	"github.com/HanoCode/agent-cache-clean/pluginsdk"
)

// demonative is a sensesearch/v1 Agent document returned over the protocol. It
// is fictional (home ~/.demonative exists on no real machine) and benign: one
// safe cache component, one sensitive sessions component, protected config.
const demonative = `apiVersion: sensesearch/v1
kind: Agent
metadata:
  id: demonative
  name: Demo Native Agent
  color: "#22c55e"
  home: "~/.demonative"
  bin: demonative
spec:
  components:
    - id: cache
      label: "运行缓存"
      kind: other
      targets:
        - id: cache
          relPath: "Cache"
          kind: other
          risk: safe
          description: "运行缓存，删除后自动重建"
          cleanup: contents
    - id: sessions
      label: "会话记录"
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
`

// demoPlugin implements pluginsdk.Handler.
type demoPlugin struct{}

func (demoPlugin) Init(p pluginsdk.InitParams) error {
	// A real plugin would check p.Protocol and refuse an incompatible host.
	return nil
}

func (demoPlugin) Agents() ([]pluginsdk.AgentFile, error) {
	return []pluginsdk.AgentFile{
		{Name: "demonative.yaml", YAML: demonative},
	}, nil
}

func main() {
	if err := pluginsdk.Serve(demoPlugin{}); err != nil {
		// The host captures stderr for Status.Why; never write to stdout
		// (stdout is the protocol channel).
		println("demo-native:", err.Error())
	}
}
