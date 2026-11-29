# AGENTS.md — working in this repo

> Instructions for AI coding agents (and humans who want the ground rules).
> Read this fully before making changes. It overrides general habits.

## Read order

1. This file
2. [PROJECTS.md](PROJECTS.md) — charter, invariants, milestones
3. [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — the six-layer design
4. [DESIGN.md](DESIGN.md) — UI system + permissions model
5. [docs/EXPERIENCE_UX.md](docs/EXPERIENCE_UX.md) — interaction spec

## The prime directive

**You are writing code that deletes files on other people's machines.** A bug
here is data loss, not a cosmetic glitch. When in doubt, refuse. When a rule
conflicts with convenience, the rule wins.

## Absolute rules

- **Never weaken a safety invariant.** The list in
  [PROJECTS.md](PROJECTS.md#non-negotiable-invariants) is not negotiable. If a
  test asserts a protected path is refused, do not change the test to make the
  code pass — fix the code.
- **Never add a destructive code path that skips the policy layer.** All
  mutations go through `internal/policy` → `internal/clean`. No direct
  `os.Remove` outside `internal/clean`.
- **Never follow symlinks** in scan or clean.
- **Read-only stays read-only.** `scan`, `plan`, `agents`, `schema` must not
  mutate the disk. There is a test for this; keep it passing.
- **No secrets, no telemetry egress.** The tool never phones home. Do not add
  network calls that send scanned paths or file contents anywhere.

## Code conventions

- **Go 1.26.** Standard library first. Dependencies need a stated reason.
- **Package layout is layered** (`internal/`): `domain` → `paths`/`safety` →
  `registry` → `scan` → `plan`/`policy` → `clean` → `cli`/`gui`. A package may
  only import a *lower* layer. Never import upward or sideways.
- **Pure core, thin edges.** Safety and domain logic is pure and exhaustively
  unit-tested. Platform I/O lives behind interfaces (`trash.Trash`,
  `proc.Procs`) so the core is testable on any host.
- **Errors are wrapped** with `%w` and a short context. Fatal-at-top, collected
  for non-fatal per-path issues in the scanner.
- **gofmt + `go vet` clean** is the floor. Run `make vet && make test`.
- **Comments explain why**, not what. Every exported symbol has a doc comment.

## Testing rules

- **Safety code has a test for every refusal.** If you touch
  `internal/safety`, there must be a case proving each guard fires.
- **Destructive paths are proven to refuse protected input.** A `clean` test
  must assert that a `RiskProtected` or `Locked` candidate is never touched.
- **Race detector** on anything concurrent: `go test -race ./internal/scan/`.
- **FAKE_ROOT** for end-to-end without touching a real home.
  `make fake` runs the CLI against a fixture.

## Permissions / capabilities model

The engine declares *capabilities* it needs; the host grants or denies them.
See [DESIGN.md §Permissions](DESIGN.md#permissions--capabilities). Never
assume a capability is granted — check, and degrade gracefully (e.g. if Trash
is unavailable, offer nothing rather than hard-delete).

## Things you should NOT do without asking

- Add a new runtime dependency.
- Change the risk-tier semantics or the selection defaults.
- Add a Windows-only or macOS-only behavior without a cross-platform fallback.
- Add a new agent or cleanup target anywhere other than `internal/registry` — there
  is no plugin system; every agent and cleanup type is built into the host registry.
- Reintroduce a plugin/extension API surface — it was deliberately removed. Design
  it in `docs/` and get sign-off first.
- Bump the Go version or restructure `internal/`.

## Commit style

Imperative mood, focused scope. Reference the milestone. Example:
`feat(policy): enforce read-only guarantee on scan/plan paths`

When the user asks for a commit, append the trailer:
`Co-Authored-By: Claude Code <noreply@anthropic.com>`
