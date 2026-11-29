# development.md — building, testing, contributing

> Ground rules live in [AGENTS.md](AGENTS.md). Read it first — you are
> writing code that deletes files on other people's machines.

## Prerequisites

- **Go 1.22+**
- **Node + npm** (only for the M2 web/GUI work under `web/`)
- macOS or Windows for platform backends; the pure core builds and tests
  anywhere (including Linux CI)

## Build

```bash
make            # build the CLI -> ./bin/sensesearch
make cli        # same, explicit
```

The binary is built with a date-stamped `Version` via `-ldflags`.

## The Make targets

| Target | What it does |
|---|---|
| `make` / `make cli` | compile `./bin/sensesearch` |
| `make test` | `go test ./...` — the whole unit + fixture suite |
| `make race` | `go test -race` on scan / policy / safety (the concurrent pkgs) |
| `make vet` | `go vet ./...` + `gofmt -l` — **the CI floor** |
| `make fmt` | `gofmt -w main.go internal/` |
| `make fake` | scan the `FAKE_ROOT` fixture (never touches real data) |
| `make sandbox` | scan under a macOS `sandbox-exec` profile (writes denied) |
| `make clean` | remove build artifacts |
| `make help` | list all targets |

## Testing — the non-negotiables

Safety code is held to a higher bar than the rest of the repo:

- **Every refusal has a test.** If you touch `internal/safety`, add a case
  proving each guard fires. `safety_test.go` demonstrates the pattern for the
  symlink jail, protected names (case-insensitive), model weights, user
  exclusions, and OS-protected trees (`.ssh`, CloudStorage, Documents).
- **Destructive paths prove they refuse protected input.** A `clean` test must
  assert a `RiskProtected` / `Locked` candidate is never touched.
- **Race detector** on anything concurrent: `make race`.
- **`FAKE_ROOT`** for end-to-end without touching a real home. `make fake` runs
  the CLI against `internal/testdata/fakeroot`.

### How tests avoid real disk I/O

- `safety_test.go` injects a `fakeFS` map to script which paths are symlinks —
  no disk touched.
- `scan_test.go` points `paths.Env.Home` at `t.TempDir()` and `os.Chtimes` to
  simulate age.
- `trash` and `proc` sit behind interfaces (`trash.Trash`, `proc.Procs`), so the
  core is fed fakes (`trash_other.go` is a dry, non-destructive fallback).

## Web / GUI (`web/`) — M2

```bash
cd web
npm install
npm run dev         # vite dev server (falls back to a synthetic fixture)
npm run build       # tsc --noEmit && vite build
npm run typecheck   # tsc --noEmit
npm run lint        # eslint src
```

Under `vite` dev there is no Wails backend, so `App.tsx` uses
`web/src/fixture.ts` to stay previewable in a plain browser.

## Code conventions

- **Standard library first.** A new dependency needs a stated reason.
- **Layered `internal/`.** A package may only import a *lower* layer:
  `domain → paths/safety → registry → scan → plan/policy → clean → cli/gui`.
- **Pure core, thin edges.** Platform I/O lives behind interfaces.
- **Errors wrapped** with `%w` and short context. Fatal at top; collected for
  non-fatal per-path issues in the scanner.
- **`make vet` + `make test` clean is the floor.**
- **Comments explain why**, not what. Every exported symbol has a doc comment.

## Things NOT to do without asking

Per [AGENTS.md](AGENTS.md):

- Add a new runtime dependency.
- Change risk-tier semantics or selection defaults.
- Add a macOS-only / Windows-only behavior with no cross-platform fallback.
- Introduce a plugin API surface (that's M3 — design it in `docs/` first).
- Bump the Go version or restructure `internal/`.

And the absolute rules that override convenience:

- Never weaken a safety invariant.
- Never add a destructive path that skips the policy layer.
- Never follow symlinks in scan or clean.
- Read-only stays read-only (`scan` / `plan` / `agents` / `schema`).
- No secrets, no telemetry egress.

## Commit style

Imperative mood, focused scope, reference the milestone:

```
feat(policy): enforce read-only guarantee on scan/plan paths
```

See [TODO.md](TODO.md) for open work.
