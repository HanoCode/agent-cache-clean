# project-overview.md — SenseScrub

> The 60-second orientation. For depth, follow the links at the bottom.

## What it is

**SenseScrub** is a macOS / Windows desktop tool that finds, tags, and safely
reclaims the caches AI coding agents leave behind — **Claude Code, Codex,
Cursor, Gemini CLI, Copilot, OpenCode** — plus the shared **MCP / skill /
codegraph / dependency-tool** caches they pull in.

## The problem it solves

Agent caches are not generic junk. A single agent scatters data across config,
credentials, sessions, plugins, and temp — each with a **different safety
level**. A generic disk cleaner either skips agent caches entirely, or wipes
your login state and settings to reclaim a few MB.

SenseScrub understands the structure. It classifies every item into one of five
risk tiers and makes deletion a deliberate, reversible act.

## The one-line promise

> **It never destroys anything you can't get back.** Deletion goes to the Trash
> by default, is reversible, and credentials / configs / model weights are
> structurally locked — enforced in the domain, not just the UI.

## How it works, in one pass

1. **Registry** declares each agent's cache topology (components → targets).
2. **Detection** resolves which agents are installed (home exists / binary on
   PATH / desktop app present).
3. **Scan** walks those targets read-only, never following symlinks, sizing
   each and tagging it with a risk tier and a `Kind` (session, credential,
   model, …).
4. **Safety + Policy** gate what may ever be deleted: symlink jail, protected
   names/extensions, 24h recency guard, running-process lock, capability checks.
5. **Plan → Clean** (M1) turns a user's selection into a trashed, undoable
   operation. The AI adviser may *classify* but never *deletes*.

## Layered architecture

`internal/` is strictly layered — a package may only import a lower layer:

```
domain → paths / safety → registry → scan → plan / policy → clean → cli / gui
```

The core is pure and exhaustively unit-tested; platform I/O sits behind
interfaces (`trash.Trash`, `proc.Procs`).

## Milestones

| M | Scope | Status |
|---|---|---|
| M0 | Core engine, read-only scan, AI-first CLI | ✅ done |
| M1 | Policy layer, trash backends, plan + clean + undo | 🚧 in progress |
| M2 | Wails GUI + menu-bar tray | ⏳ |
| M3 | Plugin system (`agents.d/`) | ⏳ |
| M4 | Resident tray, low-disk guard, adviser | ⏳ |
| M5 | Packaging + signing | ⏳ |

## Reading order

1. [user-guide.md](user-guide.md) — using the CLI today
2. [architecture.md](architecture.md) — how the pieces fit (→ deep dive:
   [ARCHITECTURE.md](ARCHITECTURE.md))
3. [development.md](development.md) — building, testing, contributing
4. [component-api.md](component-api.md) — package & type reference
5. [TODO.md](TODO.md) — what's next
