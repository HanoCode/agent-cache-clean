# user-guide.md — using SenseScrub today

> SenseScrub is at **M0/M1**: the read-only engine and AI-first CLI are done;
> the GUI (M2) and deletion (M1) are still landing. Everything below runs today.

## Build

Requires Go 1.26+.

```bash
make            # -> ./bin/sensesearch
```

## The three commands

The CLI is **AI-first**: `stdout` always carries exactly one machine-readable
JSON document; human-readable diagnostics go to `stderr`. Every invocation is
independent — no reliance on prior state.

### `agents` — what's installed

```bash
./bin/sensesearch agents          # only detected agents
./bin/sensesearch agents --all    # include undetected ones too
```

Reports each agent's `id`, `name`, `home`, `bin`, and whether it's `detected`.
Detection is the conjunction of: home exists, and/or binary on PATH, and/or
desktop app present.

### `scan` — read-only inventory

```bash
./bin/sensesearch scan                        # all detected agents
./bin/sensesearch scan --agent claude,codex   # specific agents
./bin/sensesearch scan --pretty               # indented JSON
./bin/sensesearch scan --workers 16           # parallel sizing workers (default 8)
```

Prints tagged, safety-classified candidates as JSON. Each candidate carries a
**risk tier** and a **kind**, so you (or an AI agent) can see exactly what is
safe to reclaim and what is locked.

**`scan` and `agents` are strictly read-only** — they never modify the disk.

### `schema` — the self-describing surface

```bash
./bin/sensesearch schema
```

Emits every command, its flags, and the exit-code discipline as one JSON
document. Drive the tool programmatically without reading source.

### `version`

```bash
./bin/sensesearch version   # -> SenseScrub <version>
```

## Reading the risk tiers

Risk is the single most important semantic. It decides pre-selection, offering,
and locking:

| Tier | Meaning | Pre-selected? |
|---|---|---|
| 🟢 `safe` | regenerates automatically | ✅ yes |
| 🟠 `confirm` | logs, old versions, temp | no |
| 🟡 `regret` | re-downloads cheaply | no |
| 🔴 `sensitive` | sessions, models (irreversible) | no |
| ⛔ `protected` | config, credentials, keys | **never** — locked |
| ⚪ `unknown` | unrecognized, but shown with its size | **never** — locked |

`protected` and `unknown` are non-selectable **in the domain**, so no CLI or UI
path can accidentally unlock them.

## Zero-risk testing

Never test against your real home. Two options:

**`FAKE_ROOT` fixture** — the whole engine runs inside a known tree:

```bash
make fake     # scans internal/testdata/fakeroot, never touches real data
```

**macOS sandbox** — a `sandbox-exec` profile that denies writes outside a
scratch dir:

```bash
make sandbox
```

## Exit codes

| Code | Meaning |
|---|---|
| `0` | success |
| `2` | bad flag |
| `3` | unknown command |
| `4` | scan / operation error |

## What's not here yet

- **Deletion (`plan` / `clean`)** lands in M1 — when it arrives it moves to the
  Trash by default and requires an explicit `--yes`. Hard delete needs opt-in
  *plus* a second confirmation.
- **GUI + menu-bar tray** land in M2.

See [TODO.md](TODO.md) for the roadmap.
