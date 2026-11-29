/**
 * Shared types mirroring internal/domain (Go). This file is the SINGLE
 * contract between the Wails backend and the React frontend. When a Go domain
 * type changes, change it here too — the JSON serialization must stay aligned.
 *
 * Kept dependency-free so it can be unit-tested and reused by the CLI's JSON
 * consumers if needed.
 */

/** Six-tier risk plus unknown. Mirrors domain.Risk. */
export type Risk =
  | "protected"
  | "sensitive"
  | "regret"
  | "confirm"
  | "safe"
  | "unknown"
  | "measure_only";

/** What a piece of data IS. Mirrors domain.Kind. */
export type Kind =
  | "session"
  | "plugin"
  | "skill"
  | "mcp"
  | "codegraph"
  | "depcache"
  | "log"
  | "temp"
  | "model"
  | "config"
  | "credential"
  | "other";

/** Recency bucket. Mirrors domain.AgeBucket. */
export type AgeBucket = "today" | "week" | "month" | "quarter" | "older";

/** Uniquely identifies a cleanable target. Mirrors domain.TargetKey. */
export interface TargetKey {
  agentId: string;
  componentId: string;
  targetId: string;
}

/** One scanned, tagged, safety-classified cleanable unit. */
export interface Candidate {
  key: TargetKey;
  agentName: string;
  agentColor: string;
  kind: Kind;
  componentId: string;
  targetId: string;
  resolvedPath: string;
  displayPath: string;
  risk: Risk;
  size: number;
  /** Bytes of `size` that are hardlinked elsewhere in the tree and won't be freed on delete. */
  sharedSize: number;
  files: number;
  modTime: string;
  ageBucket: AgeBucket;
  selected: boolean;
  locked: boolean;
  lockReason: string;
  description: string;
  /** Target opted into cleaning while its agent runs (safe temp only). */
  runSafe: boolean;
  /** Strategy B: copyable official cleanup command for measure-only targets. Never executed by the host. */
  officialCommand: string;
}

/** An installed AI agent, as the sidebar and per-agent view render it. */
export interface AgentInfo {
  id: string;
  name: string;
  color: string;
  home: string;
  bin: string;
  detected: boolean;
  running: boolean;
  components: ComponentInfo[];
}

export interface ComponentInfo {
  id: string;
  label: string;
  kind: Kind;
  targets: TargetInfo[];
}

export interface TargetInfo {
  id: string;
  relPath: string;
  risk: Risk;
  description: string;
}

/** Scan result envelope. Mirrors scan.Result. */
export interface ScanResult {
  generatedAt: string;
  totals: Totals;
  candidates: Candidate[];
  errors: string[];
}

export interface Totals {
  candidates: number;
  totalSize: number;
  selectedSize: number;
  guardedSize: number;
  locked: number;
  readErrors: number;
}

/**
 * Policy verdict effect. Mirrors policy.Effect. The frontend never decides
 * permissions itself — it renders what the backend's policy layer returned.
 */
export type Effect = "allow" | "skip" | "needs-confirm";

export interface Decision {
  effect: Effect;
  reason: string;
}

/**
 * Capabilities the host has granted. The frontend can check these to decide
 * whether to show a "grant Full Disk Access" banner, but it NEVER grants or
 * assumes them — the backend policy layer is authoritative.
 */
export type Capability =
  | "read.home"
  | "trash.move"
  | "trash.harddelete"
  | "proc.list"
  | "guard.autostart"
  | "ui.notify";

export interface GrantedCapabilities {
  caps: Record<Capability, boolean>;
}

/** The organism's mood — a pure function of reclaimable ratio + selection. */
export type Mood =
  | "pristine"
  | "content"
  | "uneasy"
  | "grimy"
  | "critical";

/** User personalization preferences (DESIGN.md §Part I). */
export interface Preferences {
  theme: "dawn" | "dusk" | "midnight";
  accent: "coral" | "ocean" | "forest" | "violet" | "sakura";
  voice: "playful" | "professional" | "minimal";
  organism: { enabled: boolean; reducedMotion: "auto" | "on" | "off" };
  defaultSelection: "safe" | "safe+confirm" | "none";
  deleteMode: "trash" | "harddelete";
  trashRetentionDays: number;
}

/** Risk → badge metadata used by every risk-bearing component. */
export const RISK_META: Record<
  Risk,
  { label: string; emoji: string; cls: string; selectable: boolean; selected: boolean }
> = {
  protected: { label: "保护", emoji: "⛔", cls: "r-prot", selectable: false, selected: false },
  sensitive: { label: "敏感", emoji: "🔴", cls: "r-sens", selectable: true, selected: false },
  regret: { label: "可再生", emoji: "🟡", cls: "r-reg", selectable: true, selected: false },
  confirm: { label: "待确认", emoji: "🟠", cls: "r-conf", selectable: true, selected: false },
  safe: { label: "安全", emoji: "🟢", cls: "r-safe", selectable: true, selected: true },
  unknown: { label: "未识别", emoji: "⚪", cls: "r-unk", selectable: false, selected: false },
  measure_only: { label: "只测量", emoji: "📏", cls: "r-meas", selectable: false, selected: false },
};
