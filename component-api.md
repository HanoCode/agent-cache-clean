# component-api.md — package & type reference

> The public surface of each `internal/` package. This is a map, not a
> transcript — read the source for full doc comments. Layering rule: a package
> may only import a **lower** layer.

---

## `internal/domain`

The shared vocabulary. No I/O, no platform concerns.

**`type Risk string`** — `RiskProtected` · `RiskSensitive` · `RiskRegret` ·
`RiskConfirm` · `RiskSafe` · `RiskUnknown`

- `func (r Risk) Selectable() bool` — false for `protected` and `unknown`.
  The structural lock that no UI/CLI path can bypass.
- `func (r Risk) DefaultSelected() bool` — true only for `safe`.

**`type Kind string`** — what the data *is*: `KindSession`, `KindPlugin`,
`KindSkill`, `KindMCP`, `KindCodegraph`, `KindDepCache`, `KindLog`, `KindTemp`,
`KindModel`, `KindConfig`, `KindCred`, `KindOther`.

**`type TargetKind string`** — how a path is deleted: `TargetDirectory` ·
`TargetContents` (empty, keep dir) · `TargetFile` · `TargetGlob` ·
`TargetStaleVersions` (keep newest per name-version).

**`type Target struct`** — one cleanable path.

| Field | Purpose |
|---|---|
| `ID` | stable id within the component |
| `RelPath` | relative to agent home, `/`-separated, may contain globs |
| `Kind` | `TargetKind` |
| `Risk` | risk tier |
| `Description` | human text: what it is + what deletion costs |
| `AgeBy` | `""` (off) · `"entry"` (newest mtime among top-level children) · `"file"` |
| `Age` | minimum age before cleanable; zero = any |
| `DefaultSelected *bool` | overrides `Risk.DefaultSelected()` when non-nil |
| `RunSafe bool` | deletable even while the agent runs (safe temp only) |

**`type AgentComponent struct`** — `ID` (e.g. `"sessions"`), `Label`
(display name), `Kind`, `Targets []Target`. The unit the UI's per-agent view
expands.

**`type Candidate struct`** — one sized, safety-classified item surfaced by a
scan. Mirrored 1:1 by `Candidate` in `web/src/types.ts`.

---

## `internal/paths`

Cross-OS home/base resolution. Rule authors write POSIX paths; this converts.

**`type Env struct`** — `Home string`, `OS string` (`darwin`/`windows`/`linux`),
`Getenv func(string) string`. Injectable so tests never touch the real machine.

- `func OS() Env` — production env. **`FAKE_ROOT`**, when set, redirects the
  home anchor to that directory (`Getenv` is stubbed to ignore real XDG/APPDATA)
  so a scan runs entirely inside a fixture tree. On Windows uses `USERPROFILE`.
- `func (e Env) Resolve(p string) string` — expand `~` and native separators.

---

## `internal/safety`

The non-negotiable deletion guards. Pure and side-effect free.

**`var ProtectedNames map[string]bool`** — force-protected basenames
(credentials, auth, config, keybindings, `AGENTS.md`, `.env`, SSH keys, …).

**`var ProtectedExtensions map[string]bool`** — model weights
(`.safetensors`, `.ckpt`, `.pt`, `.pth`, `.onnx`, `.gguf`). `.bin` is
deliberately excluded globally; model dirs protect themselves via
`RiskProtected`.

**`const Recency = 24 * time.Hour`** — "leave it alone, the user may be in it."

**`type Verdict int`** — `VerdictOK` · `VerdictDenied` · `VerdictNeedsReview`.

**`type Guard struct`** — reusable safety oracle, safe for concurrent use.

- `func NewGuard(env paths.Env, now time.Time, extra []string) *Guard` — `extra`
  are the user's additional protected absolute paths (e.g. `~/.ssh`).
- `func IsSymlinkJailBroken(root, candidate string, isLink func(string) (bool, error)) (bool, error)`
  — walks root→**parent** of the candidate; an intermediate link breaks the jail
  (abort), only a final-entry link is allowed.

---

## `internal/registry`

Built-in agent definitions + install detection (magpie pattern).

**`type Agent struct`** — `domain.Agent` + `AbsHome string` (resolved once so
callers never re-expand `~`).

**`type Registry struct`** — immutable after construction, concurrency-safe.

- `func Builtins(env paths.Env) *Registry` — the built-in set: Claude Code,
  Codex, Cursor, Gemini CLI, Copilot, OpenCode, plus system subsystems modeled
  as agents (MCP, codegraph, dependency caches) so they flow through the same
  pipeline.
- `func (r *Registry) All() []*Agent`
- `func (r *Registry) Detected(env paths.Env) []*Agent`
- `func (a *Agent) Detected(env paths.Env) bool` — home exists / binary on PATH
  / desktop app present.

---

## `internal/scan`

The read-only filesystem pass. Never mutates the disk.

**`type Options struct`** — `Env`, `Now`, `Workers` (default 8), `ExtraProtected`,
`IncludeOrphans`.

**`type Result struct`** — `Candidates []domain.Candidate`, `Agents
[]*registry.Agent`, `Errors []error` (non-fatal per-path; a scan succeeds with
errors).

- `type Scanner struct` / `func New(Options) *Scanner`
- `func (s *Scanner) Run(ctx context.Context, reg *registry.Registry, agentIDs []string) (*Result, error)`
  — bounded worker pool, direct `stat` sizing (no `du`), cancellable, never
  follows symlinks.

---

## `internal/policy` (M1)

The **only** place a destructive action is authorized. Pure — no I/O.

**`type Capability string`** — `CapReadHome` · `CapTrashMove` ·
`CapHardDelete` · `CapProcessList` · `CapAutostart` · `CapNotify`. Granted by
the host; never assumed.

**`type Mode string`** — `ModeTrash` (default) · `ModeHardDelete`.

**`type Input struct`** — `Now`, `Mode`, `Granted map[Capability]bool`,
`RunningAgents map[string]bool`, `ConfirmToken string`, `MaxEntries`,
`MaxBytes`. All supplied by the host.

**`type Effect int`** — `Allow` · `Skip` · `NeedsConfirm`.

**`type Decision struct`** — `Effect`, `Reason`, `TrashMode`.

- `type Authorizer struct` / `func NewAuthorizer(guard *safety.Guard, in Input) *Authorizer`
- `func (a *Authorizer) Authorize(c domain.Candidate) Decision` — applies
  `rule → safety → policy`. A denial is final for that item in that run.

---

## `internal/trash` (platform edge)

**`type Trash interface`** — `Move(ctx, paths) (moved []string, err)`,
`Name() string`, `Available() bool`. Never hard-deletes; `Available()==false`
⇒ offer nothing, never fall back to hard delete. `Entry` records each move for
the undo ledger. Backends by build tag: `trash_darwin.go` (moves directly —
Finder AppleScript times out headless), `trash_windows.go`, `trash_other.go`
(dry, for tests/CI).

---

## `internal/proc` (platform edge)

**`type Procs interface`** — `Running(ctx, prefixes []string) (map[string]bool, error)`.
Never needs elevation; on failure the caller treats the agent as unknown and
policy refuses (avoids a scan/delete race).

- `func Matcher(live, prefixes []string) map[string]bool` — pure, case-
  insensitive substring match; used by backends and tests alike.

---

## `internal/cli`

AI-first headless entrypoint. **stdout = exactly one JSON document**, stderr =
diagnostics, default read-only, every invocation independent.

- `func Main(args []string) int` — dispatch, separated from `main()` to be
  test-driveable.
- `var Version string` — set via `-ldflags`.
- Commands: `agents [--all]`, `scan [--agent] [--pretty] [--workers]`, `schema`,
  `version`.
- Exit codes: `0` success · `2` bad flag · `3` unknown command · `4` scan error.

---

## Web contract (`web/src/types.ts`)

The **single contract** between the Wails backend and React. Kept
dependency-free. Mirrors the Go domain:

- `Risk`, `Kind`, `AgeBucket` — string unions mirroring `domain.*`.
- `TargetKey` — `{ agentId, componentId, targetId }`.
- `Candidate` — full scanned unit incl. `risk`, `size`, `files`, `modTime`,
  `ageBucket`, `selected`, `locked`, `lockReason`, `runSafe`.
- `AgentInfo` — sidebar/per-agent view model (adds `running`).
- `Preferences` — theme / accent / voice / organism / selection / delete mode.

`web/src/store.ts` derives UI state (`deriveMood`, `healthPercent`,
`selectedSize`, `breakdown`); `Organism.tsx` is the mood-tracking mascot.
