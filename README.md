# SenseScrub — AI Agent Cache Cleaner

A macOS / Windows desktop tool that finds, tags, and safely reclaims the
caches your AI coding agents leave behind — **Claude Code, Codex, Cursor,
Gemini CLI, Copilot, OpenCode**, plus the shared **MCP / skill / codegraph /
dependency-tool** caches they pull in.

Agent caches aren't generic junk. One agent scatters data across config,
credentials, sessions, plugins, and temp — all with different safety levels.
A generic disk cleaner either skips it entirely or wipes your login state and
config. SenseScrub understands the structure, classifies every item, and
makes deletion a deliberate, reversible act.

## Status

**M0 — core engine, compiling and tested.** Read-only scanning with the full
five-tier safety model. The GUI and deletion land in later milestones (see
[ARCHITECTURE.md](docs/ARCHITECTURE.md#13-里程碑)).

- ✅ Domain model (agent → component → target → candidate, five-tier risk)
- ✅ Cross-platform paths (macOS + Windows, `~` expansion, `FAKE_ROOT`)
- ✅ Safety core: symlink jail, protected names/extensions, OS protected
  trees, 24h recency guard, user exclusion rules
- ✅ Agent registry + install detection (home / PATH / desktop app)
- ✅ Parallel read-only scanner (bounded workers, cancellable, never follows links)
- ✅ AI-first CLI (`agents` / `scan` / `schema`)
- ⏳ M1: planner, executor (trash + identity re-check), history/undo
- ⏳ M2: Wails GUI + menu-bar tray

## Quick start

Requires Go 1.22+.

```bash
# Build the CLI
make            # -> ./bin/sensesearch

# List installed agents
./bin/sensesearch agents

# Read-only scan (prints tagged candidates as JSON)
./bin/sensesearch scan --agent claude,codex

# Self-describing command surface (for AI / tooling)
./bin/sensesearch schema
```

`scan` and `agents` are **strictly read-only** — they never modify the disk.

### Zero-risk testing

Set `FAKE_ROOT` to scan a fixture tree instead of your real home. The whole
engine runs against known bytes and cannot touch real data:

```bash
FAKE_ROOT=./testdata ./bin/sensesearch scan
```

## The safety model

Every candidate carries one of five risk tiers (plus "unknown"), enforced in
the domain so no UI or CLI path can unlock a protected item:

| Tier | Meaning | Pre-selected? |
|---|---|---|
| ⛔ Protected | config, credentials, keys, skill bodies, model weights | never, locked |
| 🔴 Sensitive | session history, local models | never (offer per project/month) |
| 🟡 Regret | regrows/re-downloads cheaply (prompt history, snapshots) | no |
| 🟠 Confirm | logs, old versions, temp | no |
| 🟢 Safe | pure caches that regenerate automatically | yes |
| ⚪ Unknown | looks AI-related, no rule | never, locked (shown, not offered) |

Hard invariants the engine enforces regardless of UI:

- **Credentials / keys / configs** are force-protected by name.
- **Model weights** (`.safetensors .ckpt .pt .pth .onnx .gguf`) are force-protected.
- **Symlink jail** — an intermediate link on the path aborts the delete; only
  a final-entry link is allowed.
- **24h recency** — anything modified in the last day is never pre-selected.
- **Never follow symlinks** — a link is sized/deleted as a link.
- **OS protected trees** — `.ssh`, `.gnupg`, macOS `Keychains`/`CloudStorage`/
  `Mail`, Windows `Documents`/`Desktop`, etc.
- Deletion (when it lands) moves to the **Trash** by default and is reversible.

See [ARCHITECTURE.md](docs/ARCHITECTURE.md) for the full design.

## Project layout

```
main.go                  thin entrypoint -> internal/cli
internal/
  domain/    core vocabulary: Agent, Component, Target, Candidate, Risk
  paths/     cross-platform path resolution + FAKE_ROOT
  safety/    symlink jail, protected names/extensions, OS trees, recency
  registry/  built-in agent definitions + install detection
  scan/      parallel read-only scanner
  cli/       AI-first headless interface
docs/       architecture + UX specs, HTML mockups
```

## Development

```bash
make test    # unit + safety + scanner fixture tests
make vet     # go vet + gofmt check
make fmt     # format
make fake    # build against the FAKE_ROOT fixture
```

## Design references

The design synthesizes proven patterns from six reference projects
(magpie's registry + atomic-edit + stash/undo, cleanzo's safety ladder,
cx-clear's rule structure + symlink jail + two-phase delete, 390's age
buckets + treemap, purrge's AI-classifies-never-deletes, sansheng's
provenance judgment). Details in
[ARCHITECTURE.md §2](docs/ARCHITECTURE.md#2-竞品与参考项目分析).

## License

TBD
