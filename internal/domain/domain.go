// Package domain defines the core vocabulary shared by every layer:
// scan, plan, clean, report, the GUI, and the CLI.
//
// The types here are intentionally free of I/O and platform concerns so
// they can be reasoned about and unit-tested in isolation.
package domain

import "time"

// Risk is the five-tier safety classification plus an "unknown" bucket.
//
// It is the single most important semantic in the product: it is the only
// thing that decides whether a candidate is pre-selected, offered, or
// locked. The UI, CLI, planner, and executor must all agree on it.
type Risk string

const (
	// RiskProtected: config, credentials, keys, skill/plugin bodies, the
	// version in use. Never offered for cleaning. UI locks it.
	RiskProtected Risk = "protected"

	// RiskSensitive: conversation history, local models, VM images.
	// Offered per project/month, never pre-selected, last 24h guarded.
	RiskSensitive Risk = "sensitive"

	// RiskRegret: regrows or re-downloads cheaply (prompt history, file
	// snapshots, generated images). Offered, not pre-selected.
	RiskRegret Risk = "regret"

	// RiskConfirm: logs, old versions, temp files. Offered, not pre-selected.
	RiskConfirm Risk = "confirm"

	// RiskSafe: pure caches that regenerate automatically. Pre-selected.
	RiskSafe Risk = "safe"

	// RiskUnknown: looks AI-related but has no rule. Listed with its size
	// so nothing is hidden, but NEVER offered for cleaning.
	RiskUnknown Risk = "unknown"
)

// Selectable reports whether a risk tier may ever be checked by the user.
// Protected and Unknown are structurally non-selectable — this is enforced
// here, in the domain, so no UI or CLI path can accidentally unlock them.
func (r Risk) Selectable() bool {
	switch r {
	case RiskProtected, RiskUnknown:
		return false
	default:
		return true
	}
}

// DefaultSelected reports the initial checkbox state for a target of this
// risk. Only RiskSafe is pre-selected (cx-clear's `defaultSelected` rule),
// with one documented exception handled at the target level: a Safe item
// that is expensive to rebuild sets its own defaultSelected=false.
func (r Risk) DefaultSelected() bool { return r == RiskSafe }

// Kind classifies WHAT a piece of data is, independent of which agent owns
// it. It drives UI grouping, the tag system, and per-kind safety rules
// (e.g. credentials are force-protected regardless of agent).
type Kind string

const (
	KindSession   Kind = "session"    // conversation / transcript history
	KindPlugin    Kind = "plugin"     // plugin/marketplace caches
	KindSkill     Kind = "skill"      // skill bodies (protected) vs runtime cache
	KindMCP       Kind = "mcp"        // MCP server caches, npx/uv temp packages
	KindCodegraph Kind = "codegraph"  // codegraph index directories
	KindDepCache  Kind = "depcache"   // npm/pnpm/uv/pip/go/cargo dependency caches
	KindLog       Kind = "log"        // logs, crash dumps
	KindTemp      Kind = "temp"       // temp dirs, computer-use scratch
	KindModel     Kind = "model"      // model weights (force-protected)
	KindConfig    Kind = "config"     // config files (force-protected)
	KindCred      Kind = "credential" // credentials / keys (force-protected)
	KindOther     Kind = "other"
)

// TargetKind describes HOW a Target's path should be interpreted and how
// deletion treats it. These mirror the cleaning modes proven by 390 and
// cx-clear.
type TargetKind string

const (
	// TargetDirectory deletes the directory itself.
	TargetDirectory TargetKind = "directory"
	// TargetContents empties a directory but keeps the directory. Many
	// tools require the directory to exist at startup.
	TargetContents TargetKind = "contents"
	// TargetFile deletes a single file.
	TargetFile TargetKind = "file"
	// TargetGlob deletes every path matching a glob pattern.
	TargetGlob TargetKind = "glob"
	// TargetStaleVersions groups entries by name-version and keeps only the
	// newest (Electron updater leftovers, old runtimes).
	TargetStaleVersions TargetKind = "stale_versions"
)

// Target is one cleanable path under an agent's home. A component owns
// several targets; each is judged independently.
type Target struct {
	ID          string     // stable id, unique within the component
	RelPath     string     // relative to the agent home, "/"-separated, may contain globs
	Kind        TargetKind // how to interpret RelPath
	Risk        Risk
	Description string // human text: what it is + what happens if deleted

	// AgeBy controls the time filter. "" disables it; "entry" uses the
	// newest mtime among each top-level subdirectory's contents; "file"
	// uses the file's own mtime.
	AgeBy string
	// Age is the minimum age (relative to now) before a candidate is
	// considered cleanable. Zero means "any age".
	Age time.Duration

	// DefaultSelected overrides Risk.DefaultSelected() when non-nil. Used
	// for the documented exception: an expensive-to-rebuild Safe item sets
	// false so it is not pre-checked.
	DefaultSelected *bool

	// RunSafe marks a target that may be deleted even while the owning
	// agent process is running — reserved for genuinely safe temp dirs.
	RunSafe bool
}

// AgentComponent groups the cleanable data of one kind under one agent
// (e.g. codex.sessions, codex.plugins). It is the unit the UI's per-agent
// view expands.
type AgentComponent struct {
	ID      string // unique within the agent, e.g. "sessions"
	Label   string // display name, e.g. "会话记录"
	Kind    Kind
	Targets []Target
}

// DesktopAppSpec locates an agent's desktop-app form, which often keeps its
// own cache separate from the CLI form.
type DesktopAppSpec struct {
	MacApp      string // e.g. "ChatGPT.app"
	MacBundleID string // e.g. "com.openai.codex"
	WinLocalApp string // e.g. `Programs\MyAgent`
	WinMSIX     string // e.g. "OpenAI.Codex_"
}

// Agent describes one AI agent in both its CLI and desktop forms. This is
// magpie's Agent concept re-purposed: instead of "the config file magpie
// edits", it is "the cache dirs SenseScrub cleans".
type Agent struct {
	ID      string
	Name    string
	Icon    string // emoji or single glyph
	Color   string // hex, used by the UI
	Aliases []string

	Home string // dot-folder, e.g. "~/.claude"
	Bin  string // executable name on PATH, used for detection

	Desktop DesktopAppSpec

	// RunningProcessPrefixes are process-name prefixes used to detect a
	// running instance (which locks its non-run-safe targets).
	RunningProcessPrefixes []string

	Components []AgentComponent

	// Protected are paths (relative to Home) that are force-protected no
	// matter what any target says.
	Protected []string
}

// TargetKey uniquely identifies a cleanable target across the whole system.
//
// This is a HARD requirement (a cx-clear lesson): target IDs are only unique
// within a component, so using a bare target ID would let different agents'
// same-named targets cross-select and cross-delete. Always key by the pair.
type TargetKey struct {
	AgentID     string
	ComponentID string
	TargetID    string
}

func (k TargetKey) String() string {
	return k.AgentID + "." + k.ComponentID + "." + k.TargetID
}

// Candidate is one scanned, tagged cleanable unit — the thing the UI lists
// and the user checks. It is the join of an Agent + Component + Target plus
// everything the scanner and tagger learned about it on disk.
type Candidate struct {
	Key          TargetKey
	AgentName    string
	AgentColor   string
	Kind         Kind
	ComponentID  string
	TargetID     string
	ResolvedPath string // absolute path on disk
	DisplayPath  string // "~/.codex/computer-use/" style for the UI

	Risk  Risk
	Size  int64
	Files int

	ModTime   time.Time
	AgeBucket AgeBucket

	Selected bool // initial checkbox state

	Description string // human consequence text

	// Locked reports a structurally non-selectable candidate (protected,
	// unknown, or behind a running-process guard). The UI renders it
	// disabled; the executor refuses it outright.
	Locked bool
	// LockReason explains why, for the UI tooltip.
	LockReason string

	// RunSafe marks a target deletable even while its agent runs (genuinely
	// safe temp dirs only). The policy layer reads this to decide whether a
	// running-process lock applies.
	RunSafe bool
}

// FileIdentity is the on-disk identity of one path, captured when a plan is
// frozen and re-verified immediately before deletion (cx-clear's two-phase
// delete). It defends against TOCTOU races: if a file was created, replaced, or
// moved between scan and clean, the identity will not match and the executor
// aborts that target rather than deleting the wrong bytes.
//
// On Unix, Dev+Inode come from os.Stat's Sys() (*syscall.Stat_t). On Windows,
// Inode is the file index and Dev the volume serial where available; when the
// platform cannot supply a stable identity, IsZero() reports that and the
// executor falls back to path+size+mtime+ctime matching only.
type FileIdentity struct {
	Dev      uint64
	Inode    uint64
	Size     int64
	ModTime  time.Time
	CTime    time.Time
	HasInode bool // true when Dev/Inode are meaningful on this platform
}

// IsZero reports whether no meaningful identity was captured. The executor
// treats a zero identity as "verify by path+size+mtime only" and is more
// conservative (aborts on any size or mtime drift).
func (f FileIdentity) IsZero() bool { return !f.HasInode }

// AgeBucket buckets a candidate by recency so the UI can offer
// "clean everything older than N days" with a live size estimate.
type AgeBucket int

const (
	AgeToday AgeBucket = iota
	AgeWeek
	AgeMonth
	AgeQuarter
	AgeOlder
)

// BucketFor returns the AgeBucket for a given age.
func BucketFor(age time.Duration) AgeBucket {
	d := age / (24 * time.Hour)
	switch {
	case d < 1:
		return AgeToday
	case d < 7:
		return AgeWeek
	case d < 30:
		return AgeMonth
	case d < 90:
		return AgeQuarter
	default:
		return AgeOlder
	}
}

// Tag is one entry in the multi-dimensional label system. Tags are
// orthogonal so the UI can filter by any combination (agent x kind x risk x
// age x reuse x provenance x form).
type Tag struct {
	Dimension string // "agent" | "kind" | "risk" | "age" | "reuse" | "provenance" | "form"
	Value     string
}

// PathSnapshot freezes one path that a plan intends to delete, together with
// the identity captured at freeze time. The executor re-verifies identity
// before touching anything (two-phase delete, cx-clear's TOCTOU defense).
type PathSnapshot struct {
	Path     string
	Kind     TargetKind // directory / contents / file / glob / stale_versions
	Identity FileIdentity
	Size     int64
	Files    int
}

// CleanupPlan is a frozen, self-contained description of exactly what will be
// deleted. It is produced once by the planner, reviewed by the user, and is
// the ONLY thing the executor will act on. It carries no references to live
// scanner state, so every invocation is independent.
type CleanupPlan struct {
	CreatedAt time.Time
	// Mode is the deletion strategy (trash by default; harddelete opt-in).
	Mode string
	// Entries are the frozen snapshots to delete, in dependency-safe order
	// (contents before the directory that holds them, etc.).
	Entries []PathSnapshot
	// TotalSize and TotalFiles are rollups over Entries for reporting.
	TotalSize  int64
	TotalFiles int
}

// CleanupRecord is the persisted history entry for one completed cleanup. It
// records where each item went so undo can restore it, and the window during
// which undo is possible.
type CleanupRecord struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Mode      string    `json:"mode"`
	TrashName string    `json:"trash_backend"`
	// Reclaimed is the total bytes moved (sum over successfully moved items).
	Reclaimed int64 `json:"reclaimed"`
	// MovedCount / FailedCount report how many entries moved vs errored.
	MovedCount  int `json:"moved"`
	FailedCount int `json:"failed"`
	// Items map original path -> trash destination (for undo).
	Items []CleanupItem `json:"items"`
	// ReversibleUntil is when the trash retention expires (best-effort; the
	// OS may purge earlier).
	ReversibleUntil time.Time `json:"reversible_until"`
}

// CleanupItem is one moved path within a CleanupRecord.
type CleanupItem struct {
	Original string `json:"original"`
	Trashed  string `json:"trashed"`
	Size     int64  `json:"size"`
}
