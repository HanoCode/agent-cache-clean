/**
 * store.ts — pure state logic for selection, totals, and mood derivation.
 *
 * Kept free of React so it is unit-testable with plain assertions. The mood
 * derivation is the SINGLE source of truth the Organism and the copy both
 * read, guaranteeing the organism's feeling always matches the data.
 */
import type { Candidate, Mood, Risk } from "@/types";

/** Bytes for one candidate's human size string. */
export function humanSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

/** Recompute selection from risk defaults (DESIGN.md §智能预选). */
export function defaultSelection(c: Candidate): boolean {
  if (c.locked) return false;
  // Backend already encodes the rule; trust it but guard defensively.
  return c.risk === "safe" && !c.locked;
}

/** Sum of selected candidate sizes. */
export function selectedSize(cands: Candidate[], selected: Set<string>): number {
  let total = 0;
  for (const c of cands) {
    if (selected.has(keyOf(c))) total += c.size;
  }
  return total;
}

/** Stable key for a candidate (mirrors domain.TargetKey.String). */
export function keyOf(c: Candidate): string {
  return `${c.key.agentId}.${c.key.componentId}.${c.key.targetId}`;
}

/** Count of selected items. */
export function selectedCount(cands: Candidate[], selected: Set<string>): number {
  return cands.filter((c) => selected.has(keyOf(c))).length;
}

/** Breakdown of the selection by risk tier, for the action bar. */
export interface SelectionBreakdown {
  safe: number;
  cautious: number; // regret + sensitive
  confirm: number; // confirm tier
  locked: number; // locked rows visible but unselectable
}

export function breakdown(
  cands: Candidate[],
  selected: Set<string>,
): SelectionBreakdown {
  const b: SelectionBreakdown = { safe: 0, cautious: 0, confirm: 0, locked: 0 };
  for (const c of cands) {
    if (c.locked) b.locked++;
    else if (selected.has(keyOf(c))) {
      if (c.risk === "safe") b.safe++;
      else if (c.risk === "regret" || c.risk === "sensitive") b.cautious++;
      else if (c.risk === "confirm") b.confirm++;
    }
  }
  return b;
}

/**
 * Derive the organism's mood from the reclaimable ratio and the CURRENT
 * selection's risk pressure (DESIGN.md §mood).
 *
 * This is the safety-relevant piece: selecting irreversible (sensitive) items
 * makes the organism uneasy REGARDLESS of how much junk there is — the feeling
 * is a function of consequence, not just volume.
 */
export function deriveMood(
  cands: Candidate[],
  selected: Set<string>,
): Mood {
  // Selection pressure first: any irreversible item in the selection wins.
  for (const c of cands) {
    if (!selected.has(keyOf(c))) continue;
    if (c.risk === "sensitive") return "uneasy";
  }

  // Otherwise mood tracks how much is reclaimable overall.
  const total = cands.reduce((s, c) => s + c.size, 0) || 1;
  const reclaimable = cands
    .filter((c) => !c.locked)
    .reduce((s, c) => s + c.size, 0);
  const ratio = reclaimable / total;

  if (ratio > 0.8) return "critical";
  if (ratio > 0.6) return "grimy";
  if (ratio > 0.3) return "content";
  return "pristine";
}

/** Health % = 1 - reclaimable/total, clamped to 0..100. */
export function healthPercent(cands: Candidate[]): number {
  const total = cands.reduce((s, c) => s + c.size, 0);
  if (total === 0) return 100;
  const reclaimable = cands
    .filter((c) => !c.locked)
    .reduce((s, c) => s + c.size, 0);
  return Math.round((1 - reclaimable / total) * 100);
}

/** Group candidates by risk tier, preserving insertion order within groups. */
export function groupByRisk(cands: Candidate[]): Map<Risk, Candidate[]> {
  const groups = new Map<Risk, Candidate[]>();
  for (const c of cands) {
    const list = groups.get(c.risk) ?? [];
    list.push(c);
    groups.set(c.risk, list);
  }
  return groups;
}

/** One agent's rollup, for the per-agent grid view (`.acard`). */
export interface AgentRollup {
  id: string;
  name: string;
  color: string;
  running: boolean;
  home: string;
  /** Total size of everything this agent left behind. */
  total: number;
  /** Size of the reclaimable (non-locked) share. */
  reclaimable: number;
  /** Distinct risk tiers present, biggest first — drives the stackbar. */
  byRisk: { risk: Risk; size: number; count: number }[];
  componentCount: number;
}

/**
 * Roll candidates up per agent. Pure and order-stable: agents appear in first-
 * seen order, and each agent's byRisk is sorted by size descending so the
 * stackbar's largest segment leads. A candidate whose lockReason mentions the
 * running-process guard marks that agent as running.
 */
export function rollupByAgent(cands: Candidate[]): AgentRollup[] {
  const order: string[] = [];
  const map = new Map<string, AgentRollup>();
  for (const c of cands) {
    let r = map.get(c.key.agentId);
    if (!r) {
      r = {
        id: c.key.agentId,
        name: c.agentName,
        color: c.agentColor,
        running: false,
        home: "",
        total: 0,
        reclaimable: 0,
        byRisk: [],
        componentCount: 0,
      };
      map.set(c.key.agentId, r);
      order.push(c.key.agentId);
    }
    r.total += c.size;
    if (!c.locked) r.reclaimable += c.size;
    if (c.locked && c.lockReason.includes("正在运行")) r.running = true;
    const g = r.byRisk.find((x) => x.risk === c.risk);
    if (g) {
      g.size += c.size;
      g.count += 1;
    } else {
      r.byRisk.push({ risk: c.risk, size: c.size, count: 1 });
    }
    r.componentCount += 1;
  }
  for (const r of map.values()) {
    r.byRisk.sort((a, b) => b.size - a.size);
  }
  return order.map((id) => map.get(id)!);
}
