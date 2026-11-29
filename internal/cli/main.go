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

	"github.com/HanoCode/agent-cache-clean/internal/domain"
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
  schema            print the machine-readable command surface
  version           print the version

Safety:
  scan, agents, plan are strictly read-only — they never modify the disk.
  clean requires an explicit --yes and moves to the trash by default
  (never hard-deletes unless --hard is also passed). Every clean is recorded
  for undo. If the trash backend is unavailable, clean refuses rather than
  falling back to a hard delete.

Exit codes:
  0 success   2 bad flag   3 unknown command   4 scan/plan error   5 clean refused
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
		for _, id := range splitCSV(*agentList) {
			opts.agents = append(opts.agents, id)
		}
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

	cands := make([]candidateJSON, 0, len(res.Candidates))
	var totalSize int64
	var safeSize, guardedSize int64
	var locked int
	for _, c := range res.Candidates {
		cands = append(cands, toCandidateJSON(c))
		totalSize += c.Size
		if c.Locked {
			locked++
			guardedSize += c.Size
		} else if c.Selected {
			safeSize += c.Size
		}
	}

	errList := make([]string, 0, len(res.Errors))
	for _, e := range res.Errors {
		errList = append(errList, e.Path+": "+e.Err.Error())
	}

	doc := map[string]any{
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"note":        "read-only scan; nothing was modified or deleted",
		"totals": map[string]any{
			"candidates":   len(cands),
			"totalSize":    totalSize,
			"selectedSize": safeSize,
			"guardedSize":  guardedSize,
			"locked":       locked,
			"readErrors":   len(res.Errors),
		},
		"candidates": cands,
		"errors":     errList,
	}
	return emit(doc)
}

// candidateJSON mirrors web/src/types.ts Candidate — the single contract
// between the Go engine and the React frontend. Keep in sync.
type targetKeyJSON struct {
	AgentID     string `json:"agentId"`
	ComponentID string `json:"componentId"`
	TargetID    string `json:"targetId"`
}

type candidateJSON struct {
	Key          targetKeyJSON `json:"key"`
	AgentName    string        `json:"agentName"`
	AgentColor   string        `json:"agentColor"`
	Kind         string        `json:"kind"`
	ComponentID  string        `json:"componentId"`
	TargetID     string        `json:"targetId"`
	ResolvedPath string        `json:"resolvedPath"`
	DisplayPath  string        `json:"displayPath"`
	Risk         string        `json:"risk"`
	Size         int64         `json:"size"`
	Files        int           `json:"files"`
	ModTime      string        `json:"modTime"`
	AgeBucket    string        `json:"ageBucket"`
	Selected     bool          `json:"selected"`
	Locked       bool          `json:"locked"`
	LockReason   string        `json:"lockReason"`
	Description  string        `json:"description"`
	RunSafe      bool          `json:"runSafe"`
}

func toCandidateJSON(c domain.Candidate) candidateJSON {
	mt := ""
	if !c.ModTime.IsZero() {
		mt = c.ModTime.UTC().Format(time.RFC3339)
	}
	return candidateJSON{
		Key: targetKeyJSON{
			AgentID:     c.Key.AgentID,
			ComponentID: c.Key.ComponentID,
			TargetID:    c.Key.TargetID,
		},
		AgentName:    c.AgentName,
		AgentColor:   c.AgentColor,
		Kind:         string(c.Kind),
		ComponentID:  c.ComponentID,
		TargetID:     c.TargetID,
		ResolvedPath: c.ResolvedPath,
		DisplayPath:  c.DisplayPath,
		Risk:         string(c.Risk),
		Size:         c.Size,
		Files:        c.Files,
		ModTime:      mt,
		AgeBucket:    ageBucketName(c.AgeBucket),
		Selected:     c.Selected,
		Locked:       c.Locked,
		LockReason:   c.LockReason,
		Description:  c.Description,
		RunSafe:      c.RunSafe,
	}
}

func ageBucketName(b domain.AgeBucket) string {
	switch b {
	case domain.AgeToday:
		return "today"
	case domain.AgeWeek:
		return "week"
	case domain.AgeMonth:
		return "month"
	case domain.AgeQuarter:
		return "quarter"
	default:
		return "older"
	}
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

func splitCSV(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' || r == ' ' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
