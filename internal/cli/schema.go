package cli

// cmdSchema emits the machine-readable command surface. An AI agent (or a
// human) can consume this single document to learn every command, its
// parameters, and the exit-code discipline — without reading source.
//
// This is the cx-clear `schema` pattern: make the CLI self-describing so it
// can be driven programmatically and safely.
func cmdSchema() int {
	return emit(schemaDoc())
}

func schemaDoc() map[string]any {
	return map[string]any{
		"name":    "sensesearch",
		"version": Version,
		"contract": map[string]any{
			"stdout":   "exactly one JSON document per invocation",
			"stderr":   "human-readable diagnostics only",
			"defaults": "read-only; no command in M0 modifies the disk",
			"state":    "every invocation is independent; no reliance on prior scan state",
		},
		"exitCodes": map[string]int{
			"0": 0, "success": 0,
			"badFlag":        2,
			"unknownCommand": 3,
			"operationError": 4,
		},
		"commands": []map[string]any{
			{
				"name":     "agents",
				"summary":  "list AI agents and whether each is installed on this machine",
				"readOnly": true,
				"flags": []map[string]any{
					{"name": "all", "type": "bool", "default": false,
						"description": "include agents that are not currently detected"},
				},
			},
			{
				"name":     "scan",
				"summary":  "read-only scan; print tagged, safety-classified candidates as JSON",
				"readOnly": true,
				"flags": []map[string]any{
					{"name": "agent", "type": "string", "default": "",
						"description": "comma-separated agent ids to scan; default scans all detected"},
					{"name": "pretty", "type": "bool", "default": false,
						"description": "indent the JSON output"},
					{"name": "workers", "type": "int", "default": 8,
						"description": "parallel directory-sizing workers"},
				},
				"notes": []string{
					"candidates carry a five-tier risk and a lock flag",
					"locked=true means the candidate is structurally non-selectable (protected/unknown)",
					"selected=false on recent items (last 24h) even when otherwise safe",
				},
			},
			{
				"name":     "schema",
				"summary":  "print this command surface",
				"readOnly": true,
			},
			{
				"name":     "version",
				"summary":  "print the version",
				"readOnly": true,
			},
			{
				"name":     "plugins",
				"summary":  "manage plugin packages: list, install, uninstall, update, marketplace",
				"readOnly": false,
				"flags": []map[string]any{
					{"name": "json", "type": "bool", "default": false, "command": "plugins list",
						"description": "emit plugin statuses as a JSON array"},
					{"name": "sha512", "type": "string", "default": "", "command": "plugins install",
						"description": "pinned sha512 (REQUIRED when installing an http(s):// tarball)"},
					{"name": "check", "type": "bool", "default": false, "command": "plugins update",
						"description": "list available updates without applying them"},
				},
				"subcommands": []map[string]any{
					{"name": "list", "summary": "list loaded plugins and their status", "readOnly": true},
					{"name": "validate", "summary": "validate a declarative file or a plugin package", "readOnly": true},
					{"name": "dir", "summary": "print the installed-plugins directory and store path", "readOnly": true},
					{"name": "install", "summary": "install a plugin from a spec", "readOnly": false,
						"notes": []string{
							"spec forms: local:<path> (no network), market:<id> or bare-id (networked), http(s)://…tar.gz (networked, requires --sha512)",
							"only install (market/https), update, and market refresh touch the network",
							"exit code 4 on integrity or validation failure",
						}},
					{"name": "uninstall", "summary": "remove an installed plugin and its package directory", "readOnly": false,
						"notes": []string{
							"deletes ONLY the plugin's own package directory under PluginDir; never touches user data",
							"refuses if the store's recorded path is outside the plugin directory (corrupted store guard)",
						}},
					{"name": "update", "summary": "update installed plugins from their market listing", "readOnly": false,
						"notes": []string{"--check lists pending updates (networked, read-only) without applying"}},
					{"name": "market", "summary": "browse the plugin marketplace", "readOnly": true,
						"subcommands": []string{"list (no network; built-in/cached copy)", "refresh (fetches registry.json)", "show <id>"}},
					{"name": "enable", "summary": "turn an installed plugin on (store-only write; no file changes)", "readOnly": false},
					{"name": "disable", "summary": "turn an installed plugin off (store-only write; no file changes)", "readOnly": false},
				},
			},
		},
		"safety": map[string]any{
			"prime_directive": "This tool deletes files on other people's machines. When in doubt, refuse.",
			"plugin_invariants": []string{
				"a plugin can only ADD or TIGHTEN — it cannot downgrade a protected/sensitive target",
				"a native plugin has NO deletion authority: the protocol has no delete method; deletions remain policy->clean",
				"a package with a symlink inside it is refused",
				"a downloaded artifact without a pinned sha512 is never installed; a sha512 mismatch is refused",
				"uninstall deletes only the plugin's own directory; a corrupted store path is refused",
				"the only networked operations are install/update/market refresh (GET-only, no scanned data sent)",
			},
		},
	}
}
