package cli

// cmdSchema 输出机器可读的命令表面。AI agent（或人）可以只消费这一份文档，
// 就了解每个命令、它的参数以及退出码纪律 —— 而无需阅读源码。
//
// 这是 cx-clear 的 `schema` 模式：让 CLI 自我描述，从而能被程序化、安全地驱动。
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
		"safety": map[string]any{
			"prime_directive": "This tool deletes files on other people's machines. When in doubt, refuse.",
		},
	}
}
