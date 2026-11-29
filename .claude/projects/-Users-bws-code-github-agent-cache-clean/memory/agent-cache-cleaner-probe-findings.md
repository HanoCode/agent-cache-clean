---
name: agent-cache-cleaner-probe-findings
description: Live-verified macOS constraints and cache-size facts that shaped the SenseScrub design
metadata:
  type: project
---

Probed on the real dev machine (macOS, 2026-11-29) while building agent-cache-clean (SenseScrub). These are measured facts, not docs:

- **Headless trash via Finder times out** — `osascript ... tell Finder to delete` fails with AppleEvent -1712 when no window server. So the darwin trash backend moves to `~/.Trash` directly; the GUI binary gets a window server, the CLI does not.
- **macOS `sandbox-exec -D VAR=val` params are rejected** ("unbound variable") on this host. `make sandbox` bakes HOME/SCRATCH into a generated profile via sed instead.
- **Electron updater leftovers are the biggest safe win (~8.8 GB)** — `~/Library/Caches/*ShipIt`, `*-updater` hold already-applied `update.zip`s. 13× larger than all agent dotfolders combined (~672 MB). This is the tool's core value over dotfolder-only cleaners.
- **App data ≠ cache**: `com.qoder.app.stable/main.sqlite` (1.5G) is a session DB (sensitive), not cache; `Code Cache`/`logs` in the same dir are safe. Must split by subdirectory.
- Codex memory/state (`state_*/goals_*/memories_*.sqlite`) is `regret` tier (learned context), not `safe`. Grok `~/.grok/downloads/` is a self-update binary (182M, safe). OpenCode `opencode.db` (48M) is the main session DB (sensitive).

**Why:** these are platform constraints and cache-topology facts that a cleaner must respect to avoid data loss or over-claiming capability.
**How to apply:** when touching `internal/trash`, `internal/policy`, or registry targets, honor these; don't re-assume Finder scripting works or that updater leftovers are risky.
