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
		},
		"planned": []string{
			"plan   — freeze a deletion plan (path snapshots + inode identity)",
			"clean  — move selected candidates to the trash; requires --yes",
			"history — list past cleanups and reversible windows",
			"undo   — restore a cleanup from the trash",
		},
	}
}
