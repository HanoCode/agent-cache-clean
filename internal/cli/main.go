// Package cli is the headless entrypoint. The same engine backs the GUI and
// the CLI, but the CLI is AI-first (the cx-clear pattern):
//
//   - stdout carries exactly one machine-readable JSON document
//   - human-readable diagnostics go to stderr
//   - the default is read-only; deletion requires an explicit --yes
//   - every invocation is independent (no reliance on prior scan state)
//   - `schema` emits the full machine-consumable command surface
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/engine"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plugin"
	"github.com/HanoCode/agent-cache-clean/internal/registry"
	"github.com/HanoCode/agent-cache-clean/internal/scan"
)

// Version is set by the build.
var Version = "dev"

// Main dispatches a CLI invocation. It is separated from main() so it can be
// driven from tests.
func Main(args []string) int {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "agents":
		return cmdAgents(args[1:])
	case "scan":
		return cmdScan(args[1:])
	case "plan":
		return cmdPlan(args[1:])
	case "clean":
		return cmdClean(args[1:])
	case "history":
		return cmdHistory(args[1:])
	case "undo":
		return cmdUndo(args[1:])
	case "plugins":
		return cmdPlugins(args[1:])
	case "schema":
		return cmdSchema()
	case "version":
		fmt.Println("SenseScrub " + Version)
		return 0
	case "help", "-h", "--help":
		return usage()
	default:
		fmt.Fprintf(os.Stderr, "sensesearch: unknown command %q\n", args[0])
		return 3
	}
}

func usage() int {
	fmt.Fprint(os.Stderr, `SenseScrub — AI agent cache cleaner

Usage:
  sensesearch <command> [options]

Commands:
  agents            list installed agents
  scan [--agent id] scan (read-only) and print tagged candidates as JSON
  plan  [--agent id] freeze what would be deleted (read-only preview)
  clean [--agent id] [--yes] [--allow-sensitive]
                    move verified candidates to the trash.
                    WITHOUT --yes this is a dry preview (nothing is deleted).
                    --hard permanently deletes instead (DANGEROUS, opt-in).
  history           list past cleanups and whether each is still reversible
  undo              restore a cleanup from the trash
  plugins <cmd>     manage plugin packages (see 'plugins help')
                    list | validate | dir | install | uninstall | update | market | enable | disable
  schema            print the machine-readable command surface
  version           print the version

Safety:
  scan, agents, plan are strictly read-only — they never modify the disk.
  clean requires an explicit --yes and moves to the trash by default
  (never hard-deletes unless --hard is also passed). Every clean is recorded
  for undo. If the trash backend is unavailable, clean refuses rather than
  falling back to a hard delete.

  Plugins can only ADD or TIGHTEN agent rules — never weaken them. A native
  plugin runs in an isolated subprocess and has NO deletion authority; every
  deletion still goes through clean. Only 'plugins install' (market/https),
  'plugins update' and 'plugins market refresh' touch the network — and only
  when you type them. Nothing is ever sent in the background, and no scanned
  path or file content is ever uploaded. See plugins.md.

Exit codes:
  0 success   2 bad flag   3 unknown command   4 operation error   5 clean refused
`)
	return 0
}

// ---- agents ---------------------------------------------------------------

type agentJSON struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Home     string `json:"home"`
	Bin      string `json:"bin,omitempty"`
	Detected bool   `json:"detected"`
}

func cmdAgents(args []string) int {
	fs := flag.NewFlagSet("agents", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	all := fs.Bool("all", false, "include agents that are not detected")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	env := paths.OS()
	reg := plugin.LoadFromEnv(env).Build(env)

	var list []*registry.Agent
	if *all {
		list = reg.All()
	} else {
		list = reg.Detected(env)
	}

	out := make([]agentJSON, 0, len(list))
	for _, a := range list {
		out = append(out, agentJSON{
			ID: a.ID, Name: a.Name, Color: a.Color,
			Home: a.Home, Bin: a.Bin,
			Detected: a.Detected(env),
		})
	}
	return emit(map[string]any{"agents": out})
}

// ---- scan -----------------------------------------------------------------

type scanOptions struct {
	agents     []string
	pretty     bool
	inventory  string
	workers    int
	extraProts []string
}

func cmdScan(args []string) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agentList := fs.String("agent", "", "comma-separated agent ids to scan (default: all detected)")
	pretty := fs.Bool("pretty", false, "indent the JSON output")
	workers := fs.Int("workers", 8, "parallel directory-sizing workers")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	opts := scanOptions{pretty: *pretty, workers: *workers}
	if *agentList != "" {
		opts.agents = append(opts.agents, engine.SplitCSV(*agentList)...)
	}

	env := paths.OS()
	reg := plugin.LoadFromEnv(env).Build(env)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	sc := scan.New(scan.Options{Env: env, Workers: opts.workers})
	res, err := sc.Run(ctx, reg, opts.agents)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: scan failed: %v\n", err)
		return 4
	}

	// Serialize through the shared engine mapper so the CLI JSON and the GUI's
	// App.Scan binding are the same contract (web/src/types.ts).
	doc := engine.ToScanJSON(res, time.Now())
	return emit(doc)
}

// emit writes exactly one JSON document to stdout.
func emit(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: encode failed: %v\n", err)
		return 4
	}
	return 0
}
