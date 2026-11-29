# TODO.md — SenseScrub

> Open work, ordered by milestone. Source of truth for status is
> [PROJECTS.md](PROJECTS.md#milestones); the invariants in
> [AGENTS.md](AGENTS.md) apply to every item below.

## M0 — core engine ✅ done

- [x] Domain model (agent → component → target → candidate, five-tier risk)
- [x] Cross-platform paths (macOS + Windows, `~` expansion, `FAKE_ROOT`)
- [x] Safety core: symlink jail, protected names/extensions, OS protected
      trees, 24h recency guard, user exclusion rules
- [x] Agent registry + install detection (home / PATH / desktop app)
- [x] Parallel read-only scanner (bounded workers, cancellable, never follows links)
- [x] AI-first CLI (`agents` / `scan` / `schema`)

## M1 — governance, policy, clean + undo 🚧 in progress

- [ ] **`clean` executor** — turn a selection into a trashed operation; consult
      `policy.Authorizer` before touching anything; skip (never force) denials.
- [ ] **`plan`** — read-only diff of "what would happen" for a selection.
- [ ] **Trash backends** — wire `trash_darwin.go` / `trash_windows.go`; keep
      `trash_other.go` dry fallback. Honor `Available()` (offer nothing rather
      than hard-delete).
- [ ] **Running-process lock** — feed `proc.Procs` into policy so a live agent's
      non-`RunSafe` data is refused.
- [ ] **`CapHardDelete`** — opt-in + second confirmation; default stays Trash.
- [ ] **History / undo ledger** — persist `trash.Entry` records; restore path.
- [ ] **Runaway bounds** — enforce `MaxEntries` / `MaxBytes` per run.
- [ ] **Tests** — every destructive path proves it refuses `RiskProtected` /
      `Locked` input; `make race` green.

## M2 — GUI + tray ⏳

- [ ] Wails shell carrying the design system (`web/src/App.tsx` scaffold).
- [ ] Views from [EXPERIENCE_UX.md](docs/EXPERIENCE_UX.md): scan, per-agent,
      breakdown, report.
- [ ] The **Organism** (`web/src/components/Organism.tsx`) driven by real scan
      state instead of the fixture.
- [ ] Menu-bar tray.
- [ ] Replace `web/src/fixture.ts` with the live Wails binding layer.
- [ ] **Storage-map view** — the zoomable treemap from
      [STORAGE_MAP.md](docs/STORAGE_MAP.md); needs a backend
      `Aggregate(root, candidates) StorageNode`.

## M3 — plugin system ⏳

- [ ] Declarative `agents.d/` (rule files, no recompile).
- [ ] Native `pluginrt` runtime — design the API surface in `docs/` first
      (per [AGENTS.md](AGENTS.md), don't introduce it ad hoc).

## M4 — resident tray, guard, adviser ⏳

- [ ] Low-disk background guard (`CapAutostart`).
- [ ] OS notifications (`CapNotify`).
- [ ] Optional AI adviser — **classifies only, never deletes**.

## M5 — packaging + signing ⏳

- [ ] macOS notarization.
- [ ] Windows Authenticode signing.

---

## Standing checks before any "done"

A change is done when `make vet` is clean, `make test` passes (plus `make race`
for anything touching the scanner or safety), the safety invariants are not
weakened, and destructive paths have a test proving they refuse protected input.
