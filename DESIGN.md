# DESIGN.md — SenseScrub design system & permissions model

> Two halves: the **UI design system** (tokens, components, the organism) and
> the **permissions / capabilities model** (how the app earns and scopes
> access to destructive power). Both are normative — the implementation must
> match, and changes here are changes to the contract.

## Part I — UI design system

Tokens are the single source of truth. The HTML mock
([docs/sensesearch-experience.html](docs/sensesearch-experience.html)) and the
future React app both read from this table.

### Design principles

1. **Safety is visible.** Risk is always shown as color **+ label + emoji**,
   never color alone (color-blind safe).
2. **Feedback is immediate and causal.** Every action responds within 100ms;
   the organism's mood tracks the user's *intent*, not random animation.
3. **Destructive actions are loud and reversible.** Trash promise is always in
   view; hard delete is hidden behind an opt-in plus a second confirm.
4. **Personalization is structural**, never overriding safety semantics.

### Color tokens

**Risk palette — semantic, globally unique, never reused for decoration:**

| Token | Hex | Meaning |
|---|---|---|
| `--safe` | `#3aa76d` | 🟢 regenerates automatically |
| `--confirm` | `#007aff` | 🟠 logs / old versions / temp |
| `--regret` | `#e8954a` | 🟡 re-downloads cheaply |
| `--sens` | `#e5484d` | 🔴 sessions / models (irreversible) |
| `--prot` | `#9aa0a6` | ⛔ protected (locked) |
| `--unknown` | `#b0b4ba` | ⚪ unrecognized (shown, never offered) |

Soft variants (`--*-soft`) are the same hue at ~14% alpha for backgrounds.

**Accent palette — personal taste, drives primary actions:**
`coral #ff6b5b` · `ocean #3ba6ff` · `forest #34c77b` · `violet #a06bff` ·
`sakura #ff6fa8`. Accent **never** overrides a risk color.

**Theme palette — three time-of-day moods** (`dawn` warm paper, `dusk` default
low-contrast, `midnight` OLED). Each defines `--bg`, `--card`, `--line`,
`--ink-1..4`. See the mock's `:root[data-theme=...]` blocks for exact values.

### Typography & spacing

- Font: `-apple-system, "SF Pro Text", "PingFang SC", "Segoe UI"`.
- Mono: `"SF Mono", ui-monospace` for **all paths** (paths must never wrap
  ambiguously).
- Numeric: `font-variant-numeric: tabular-nums` for every size/count so columns
  align.
- Radii: `--r-sm 7 / --r-md 11 / --r-lg 16 / --r-xl 22`.
- Easing: `--ease cubic-bezier(.22,1,.36,1)`, `--spring cubic-bezier(.34,1.56,.64,1)`.

### Components

| Component | Rule |
|---|---|
| **Organism** | SVG lifeform; mood = `data-mood` ∈ `pristine/content/uneasy/grimy/critical`. Mood is a *pure function* of reclaimable ratio + selected risk. Respects `prefers-reduced-motion`. |
| **StackBar** | Per-agent risk composition. Segments clickable, colored by risk token. |
| **CandidateRow** | 9 columns; `cb` disabled + row dimmed when `Locked`. Path always mono. |
| **AgeSlider** | Maps `AGE_STEPS` to a live "freeing X" estimate. Does not clobber manual selection. |
| **ActionBar** | Sticky; appears only when `selected>0`; always shows the trash promise. |
| **ConfirmDialog** | Groups paths by risk; **lists full paths**; sensitive items in their own group; three-fold trash promise. |

### Motion budget

Only `transform` / `opacity` animate (compositor-only). `prefers-reduced-motion:
reduce` disables breathing, ambient blobs, and confetti. Confetti fires **only
after** a successful trash move — never on failure.

## Part II — Permissions & capabilities

This is the part most tools get wrong. SenseScrub treats destructive power as a
**scoped capability that must be granted, checked, and revocable** — never an
assumed global right.

### Capability registry

The engine declares capabilities; the host grants or denies them. Code must
**check, never assume**.

```go
type Capability string
const (
    CapReadHome      Capability = "read.home"        // stat/walk the user home
    CapTrashMove     Capability = "trash.move"       // move to OS trash
    CapHardDelete    Capability = "trash.harddelete" // permanent delete (opt-in)
    CapProcessList   Capability = "proc.list"        // detect running agents
    CapAutostart     Capability = "guard.autostart"  // register low-disk daemon
    CapNotify        Capability = "ui.notify"        // OS notifications
)
```

`internal/policy` is the **only** place that resolves capabilities into an
`Effect` (`Allow` / `Deny` / `Prompt`). Callers never decide for themselves.

### Layered access control (defense in depth)

Four independent gates, all of which must pass before a single byte is deleted.
Any one refusing means the item is skipped, not deleted.

1. **Rule gate** — `domain.Risk.Selectable()` + target `DefaultSelected`.
   Protected / Unknown are non-selectable at the type level.
2. **Safety gate** — `internal/safety`: protected basenames, model-weight
   extensions, OS protected trees, user exclusion rules, symlink jail.
3. **Policy gate** — `internal/policy`: runtime conditions — running-process
   lock (unless `RunSafe`), recency guard, granted capabilities, hard-delete
   authorization, per-run byte/entry budget.
4. **Confirmation gate** — UI (or `clean --yes` for CLI) with full path
   disclosure; sensitive items require a distinct acknowledgment.

### OS permissions — honest facts (probed, not aspirational)

These are constraints discovered by actually probing this machine. They are
recorded so we design around reality:

- **Full Disk Access (macOS TCC).** Reading other apps' containers, Mail,
  Messages, some `~/Library` subtrees, and (for the optional low-disk guard)
  sending notifications requires the user to grant the app Full Disk Access in
  System Settings. We **degrade gracefully**: directories TCC blocks are
  reported as scan errors, never silently skipped, and the UI surfaces "N paths
  need Full Disk Access."
- **Trash without a window server.** Probing showed that scripting **Finder
  times out headlessly** (AppleEvent error `-1712`). Therefore the macOS trash
  backend must use a direct filesystem move to `~/.Trash` (or the `Trash` API),
  **not** Finder AppleEvents. The GUI binary gets a window server; the headless
  CLI does not. `trash.Trash` is an interface with per-OS implementations so
  the core stays testable.
- **Hard delete is opt-in.** `CapHardDelete` is denied unless the user enabled
  it in Settings *and* re-confirms. Default is always Trash.
- **No network.** No capability grants egress. The tool never uploads scanned
  paths or contents.
- **Development confinement.** `sandbox-exec` is available on macOS and can wrap
  dev/test runs to deny writes outside a scratch dir (`make sandbox`). It is a
  dev aid, **not** the shipping security boundary — the policy layer is.

### What the app may never do

- Touch anything under a protected tree, even if a rule asks.
- Delete while the owning agent runs (unless the target is `RunSafe`).
- Escalate its own capabilities at runtime.
- Follow a symlink out of the scan root.
- Send any scanned path, name, or content off the machine.
