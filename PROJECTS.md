# PROJECTS.md — SenseScrub

> Project charter for humans *and* AI agents. If you are an AI agent working in
> this repo, read [AGENTS.md](AGENTS.md) first, then this file.

## What this is

**SenseScrub** — a macOS / Windows desktop tool that finds, tags, and safely
reclaims the caches AI coding agents leave behind (Claude Code, Codex, Cursor,
Gemini CLI, Copilot, OpenCode) plus the shared MCP / skill / codegraph /
dependency-tool caches they pull in.

Agent caches are not generic junk. One agent scatters data across config,
credentials, sessions, plugins, and temp — all with different safety levels. A
generic cleaner either skips it or wipes login state. SenseScrub understands
the structure, classifies every item, and makes deletion a deliberate,
reversible act.

## The one-line promise

> **It never destroys anything you can't get back.** Deletion goes to the
> Trash by default, is reversible, and credentials / configs / model weights
> are structurally locked.

## Non-negotiable invariants

These are enforced in code and must never be weakened:

1. **Scan and plan are strictly read-only.** Only `clean` mutates the disk.
2. **Deletion moves to the Trash by default.** Hard delete requires an explicit
   user opt-in plus a second confirmation.
3. **Protected and Unknown are never selectable** — enforced in `domain.Risk`,
   not just the UI.
4. **Credentials / keys / configs / model weights are force-protected** by name
   and extension, regardless of what a rule claims.
5. **The symlink jail** — an intermediate link on a delete path aborts; only a
   final-entry link is allowed. Never follow links when sizing.
6. **24h recency guard** — recent work is never pre-selected.
7. **The AI adviser classifies but never deletes.** Deletion always routes
   through an explicit human confirmation.

## Milestones

| M | Scope | Status |
|---|---|---|
| M0 | Core engine: domain, paths, safety, registry, read-only scan, AI-first CLI | ✅ done, tested |
| M1 | Governance scaffolding, permission/policy layer, trash backends, plan + clean + undo | 🚧 in progress |
| M2 | Wails GUI + menu-bar tray (the experience mock as React) | ⏳ |
| M3 | Plugin system (declarative `agents.d/` + native `pluginrt`) | ⏳ |
| M4 | Resident tray, low-disk guard, advisor (optional AI) | ⏳ |
| M5 | Packaging + signing (macOS notarize, Windows Authenticode) | ⏳ |

## Owners & channels

- **Repo:** `github.com/HanoCode/agent-cache-clean`
- **Branch:** `main` (trunk-based; short-lived feature branches)
- **Docs:** see [docs/](docs/) — [ARCHITECTURE.md](docs/ARCHITECTURE.md),
  [EXPERIENCE_UX.md](docs/EXPERIENCE_UX.md)

## Definition of done

A change is "done" when: `make vet` is clean, `make test` passes (including the
race detector for anything touching the scanner or safety), the safety
invariants above are not weakened, and destructive paths have a test proving
they refuse protected input.
