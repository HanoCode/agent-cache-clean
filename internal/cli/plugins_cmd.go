package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/HanoCode/agent-cache-clean/internal/netfetch"
	"github.com/HanoCode/agent-cache-clean/internal/paths"
	"github.com/HanoCode/agent-cache-clean/internal/plugin"
)

// cmdPlugins 分发 `plugins` 命令组。
//
// 有副作用的子命令（install/uninstall/update/enable/disable 以及
// `market refresh`）是唯一涉及联网或写磁盘的插件操作，且每一个都需要显式
// 的参数。其余子命令都是只读的。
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
	case "install", "add":
		return cmdPluginsInstall(args[1:])
	case "uninstall", "remove":
		return cmdPluginsUninstall(args[1:])
	case "update":
		return cmdPluginsUpdate(args[1:])
	case "market":
		return cmdPluginsMarket(args[1:])
	case "enable":
		return cmdPluginsSetEnabled(args[1:], true)
	case "disable":
		return cmdPluginsSetEnabled(args[1:], false)
	case "help", "-h", "--help":
		fmt.Fprintln(os.Stderr, `usage: sensesearch plugins <command>

Read-only:
  list [--json]              list loaded plugins and their status
  validate <file|dir>        validate a declarative file or a plugin package
  dir                        print the installed-plugins directory
  market [list|show <id>]    browse the market (uses built-in/cached copy; no network)

Mutating (explicit; install/update/refresh are the only networked ones):
  install <spec> [--sha512 H]   spec: local:<path> | market:<id> | https://…tar.gz
  uninstall <id>                remove an installed plugin and its package dir
  update [id] [--check]         update one/all installed plugins (--check = list only)
  enable <id> | disable <id>    turn an installed plugin on/off (no file deletion)`)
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
	r, closePlugins := plugin.LoadedPlugins(env)
	defer closePlugins()
	_ = r.Build(env) // 确保状态已填充
	statuses := r.Statuses()

	if *asJSON {
		return emit(statuses)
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
		fmt.Fprintln(os.Stderr, "usage: sensesearch plugins validate <file|dir>")
		return 2
	}
	arg := fs.Arg(0)
	var st plugin.Status
	var err error
	// 接受单个声明式文件或一个插件包目录。
	if fi, serr := os.Stat(arg); serr == nil && fi.IsDir() {
		st, err = plugin.ValidatePackage(arg)
	} else {
		st, err = plugin.ValidateFile(arg)
	}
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
	return emit(map[string]string{
		"pluginsDir": plugin.PluginDir(env),
		"storePath":  plugin.StorePath(env),
		"agentsDir":  filepath.Join(env.Config(), "sensesearch", "agents.d"),
	})
}

// cmdPluginsInstall 从 spec 安装。仅当 spec 为 market:/https 时才联网。
func cmdPluginsInstall(args []string) int {
	fs := flag.NewFlagSet("plugins install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sha := fs.String("sha512", "", "pinned sha512 (required when installing an https:// tarball)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: sensesearch plugins install <spec> [--sha512 H]")
		return 2
	}
	env := paths.OS()
	store, err := plugin.LoadStore(env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: %v\n", err)
		return 4
	}
	in := &plugin.Installer{Env: env, Store: store, HTTP: netfetch.New()}
	e, err := in.Install(context.Background(), fs.Arg(0), *sha)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: install failed: %v\n", err)
		return 4
	}
	return emit(e)
}

// cmdPluginsUninstall 卸载一个已安装的插件。它只删除 PluginDir 下该插件
// 自己的包目录；绝不会触碰用户数据。
func cmdPluginsUninstall(args []string) int {
	fs := flag.NewFlagSet("plugins uninstall", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: sensesearch plugins uninstall <id>")
		return 2
	}
	env := paths.OS()
	store, err := plugin.LoadStore(env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: %v\n", err)
		return 4
	}
	in := &plugin.Installer{Env: env, Store: store}
	if err := in.Uninstall(fs.Arg(0)); err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: uninstall failed: %v\n", err)
		return 4
	}
	return emit(map[string]string{"uninstalled": fs.Arg(0)})
}

// cmdPluginsUpdate 根据插件的市场清单更新已安装的插件。
// --check 只列出可用更新而不应用（联网、只读）。
func cmdPluginsUpdate(args []string) int {
	fs := flag.NewFlagSet("plugins update", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	check := fs.Bool("check", false, "list available updates without applying")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	env := paths.OS()
	store, err := plugin.LoadStore(env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: %v\n", err)
		return 4
	}
	in := &plugin.Installer{Env: env, Store: store, HTTP: netfetch.New()}
	ctx := context.Background()

	// `--check` 是只读的"有哪些可用"清单；它仍会拉取市场数据（因为更新检查的
	// 含义就在于此），但不应用任何更改。
	if *check {
		pending, err := in.PendingUpdates(ctx, "")
		if err != nil {
			fmt.Fprintf(os.Stderr, "sensesearch: %v\n", err)
			return 4
		}
		return emit(pending)
	}

	id := ""
	if fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	updated, err := in.UpdateAll(ctx, id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: update failed: %v\n", err)
		return 4
	}
	return emit(map[string]any{"updated": updated})
}

// cmdPluginsMarket 浏览市场。`list`（默认）使用内置/缓存的副本，完全不联网；
// `refresh` 通过网络拉取 registry.json；
// `show <id>` 打印单条清单。
func cmdPluginsMarket(args []string) int {
	env := paths.OS()
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "list":
		idx := plugin.LoadBuiltinMarket()
		// 若存在之前 refresh 得到的缓存副本，优先使用它。
		if cached, ok := plugin.CachedMarket(env); ok {
			idx = cached
		}
		return cmdPluginsMarketList(args[1:], idx)
	case "refresh":
		in := netfetch.New()
		idx, ok := plugin.FetchMarket(context.Background(), env, in)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(idx)
		if !ok {
			fmt.Fprintln(os.Stderr, "sensesearch: market refresh fell back to the built-in copy")
			return 4
		}
		return 0
	case "show":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: sensesearch plugins market show <id>")
			return 2
		}
		idx := plugin.LoadBuiltinMarket()
		if l, ok := idx.Get(args[1]); ok {
			return emit(l)
		}
		fmt.Fprintf(os.Stderr, "sensesearch: no market plugin %q\n", args[1])
		return 4
	case "help", "-h", "--help":
		fmt.Fprintln(os.Stderr, "usage: sensesearch plugins market [list|refresh|show <id>]")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "sensesearch plugins market: unknown subcommand %q\n", sub)
		return 3
	}
}

func cmdPluginsMarketList(args []string, idx plugin.MarketIndex) int {
	fs := flag.NewFlagSet("plugins market list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *asJSON {
		return emit(idx.Plugins)
	}
	for _, l := range idx.Plugins {
		fmt.Printf("%-24s %-12s %s\n", l.ID, l.Version, l.Kind)
		if s := l.Summary["en"]; s != "" {
			fmt.Printf("    %s\n", s)
		}
	}
	return 0
}

// cmdPluginsSetEnabled 在 store 中翻转插件的 enabled 标志。它不写任何文件，
// 也不删除任何东西——被禁用的插件只是不再贡献 agent。
func cmdPluginsSetEnabled(args []string, on bool) int {
	verb := "enable"
	if !on {
		verb = "disable"
	}
	fs := flag.NewFlagSet("plugins "+verb, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintf(os.Stderr, "usage: sensesearch plugins %s <id>\n", verb)
		return 2
	}
	env := paths.OS()
	store, err := plugin.LoadStore(env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: %v\n", err)
		return 4
	}
	if err := store.SetEnabled(fs.Arg(0), on); err != nil {
		fmt.Fprintf(os.Stderr, "sensesearch: %v\n", err)
		return 4
	}
	return emit(map[string]any{"id": fs.Arg(0), "enabled": on})
}
