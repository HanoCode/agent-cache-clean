package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plugin"
)

func cmdPlugins(args []string) int {
	if len(args) == 0 {
		return cmdPluginsList(nil)
	}
	switch args[0] {
	case "list", "ls":
		return cmdPluginsList(args[1:])
	case "validate":
		return cmdPluginsValidate(args[1:])
	case "dir":
		return cmdPluginsDir(args[1:])
	case "help", "-h", "--help":
		fmt.Fprintln(os.Stderr, "usage: sensesearch plugins [list|validate <file>|dir]")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "sensesearch plugins: unknown subcommand %q\n", args[0])
		return 3
	}
}

func cmdPluginsList(args []string) int {
	fs := flag.NewFlagSet("plugins list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	env := paths.OS()
	r := plugin.LoadFromEnv(env)
	_ = r.Build(env) // ensure statuses populated
	statuses := r.Statuses()

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(statuses); err != nil {
			fmt.Fprintf(os.Stderr, "sensesearch: encode failed: %v\n", err)
			return 4
		}
		return 0
	}
	if len(statuses) == 0 {
		fmt.Println("No plugins loaded.")
		return 0
	}
	for _, st := range statuses {
		mark := "✓"
		if st.State != "ok" {
			mark = "✗"
		}
		fmt.Printf("%s %-24s %-10s %s\n", mark, st.Manifest.ID, st.State, st.Manifest.Source)
		if st.Why != "" {
			fmt.Printf("    why: %s\n", st.Why)
		}
		if len(st.Agents) > 0 {
			fmt.Printf("    agents: %v\n", st.Agents)
		}
		if st.Manifest.Path != "" {
			fmt.Printf("    path: %s\n", st.Manifest.Path)
		}
	}
	return 0
}

func cmdPluginsValidate(args []string) int {
	fs := flag.NewFlagSet("plugins validate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: sensesearch plugins validate <file>")
		return 2
	}
	st, err := plugin.ValidateFile(fs.Arg(0))
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(st)
	if err != nil {
		return 1
	}
	return 0
}

func cmdPluginsDir(args []string) int {
	env := paths.OS()
	dir := filepath.Join(env.Config(), "sensesearch", "agents.d")
	fmt.Println(dir)
	return 0
}
