# architecture.md — SenseScrub

> A working summary of the six-layer design as it exists in `internal/` today.
> The long-form design rationale (with the disk-sample appendix) lives in
> [ARCHITECTURE.md](ARCHITECTURE.md).

## The six layers

A package may only import a *lower* layer. Never upward, never sideways.

```
        ┌──────────────────────────────────────────────┐
  edges │   cli            gui (M2)       tray (M2)    │
        └───────┬───────────────────────────────────────┘
                │
  M1 governance │   clean  ←── policy ──→ plan
                │            │
                │            ▼
  read-only     │         scan ──→ registry
                │                       │
  safety core   │              safety ──┴── paths
                │                       │
  vocabulary    │                     domain
                └──────────────────────────────────────────────┘
  platform I/O  (interfaces, behind the core)
                    trash.Trash        proc.Procs
```

- **`domain`** — the vocabulary every layer shares. No I/O.
- **`paths` / `safety`** — pure helpers: path resolution and the deletion guards.
- **`registry`** — built-in agent definitions + install detection.
- **`scan`** — the read-only filesystem pass. Produces `Candidate`s.
- **`policy`** (M1) — the *only* place a destructive action is authorized.
- **`clean`** (M1) — the executor that touches the disk.

All disk I/O and process enumeration sit behind interfaces so the pure core is
testable on any host.

## The central types (`internal/domain/domain.go`)

Everything funnels down to one shape: **Agent → Component → Target → Candidate**.

- **`Risk`** — the single most important semantic. Five tiers plus Unknown:
  `protected` · `sensitive` · `regret` · `confirm` · `safe` · `unknown`.
  `Risk.Selectable()` returns `false` for `protected` and `unknown`, so no UI or
  CLI path can unlock them — the lock lives in the domain, not the view.
  `Risk.DefaultSelected()` pre-selects **only** `safe`.
- **`Kind`** — *what* the data is, independent of which agent owns it:
  `session`, `plugin`, `skill`, `mcp`, `codegraph`, `depcache`, `log`, `temp`,
  `model`, `config`, `credential`, `other`. Drives grouping and per-kind safety.
- **`TargetKind`** — *how* a path is deleted: `directory`, `contents`
  (empty it, keep the dir — many tools require the dir to exist), or `file`.

A **`Candidate`** is one concrete, sized, safety-classified item surfaced by a
scan.

## Layer notes

### `paths`
Resolves agent homes across macOS and Windows. Rule authors write POSIX-style
paths (`/`-separated, `~` for home); `paths` converts to native separators and
anchors to the right per-OS base (uses `USERPROFILE` on Windows). **`FAKE_ROOT`**
redirects the home anchor to a fixture tree, so the whole engine can be
exercised end-to-end with zero chance of touching real data.

### `safety` — the non-negotiable guards
`SafetyGuard` is a pure oracle returning `VerdictOK` / `VerdictDenied` /
`VerdictNeedsReview`:

- **Symlink jail** — an intermediate link on a delete path aborts; only a
  final-entry link is allowed. Never follow links when sizing.
- **`ProtectedNames`** — credentials, auth, config, keybindings, `AGENTS.md`,
  `.env`, SSH keys… force-protected by basename wherever they appear.
- **`ProtectedExtensions`** — model weights (`.safetensors`, `.gguf`, `.ckpt`,
  …). `.bin` is deliberately *not* a global block; model dirs protect
  themselves via `RiskProtected`.
- **`Recency`** (24h) — recent work is never pre-selected; the user may still
  opt in explicitly.

### `registry`
The built-in agent set (`Builtins`), following magpie's "data struct +
per-agent constructor + `Detected()`" pattern. Detection is the conjunction of:
home exists, and/or binary on PATH, and/or desktop app present. System-level
subsystems (MCP, codegraph, dependency caches) are modeled as agents so they
flow through the same scan/plan/clean pipeline. Each agent lists only genuinely
cleanable or genuinely worth-surfacing targets; protected config and credential
files are named so they are never offered.

### `scan`
Read-only. Bounded worker pool (default 8 workers) for directory sizing;
direct `stat` rollup rather than shelling out to `du`. Every entry takes a
`context.Context` so the GUI/CLI can cancel mid-scan. Non-fatal per-path errors
are collected, not fatal — a scan succeeds even with some unreadable dirs.

### `policy` (M1)
`Authorizer.Authorize` applies four defense-in-depth gates:
`rule → safety → policy → (confirmation above)`. A denial is final for that
item in that run; the executor skips, never forces. Capabilities
(`read.home`, `trash.move`, `trash.harddelete`, `proc.list`, `guard.autostart`,
`ui.notify`) are granted by the host and never assumed. `Effect` is
`Allow` / `Skip` / `NeedsConfirm`; `Mode` is `trash` (default) or `harddelete`
(requires opt-in + re-confirm). The running-process lock refuses to delete an
agent's non-`RunSafe` data while that agent is live.

### `trash` / `proc` — platform edges
- **`trash.Trash`** moves to the OS trash and *never* hard-deletes.
  Backends by build tag: `trash_darwin.go` (moves directly — scripting Finder
  times out headless, AppleEvent -1712), `trash_windows.go`, `trash_other.go`
  (dry fallback for tests/CI). `Available()` returns false ⇒ offer nothing,
  never fall back to hard delete. `Entry` records each move for the undo ledger.
- **`proc.Procs`** reports which agent processes are live, driving the
  running-process lock. Never needs elevation; on failure the caller treats the
  agent as unknown and policy refuses rather than risk a scan/delete race.

### `cli`
AI-first (the cx-clear pattern): **stdout carries exactly one machine-readable
JSON document**, human diagnostics go to stderr, the default is read-only, and
every invocation is independent. `schema` emits the full self-describing command
surface. Exit codes: `0` success · `2` bad flag · `3` unknown command ·
`4` operation error.

## Cross-cutting invariants

These are enforced in code and must never be weakened (see
[../PROJECTS.md](../PROJECTS.md#non-negotiable-invariants)):

1. `scan` / `plan` are strictly read-only — only `clean` mutates.
2. Deletion moves to Trash by default; hard delete needs opt-in + re-confirm.
3. `protected` / `unknown` are never selectable.
4. Credentials / keys / configs / model weights are force-protected.
5. The symlink jail holds.
6. The 24h recency guard holds.
7. The adviser classifies but never deletes.

## Further reading

- [ARCHITECTURE.md](ARCHITECTURE.md) — full design + disk-sample appendix
- [DESIGN.md](../DESIGN.md) — UI system + the permissions/capabilities model
- [../docs/EXPERIENCE_UX.md](EXPERIENCE_UX.md) — interaction spec
