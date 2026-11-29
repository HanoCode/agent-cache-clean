/**
 * App.tsx — SenseScrub Wails GUI.
 *
 * Visual layer is built from HeroUI v3 components. All disk mutations still go
 * through the backend Clean binding; scan/plan/history/storage are read-only.
 */
import { useCallback, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { Events } from "@wailsio/runtime";
import {
  Button,
  Card,
  Checkbox,
  Chip,
  Input,
  ListBox,
  Modal,
  Select,
  Switch,
  Table,
  Tabs,
  Toast,
  toast,
} from "@heroui/react";
import {
  Clean,
  History,
  Scan,
  Storage,
} from "@/bindings/github.com/HanoCode/agent-cache-clean/senseservice";
import { humanSize, keyOf, rollupByAgent, selectedCount, selectedSize } from "@/store";
import type { AgentRollup } from "@/store";
import { RISK_META } from "@/types";
import type { Candidate, Risk } from "@/types";
import {
  LucianAgentMeter,
  LucianDonut,
  LucianFlow,
  LucianMeter,
  LucianTreemap,
  LucianUptime,
} from "@/design/lucian";
import type { LucianTreeNode } from "@/design/lucian";

type View = "overview" | "review" | "agents" | "history" | "storage";
type RiskFilter = "all" | Risk;
type GroupBy = "risk" | "agent" | "none";
type SettingsPanel = "clean" | "interaction" | "capability" | "about";

type CleanResult = {
  dryRun: boolean;
  note: string;
  wouldMove?: number;
  totalSize?: number;
  moved?: number;
  failed?: number;
  reclaimed?: number;
  recordId?: string;
  trash?: string;
  paths?: string[] | null;
  skipped?: { path: string; reason: string }[] | null;
};

type HistoryRecord = {
  id: string;
  at: string;
  moved: number;
  failed: number;
  reclaimed: number;
  reversible: boolean;
  reversibleUntil: string;
};

type StorageNode = {
  id: string;
  name: string;
  path: string;
  size: number;
  fileCount: number;
  children: StorageNode[] | null;
  agent: string;
  kind: string;
  risk: string;
  locked: boolean;
};

type Prefs = {
  defaultSelection: "safe" | "safe+confirm" | "none";
  deleteMode: "trash" | "harddelete";
  retention: "7" | "30" | "90";
  autoScan: boolean;
  compact: boolean;
  dangerConfirm: boolean;
};

const DEFAULT_PREFS: Prefs = {
  defaultSelection: "safe",
  deleteMode: "trash",
  retention: "30",
  autoScan: true,
  compact: false,
  dangerConfirm: true,
};

const RISK_ORDER: Risk[] = ["sensitive", "confirm", "regret", "safe", "protected", "measure_only", "unknown"];

const RISK_CHIP_COLOR: Record<Risk, "danger" | "warning" | "success" | "default"> = {
  sensitive: "danger",
  confirm: "warning",
  regret: "warning",
  safe: "success",
  protected: "default",
  measure_only: "default",
  unknown: "default",
};

const RISK_BAR_COLOR: Record<Risk, string> = {
  sensitive: "var(--danger)",
  confirm: "var(--warning)",
  regret: "color-mix(in oklch, var(--warning) 65%, var(--accent))",
  safe: "var(--success)",
  protected: "var(--muted)",
  measure_only: "var(--muted)",
  unknown: "var(--muted)",
};


function Svg({ children, size = 16 }: { children: ReactNode; size?: number }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {children}
    </svg>
  );
}

function PanelIcon({ dir }: { dir: "left" | "right" }) {
  return (
    <Svg>
      <rect x="3.5" y="5" width="17" height="14" rx="2" />
      <path d="M9.5 5v14" />
      {dir === "left" ? <path d="m7.6 10.2-2 1.8 2 1.8" /> : <path d="m6.4 10.2 2 1.8-2 1.8" />}
    </Svg>
  );
}

function MoonIcon() {
  return <Svg><path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5Z" /></Svg>;
}

function SunIcon() {
  return (
    <Svg>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2M12 20v2M2 12h2M20 12h2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M19.1 4.9l-1.4 1.4M6.3 17.7l-1.4 1.4" />
    </Svg>
  );
}

const ICONS = {
  overview: <Svg><rect x="3" y="3" width="7" height="7" rx="1.5" /><rect x="14" y="3" width="7" height="7" rx="1.5" /><rect x="3" y="14" width="7" height="7" rx="1.5" /><rect x="14" y="14" width="7" height="7" rx="1.5" /></Svg>,
  review: <Svg><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01" /></Svg>,
  agents: <Svg><rect x="4" y="7" width="16" height="12" rx="3" /><circle cx="9" cy="13" r="1.4" /><circle cx="15" cy="13" r="1.4" /><path d="M12 7V4" /></Svg>,
  history: <Svg><path d="M3 12a9 9 0 1 0 3-6.7L3 8" /><path d="M3 3v5h5M12 7v5l3 2" /></Svg>,
  storage: <Svg><rect x="3" y="4" width="18" height="6" rx="2" /><rect x="3" y="14" width="18" height="6" rx="2" /><path d="M7 7h.01M7 17h.01" /></Svg>,
  settings: <Svg><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1-2.8 2.8-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.6v.2h-4V21a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1L4.2 17l.1-.1a1.7 1.7 0 0 0 .3-1.9A1.7 1.7 0 0 0 3 14H2.8v-4H3a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9L4.2 7 7 4.2l.1.1a1.7 1.7 0 0 0 1.9.3A1.7 1.7 0 0 0 10 3V2.8h4V3a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1L19.8 7l-.1.1a1.7 1.7 0 0 0-.3 1.9 1.7 1.7 0 0 0 1.6 1h.2v4H21a1.7 1.7 0 0 0-1.6 1Z" /></Svg>,
  search: <Svg><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></Svg>,
  refresh: <Svg><path d="M3 12a9 9 0 1 0 3-6.7L3 8" /><path d="M3 3v5h5" /></Svg>,
  close: <Svg><path d="M18 6 6 18M6 6l12 12" /></Svg>,
  shield: <Svg><path d="M12 3 5 6v5c0 4.5 3 7.5 7 10 4-2.5 7-5.5 7-10V6l-7-3Z" /><path d="m9 12 2 2 4-4" /></Svg>,
  sliders: <Svg><path d="M4 7h9M17 7h3M4 17h3M11 17h9" /><circle cx="15" cy="7" r="2" /><circle cx="9" cy="17" r="2" /></Svg>,
  pointer: <Svg><path d="m5 3 6 17 2.5-6.5L20 11 5 3Z" /></Svg>,
  info: <Svg><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></Svg>,
};

function shortName(name: string): string {
  const parts = name.replace(/[^\p{L}\p{N} ]/gu, "").trim().split(/\s+/);
  if (!parts[0]) return "?";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[1][0]).toUpperCase();
}

function basename(path: string): string {
  return path.split(/[\\/]/).filter(Boolean).pop() ?? path;
}

function fmtTime(iso: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return isNaN(d.getTime())
    ? iso
    : d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

function ageText(iso: string): string {
  const t = new Date(iso).getTime();
  if (!t || isNaN(t)) return "—";
  const days = Math.floor((Date.now() - t) / 86_400_000);
  if (days <= 0) return "今天";
  if (days < 30) return `${days} 天前`;
  if (days < 365) return `${Math.floor(days / 30)} 个月前`;
  return `${Math.floor(days / 365)} 年前`;
}

function scanAge(iso: string | undefined): string {
  if (!iso) return "扫描于 刚刚";
  const t = new Date(iso).getTime();
  if (!t || isNaN(t)) return "扫描于 刚刚";
  const mins = Math.max(0, Math.floor((Date.now() - t) / 60_000));
  if (mins < 1) return "扫描于 刚刚";
  if (mins < 60) return `扫描于 ${mins} 分钟前`;
  return `扫描于 ${Math.floor(mins / 60)} 小时前`;
}

function canSelect(c: Candidate): boolean {
  return !c.locked && (RISK_META[c.risk]?.selectable ?? false);
}

/** UI collection key; backend selection still uses keyOf(c). */
function rowKey(c: Candidate): string {
  return `${keyOf(c)}|${c.resolvedPath || c.displayPath}`;
}

/** Accept both the generated binding shape and the old scan.json fixture. */
function normalizeCandidate(raw: any): Candidate {
  const agentId = raw.key?.agentId ?? raw.agentId ?? raw.agent ?? "unknown";
  const componentId = raw.key?.componentId ?? raw.componentId ?? raw.component ?? "";
  const targetId = raw.key?.targetId ?? raw.targetId ?? raw.target ?? "";
  return {
    key: { agentId, componentId, targetId },
    agentName: raw.agentName ?? raw.agent ?? "未知代理",
    agentColor: raw.agentColor ?? "#6b7280",
    kind: raw.kind ?? "other",
    componentId,
    targetId,
    resolvedPath: raw.resolvedPath ?? raw.path ?? "",
    displayPath: raw.displayPath ?? raw.path ?? "",
    risk: raw.risk ?? "unknown",
    size: Number(raw.size) || 0,
    sharedSize: Number(raw.sharedSize) || 0,
    files: Number(raw.files) || 0,
    modTime: raw.modTime ?? "",
    ageBucket: raw.ageBucket ?? "older",
    selected: Boolean(raw.selected),
    locked: Boolean(raw.locked),
    lockReason: raw.lockReason ?? "",
    description: raw.description ?? "",
    runSafe: Boolean(raw.runSafe),
    officialCommand: typeof raw.officialCommand === "string" ? raw.officialCommand : "",
  };
}

async function loadScan(): Promise<{ candidates: Candidate[]; generatedAt?: string }> {
  try {
    const res = await Scan();
    return {
      candidates: (res.candidates ?? []).map(normalizeCandidate),
      generatedAt: res.generatedAt,
    };
  } catch (err) {
    if (!import.meta.env.DEV) throw err;
  }
  try {
    const r = await fetch("/scan.json", { cache: "no-store" });
    if (!r.ok) return { candidates: [] };
    const data = await r.json();
    return {
      candidates: (data.candidates ?? []).map(normalizeCandidate),
      generatedAt: data.generatedAt,
    };
  } catch {
    return { candidates: [] };
  }
}

function IconButton({
  icon,
  label,
  onPress,
  className,
}: {
  icon: ReactNode;
  label: string;
  onPress: () => void;
  className?: string;
}) {
  return (
    <Button
      isIconOnly
      size="sm"
      variant="ghost"
      aria-label={label}
      onPress={onPress}
      className={className}
    >
      {icon}
    </Button>
  );
}

function RiskChip({ risk }: { risk: Risk }) {
  return (
    <Chip size="sm" variant="soft" color={RISK_CHIP_COLOR[risk] ?? "default"}>
      <span className="size-1.5 rounded-full bg-current" />
      {RISK_META[risk]?.label ?? risk}
    </Chip>
  );
}

function HeroCheckbox({
  on,
  disabled,
  onChange,
  label,
}: {
  on: boolean;
  disabled?: boolean;
  onChange: (value: boolean) => void;
  label: string;
}) {
  return (
    <Checkbox
      isSelected={on}
      isDisabled={disabled}
      onChange={onChange}
      aria-label={label}
      className="shrink-0"
    >
      <Checkbox.Content>
        <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
      </Checkbox.Content>
    </Checkbox>
  );
}

function HeroSwitch({
  on,
  onChange,
  label,
}: {
  on: boolean;
  onChange: (value: boolean) => void;
  label: string;
}) {
  return (
    <Switch isSelected={on} onChange={onChange} aria-label={label}>
      <Switch.Control><Switch.Thumb /></Switch.Control>
    </Switch>
  );
}

function Segmented({
  value,
  options,
  onChange,
}: {
  value: string;
  options: { label: string; value: string; short?: string }[];
  onChange: (value: string) => void;
}) {
  return (
    <div className="inline-flex max-w-full flex-nowrap gap-1 overflow-x-auto rounded-lg bg-default p-0.5">
      {options.map((o) => (
        <Button
          key={o.value}
          size="sm"
          variant={value === o.value ? "secondary" : "ghost"}
          className="h-7 shrink-0 px-2 text-[11px]"
          onPress={() => onChange(o.value)}
        >
          {o.short && <span className="sm:hidden">{o.short}</span>}
          <span className={o.short ? "hidden sm:inline" : ""}>{o.label}</span>
        </Button>
      ))}
    </div>
  );
}

function PageHead({ title, subtitle, actions }: { title: string; subtitle: string; actions?: ReactNode }) {
  return (
    <div className="mb-4 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        <h1 className="m-0 text-xl font-semibold tracking-tight">{title}</h1>
        <p className="mb-0 mt-1 text-sm text-muted">{subtitle}</p>
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}

function StatCard({ label, value, hint }: { label: string; value: string | number; hint: string }) {
  return (
    <Card>
      <Card.Content className="p-4">
        <div className="text-xs text-muted">{label}</div>
        <div className="mt-2 font-mono text-2xl font-semibold tracking-tight">{value}</div>
        <div className="mt-1 text-xs text-muted">{hint}</div>
      </Card.Content>
    </Card>
  );
}

function EmptyState({ title, hint, action }: { title: string; hint?: string; action?: ReactNode }) {
  return (
    <Card variant="secondary">
      <Card.Content className="flex flex-col items-center gap-2 px-6 py-12 text-center">
        <p className="m-0 font-medium">{title}</p>
        {hint && <p className="m-0 text-sm text-muted">{hint}</p>}
        {action}
      </Card.Content>
    </Card>
  );
}

function Overview({
  candidates,
  rollups,
  selectedBytes,
  count,
  history,
  onRescan,
  onReview,
  onAgent,
}: {
  candidates: Candidate[];
  rollups: AgentRollup[];
  selectedBytes: number;
  count: number;
  history: HistoryRecord[] | null;
  onRescan: () => void;
  onReview: () => void;
  onAgent: (id: string) => void;
}) {
  const total = candidates.reduce((s, c) => s + c.size, 0) || 1;
  const reclaimable = candidates.filter((c) => !c.locked).reduce((s, c) => s + c.size, 0);
  const locked = candidates.filter((c) => c.locked);
  const lockedSize = locked.reduce((s, c) => s + c.size, 0);
  const dist = RISK_ORDER.map((risk) => ({
    risk,
    size: candidates.filter((c) => c.risk === risk).reduce((s, c) => s + c.size, 0),
  }));
  const recent = (history ?? []).slice(0, 4);

  return (
    <div className="mx-auto w-full max-w-[1240px] p-4 pb-8 md:p-6">
      <PageHead
        title="概览"
        subtitle={`当前扫描 · ${rollups.length} 个代理 · ${candidates.length} 个缓存项`}
        actions={<Button size="sm" variant="secondary" onPress={onRescan}>{ICONS.refresh}重新扫描</Button>}
      />

      <Card>
        <Card.Content className="grid gap-6 p-6 md:grid-cols-[minmax(0,1fr)_280px]">
          <div className="min-w-0">
            <div className="text-xs font-semibold uppercase tracking-wider text-muted">可回收空间</div>
            <div className="mt-3 text-5xl font-semibold leading-none tracking-tight">{humanSize(reclaimable)}</div>
            <div className="mt-3 text-sm text-muted">
              来自 <b className="text-foreground">{candidates.length}</b> 个缓存项 · 其中 <b className="text-foreground">{count}</b> 项已选中
            </div>
            <div className="mt-5">
              <LucianMeter
                title="按风险分级"
                segments={dist.filter((d) => d.size > 0).map((d) => ({
                  label: RISK_META[d.risk].label,
                  value: d.size,
                  color: RISK_BAR_COLOR[d.risk],
                }))}
              />
            </div>
          </div>
          <div className="grid content-center gap-4 border-t border-border pt-5 md:border-l md:border-t-0 md:pl-7 md:pt-0">
            {[
              ["已选中待清理", humanSize(selectedBytes), selectedBytes / total, "var(--accent)"],
              ["受保护与锁定", humanSize(lockedSize), lockedSize / total, "var(--muted)"],
              ["锁定项", String(locked.length), locked.length / Math.max(1, candidates.length), "var(--warning)"],
            ].map(([label, value, ratio, color]) => (
              <div key={label} className="grid gap-2">
                <div className="flex justify-between text-sm">
                  <span className="text-muted">{label}</span>
                  <b className="font-mono font-medium">{value}</b>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-default">
                  <div className="h-full rounded-full" style={{ width: `${Math.min(100, Number(ratio) * 100)}%`, background: String(color) }} />
                </div>
              </div>
            ))}
          </div>
        </Card.Content>
      </Card>

      <div className="mt-4 grid gap-3 md:grid-cols-3">
        <StatCard label="本次可释放" value={humanSize(selectedBytes)} hint="按当前选择" />
        <StatCard label="扫描项目" value={candidates.length} hint="只读扫描结果" />
        <StatCard label="锁定项" value={locked.length} hint="凭据与运行中数据" />
      </div>

      <div className="mt-4 grid gap-4 lg:grid-cols-[1.35fr_1fr]">
        <Card>
          <Card.Header className="pb-0"><Card.Title className="text-xs uppercase tracking-wider text-muted">按代理分布</Card.Title></Card.Header>
          <Card.Content className="pt-2">
            {rollups.length === 0 ? (
              <div className="text-sm text-muted">暂无代理数据</div>
            ) : (
              <LucianDonut
                data={rollups.map((r) => ({ label: r.name, value: r.total, color: r.color }))}
                onSelect={(i) => rollups[i] && onAgent(rollups[i].id)}
              />
            )}
            <Button size="sm" variant="ghost" className="mt-2" onPress={() => rollups[0] && onAgent(rollups[0].id)}>查看代理详情 →</Button>
          </Card.Content>
        </Card>

        <Card>
          <Card.Header className="pb-0"><Card.Title className="text-xs uppercase tracking-wider text-muted">最近活动</Card.Title></Card.Header>
          <Card.Content className="pt-3">
            {history === null ? (
              <div className="text-sm text-muted">正在读取清理记录…</div>
            ) : recent.length === 0 ? (
              <div className="text-sm text-muted">还没有清理记录。</div>
            ) : (
              recent.map((h) => (
                <div key={h.id} className="flex gap-3 border-b border-border py-2.5 text-sm last:border-b-0">
                  <time className="w-14 shrink-0 font-mono text-xs text-muted">{fmtTime(h.at)}</time>
                  <span className="flex-1 text-muted">{h.moved} 项{h.failed ? ` · ${h.failed} 失败` : ""}</span>
                  <span className="font-mono">{humanSize(h.reclaimed)}</span>
                </div>
              ))
            )}
            <Button size="sm" variant="ghost" className="mt-3" onPress={onReview}>查看缓存明细 →</Button>
          </Card.Content>
        </Card>
      </div>
    </div>
  );
}

function Review({
  candidates,
  selected,
  query,
  setQuery,
  risk,
  setRisk,
  groupBy,
  setGroupBy,
  agentOnly,
  clearAgent,
  detailId,
  setDetailId,
  onToggle,
}: {
  candidates: Candidate[];
  selected: Set<string>;
  query: string;
  setQuery: (v: string) => void;
  risk: RiskFilter;
  setRisk: (v: RiskFilter) => void;
  groupBy: GroupBy;
  setGroupBy: (v: GroupBy) => void;
  agentOnly: string | null;
  clearAgent: () => void;
  detailId: string | null;
  setDetailId: (v: string | null) => void;
  onToggle: (key: string) => void;
}) {
  const counts = useMemo(() => {
    const m = new Map<RiskFilter, number>([["all", candidates.length]]);
    for (const c of candidates) m.set(c.risk, (m.get(c.risk) ?? 0) + 1);
    return m;
  }, [candidates]);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return candidates.filter((c) => {
      if (agentOnly && c.key.agentId !== agentOnly) return false;
      if (risk !== "all" && c.risk !== risk) return false;
      if (!q) return true;
      return `${c.displayPath} ${c.agentName} ${c.description} ${c.componentId}`.toLowerCase().includes(q);
    });
  }, [candidates, query, risk, agentOnly]);

  const groups = useMemo(() => {
    if (groupBy === "none") return [{ label: "", items: rows }];
    const m = new Map<string, Candidate[]>();
    for (const c of rows) {
      const key = groupBy === "risk" ? c.risk : c.agentName;
      m.set(key, [...(m.get(key) ?? []), c]);
    }
    const order = groupBy === "risk" ? RISK_ORDER : [...m.keys()].sort();
    return order
      .filter((k) => m.has(k))
      .map((k) => ({
        label: groupBy === "risk" ? RISK_META[k as Risk]?.label ?? k : k,
        items: m.get(k)!,
      }));
  }, [rows, groupBy]);

  const detail = candidates.find((c) => rowKey(c) === detailId) ?? null;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="px-6 pb-3 pt-5 md:px-8">
        <PageHead title="缓存明细" subtitle={`${candidates.length} 项 · 按安全分级 · 保护项锁定 · 默认移入废纸篓`} />
      </div>

      <div className="flex flex-wrap items-center gap-2 px-6 pb-3 md:px-8">
        <div className="relative min-w-52 flex-1 md:max-w-72">
          <span className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted">{ICONS.search}</span>
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="筛选名称或路径…"
            aria-label="筛选缓存项"
            className="h-9 pl-9"
            variant="secondary"
          />
        </div>
        <div className="flex flex-wrap gap-1.5">
          <Button size="sm" variant={risk === "all" ? "secondary" : "ghost"} onPress={() => setRisk("all")}>全部 {counts.get("all") ?? 0}</Button>
          {RISK_ORDER.map((r) => (
            <Button key={r} size="sm" variant={risk === r ? "secondary" : "ghost"} onPress={() => setRisk(r)}>
              {RISK_META[r].label} {counts.get(r) ?? 0}
            </Button>
          ))}
          {agentOnly && <Button size="sm" variant="secondary" onPress={clearAgent}>代理: {agentOnly} ×</Button>}
        </div>
        <div className="ml-auto">
          <Select
            className="w-40"
            variant="secondary"
            aria-label="分组方式"
            selectedKey={groupBy}
            onChange={(key) => setGroupBy(key as GroupBy)}
          >
            <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
            <Select.Popover>
              <ListBox>
                <ListBox.Item id="risk" textValue="按风险分组">按风险分组<ListBox.ItemIndicator /></ListBox.Item>
                <ListBox.Item id="agent" textValue="按代理分组">按代理分组<ListBox.ItemIndicator /></ListBox.Item>
                <ListBox.Item id="none" textValue="不分组">不分组<ListBox.ItemIndicator /></ListBox.Item>
              </ListBox>
            </Select.Popover>
          </Select>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-4 xl:flex-row">
        <div className="min-w-0 flex-1 overflow-auto px-6 pb-6 md:px-8">
          {rows.length === 0 ? (
            <EmptyState title="没有匹配的缓存项" hint="调整筛选条件后重试。" />
          ) : (
            groups.map((g) => (
              <Card key={g.label || "all"} className="mb-3 overflow-hidden">
                {g.label && (
                  <Card.Header className="border-b border-border bg-surface-secondary px-4 py-2">
                    <Card.Title className="text-xs font-semibold">
                      {g.label} <span className="font-normal text-muted">{g.items.length} 项 · {humanSize(g.items.reduce((s, c) => s + c.size, 0))}</span>
                    </Card.Title>
                  </Card.Header>
                )}
                <Table variant="secondary">
                  <Table.ScrollContainer>
                    <Table.Content aria-label="缓存项" className="min-w-[680px]">
                      <Table.Header>
                        <Table.Column className="w-10" />
                        <Table.Column isRowHeader>项目</Table.Column>
                        <Table.Column>风险</Table.Column>
                        <Table.Column>代理</Table.Column>
                        <Table.Column>大小</Table.Column>
                        <Table.Column>修改于</Table.Column>
                      </Table.Header>
                      <Table.Body>
                        {g.items.map((c) => {
                          const k = keyOf(c);
                          const rk = rowKey(c);
                          const locked = !canSelect(c);
                          return (
                            <Table.Row
                              key={rk}
                              id={rk}
                              className={detailId === rk ? "bg-accent-soft" : ""}
                              onClick={() => setDetailId(rk)}
                            >
                              <Table.Cell>
                                <HeroCheckbox
                                  on={selected.has(k)}
                                  disabled={locked}
                                  onChange={() => onToggle(k)}
                                  label={`选择 ${basename(c.displayPath)}`}
                                />
                              </Table.Cell>
                              <Table.Cell>
                                <div className="min-w-0">
                                  <div className="truncate text-sm font-medium">{basename(c.displayPath)}</div>
                                  <code className="block truncate font-mono text-xs text-muted">{c.displayPath}</code>
                                </div>
                              </Table.Cell>
                              <Table.Cell><RiskChip risk={c.risk} /></Table.Cell>
                              <Table.Cell>
                                <span className="flex min-w-0 items-center gap-2 text-xs text-muted">
                                  <i className="size-2 shrink-0 rounded-full" style={{ background: c.agentColor }} />
                                  <span className="truncate">{c.agentName}</span>
                                </span>
                              </Table.Cell>
                              <Table.Cell><span className="font-mono text-xs">{humanSize(c.size)}</span></Table.Cell>
                              <Table.Cell><span className="text-xs text-muted">{ageText(c.modTime)}</span></Table.Cell>
                            </Table.Row>
                          );
                        })}
                      </Table.Body>
                    </Table.Content>
                  </Table.ScrollContainer>
                </Table>
              </Card>
            ))
          )}
        </div>

        <Card className={`shrink-0 ${detail ? "block w-full xl:w-80" : "hidden xl:block xl:w-64"}`}>
          <Card.Header className="border-b border-border">
            <Card.Title className="text-sm">项目详情</Card.Title>
            {detail && <IconButton icon={ICONS.close} label="关闭详情" onPress={() => setDetailId(null)} />}
          </Card.Header>
          <Card.Content className="p-4">
            {detail ? (
              <div className="grid gap-3">
                <div className="break-all text-base font-semibold">{basename(detail.displayPath)}</div>
                <RiskChip risk={detail.risk} />
                <code className="break-all rounded-lg border border-border bg-surface-secondary p-2 font-mono text-xs text-muted">{detail.resolvedPath}</code>
                <dl className="grid grid-cols-[72px_1fr] gap-x-3 gap-y-2 border-t border-border pt-3 text-xs">
                  <dt className="text-muted">大小</dt><dd className="m-0 font-mono">{humanSize(detail.size)}</dd>
                  {detail.sharedSize > 0 && (
                    <>
                      <dt className="text-muted">共享</dt>
                      <dd className="m-0 font-mono text-muted">
                        {humanSize(detail.sharedSize)}（硬链接共享，删除后不释放，实际可回收 {humanSize(detail.size - detail.sharedSize)}）
                      </dd>
                    </>
                  )}
                  <dt className="text-muted">文件数</dt><dd className="m-0">{detail.files}</dd>
                  <dt className="text-muted">代理</dt><dd className="m-0">{detail.agentName}</dd>
                  <dt className="text-muted">组件</dt><dd className="m-0 break-all">{detail.componentId}</dd>
                  <dt className="text-muted">修改于</dt><dd className="m-0">{fmtTime(detail.modTime)}</dd>
                  <dt className="text-muted">年龄</dt><dd className="m-0">{ageText(detail.modTime)}</dd>
                </dl>
                <div className={`rounded-lg px-3 py-2 text-xs ${detail.locked ? "bg-default text-muted" : "bg-warning-soft text-warning-soft-foreground"}`}>
                  {detail.description || "没有更多说明。"}
                </div>
                {detail.locked && <div className="rounded-lg bg-default px-3 py-2 text-xs text-muted">锁定原因：{detail.lockReason || "受安全策略保护"}</div>}
                {detail.officialCommand && (
                  <div className="rounded-lg border border-border bg-surface-secondary px-3 py-2 text-xs">
                    <div className="mb-1 text-muted">官方清理（复制到终端执行，工具不会代跑）</div>
                    <code className="break-all font-mono text-foreground">{detail.officialCommand}</code>
                  </div>
                )}
                <div className="flex gap-2">
                  <Button size="sm" variant="secondary" onPress={() => void navigator.clipboard?.writeText(detail.resolvedPath)}>复制路径</Button>
                  {detail.officialCommand && (
                    <Button size="sm" variant="secondary" onPress={() => void navigator.clipboard?.writeText(detail.officialCommand)}>复制官方命令</Button>
                  )}
                </div>
              </div>
            ) : (
              <div className="py-10 text-center text-sm text-muted">选择一项查看详情</div>
            )}
          </Card.Content>
        </Card>
      </div>
    </div>
  );
}

function Agents({ rollups, onOpen }: { rollups: AgentRollup[]; onOpen: (id: string) => void }) {
  if (rollups.length === 0) return <EmptyState title="未检测到代理" hint="扫描后这里会显示代理与缓存构成。" />;
  return (
    <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
      {rollups.map((r) => (
        <div
          key={r.id}
          role="button"
          tabIndex={0}
          aria-label={`查看 ${r.name} 缓存明细`}
          className="cursor-pointer rounded-md outline-none focus-visible:ring-2 focus-visible:ring-accent"
          onClick={() => onOpen(r.id)}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpen(r.id);
            }
          }}
        >
          <Card className="flex h-full flex-col gap-1 transition hover:shadow-lg">
            <Card.Header className="flex flex-row items-center gap-2 pb-1">
              <span className="grid size-7 shrink-0 place-items-center rounded-md text-[10px] font-medium text-white" style={{ background: r.color }}>{shortName(r.name)}</span>
              <span className="min-w-0 flex-1 text-xs">
                <span className="block truncate">{r.name}</span>
                <small className="block truncate font-mono text-[10px] text-muted">{r.id}</small>
              </span>
              <Chip size="sm" variant="soft" color={r.running ? "success" : "default"}>{r.running ? "运行中" : "未运行"}</Chip>
            </Card.Header>
            <Card.Content className="pt-0">
              <LucianAgentMeter
                segments={r.byRisk.filter((seg) => seg.size > 0).map((seg) => ({
                  label: RISK_META[seg.risk]?.label ?? seg.risk,
                  value: seg.size,
                  color: RISK_BAR_COLOR[seg.risk] ?? "var(--muted)",
                }))}
              />
              <div className="text-[11px] text-muted">可回收 {humanSize(r.reclaimable)}</div>
            </Card.Content>
            <div className="mt-auto pt-1.5 text-[10px] text-muted">查看详情 →</div>
          </Card>
        </div>
      ))}
    </div>
  );
}

function HistoryView({
  records,
  loading,
  err,
  onReload,
}: {
  records: HistoryRecord[] | null;
  loading: boolean;
  err: string | null;
  onReload: () => void;
}) {
  if (loading) return <EmptyState title="正在读取历史…" />;
  if (err) return <EmptyState title={`读取历史失败：${err}`} action={<Button size="sm" onPress={onReload}>重试</Button>} />;
  if (!records || records.length === 0) {
    return <EmptyState title="还没有清理记录。" hint="每次清理都会记录在这里。" action={<Button size="sm" onPress={onReload}>刷新</Button>} />;
  }
  return (
    <Card className="overflow-hidden">
      <Table variant="secondary">
        <Table.ScrollContainer>
          <Table.Content aria-label="清理记录" className="min-w-[560px]">
            <Table.Header>
              <Table.Column>时间</Table.Column>
              <Table.Column isRowHeader>结果</Table.Column>
              <Table.Column>释放空间</Table.Column>
              <Table.Column>状态</Table.Column>
            </Table.Header>
            <Table.Body>
              {records.map((r) => (
                <Table.Row key={r.id}>
                  <Table.Cell><span className="font-mono text-xs text-muted">{fmtTime(r.at)}</span></Table.Cell>
                  <Table.Cell>
                    <div className="font-medium">{r.moved} 项</div>
                    <div className="text-xs text-muted">{r.failed > 0 ? `${r.failed} 项失败` : "清理完成"}</div>
                  </Table.Cell>
                  <Table.Cell><span className="font-mono text-sm">{humanSize(r.reclaimed)}</span></Table.Cell>
                  <Table.Cell>
                    <Chip size="sm" variant="soft" color={r.reversible ? "success" : "default"}>{r.reversible ? "可撤销" : "已过期"}</Chip>
                  </Table.Cell>
                </Table.Row>
              ))}
            </Table.Body>
          </Table.Content>
        </Table.ScrollContainer>
      </Table>
    </Card>
  );
}

/** Highest risk anywhere under a node, so parent tiles inherit child severity. */
function worstRisk(nodes: StorageNode[]): Risk {
  const rank: Risk[] = ["sensitive", "confirm", "regret", "safe", "protected", "measure_only", "unknown"];
  const rankOf = (r: Risk) => { const i = rank.indexOf(r); return i < 0 ? rank.length - 1 : i; };
  let best: Risk = "unknown";
  for (const n of nodes) {
    const own = (n.risk || "unknown") as Risk;
    const r = own === "unknown" && n.children?.length ? worstRisk(n.children) : own;
    if (rankOf(r) < rankOf(best)) best = r;
  }
  return best;
}

/** Storage backend tree → Lucian treemap nodes. Colors follow the risk ramp. */
function storageTree(node: StorageNode): LucianTreeNode {
  const risk = (node.risk && node.risk !== "unknown" ? node.risk : node.children?.length ? worstRisk(node.children) : "unknown") as Risk;
  return {
    id: node.id,
    name: node.name,
    size: node.size,
    color: RISK_BAR_COLOR[risk] ?? "var(--muted)",
    children: node.children?.map(storageTree),
  };
}

/** Browser preview only: derive a read-only tree from the scan fixture. */
function devStorageTree(cands: Candidate[]): StorageNode {
  const root: StorageNode = {
    id: "root", name: "本机缓存", path: "", size: 0, fileCount: 0,
    children: [], agent: "", kind: "", risk: "unknown", locked: false,
  };
  const agents = new Map<string, StorageNode>();
  for (const c of cands) {
    let agent = agents.get(c.key.agentId);
    if (!agent) {
      agent = {
        id: `agent:${c.key.agentId}`, name: c.agentName, path: "", size: 0, fileCount: 0,
        children: [], agent: c.key.agentId, kind: "", risk: "unknown", locked: false,
      };
      agents.set(c.key.agentId, agent);
      root.children!.push(agent);
    }
    agent.size += c.size;
    agent.fileCount += c.files;
    root.size += c.size;
    root.fileCount += c.files;
    let comp = agent.children!.find((n) => n.id === `component:${c.key.agentId}:${c.componentId}`);
    if (!comp) {
      comp = {
        id: `component:${c.key.agentId}:${c.componentId}`, name: c.componentId, path: "", size: 0, fileCount: 0,
        children: [], agent: c.key.agentId, kind: c.kind, risk: "unknown", locked: false,
      };
      agent.children!.push(comp);
    }
    comp.size += c.size;
    comp.fileCount += c.files;
    comp.children!.push({
      id: `target:${rowKey(c)}`, name: basename(c.displayPath || c.targetId) || c.targetId,
      path: c.displayPath, size: c.size, fileCount: c.files, children: null,
      agent: c.key.agentId, kind: c.kind, risk: c.risk, locked: c.locked,
    });
  }
  return root;
}

function StorageView({
  root,
  drill,
  setDrill,
  loading,
  err,
  onReload,
}: {
  root: StorageNode | null;
  drill: StorageNode[];
  setDrill: (path: StorageNode[]) => void;
  loading: boolean;
  err: string | null;
  onReload: () => void;
}) {
  const [mode, setMode] = useState<"chart" | "list">("chart");
  const tree = useMemo(() => (root ? storageTree(root) : null), [root]);
  if (loading) return <EmptyState title="正在统计占用…" />;
  if (err) return <EmptyState title={`统计失败：${err}`} action={<Button size="sm" onPress={onReload}>重试</Button>} />;
  if (!root) return <EmptyState title="没有存储数据。" />;

  const current = drill.length ? drill[drill.length - 1] : root;
  const children = [...(current.children ?? [])].sort((a, b) => b.size - a.size);
  const crumbs = [root, ...drill];
  const max = Math.max(current.size, 1);

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented
          value={mode}
          options={[{ label: "树图", value: "chart" }, { label: "列表", value: "list" }]}
          onChange={(v) => setMode(v as "chart" | "list")}
        />
        <div className="flex flex-wrap items-center gap-2">
        {crumbs.map((n, i) => (
          <span key={n.id} className="inline-flex items-center gap-2">
            {i > 0 && <span className="text-muted">›</span>}
            <Button size="sm" variant={i === crumbs.length - 1 ? "secondary" : "ghost"} onPress={() => setDrill(crumbs.slice(0, i + 1).slice(1))}>{n.name}</Button>
          </span>
        ))}
        </div>
      </div>
      {mode === "chart" && tree && (
        <Card>
          <Card.Content className="p-3"><LucianTreemap root={tree} /></Card.Content>
        </Card>
      )}
      {mode === "list" && (children.length === 0 ? (
        <EmptyState title="这一层没有更深的条目。" />
      ) : (
        <Card className="overflow-hidden">
          <Card.Content className="p-2">
            {children.map((c) => {
              const risk = (c.risk || "unknown") as Risk;
              return (
                <Button
                  key={c.id}
                  fullWidth
                  variant="ghost"
                  className="justify-start gap-3 py-3"
                  onPress={() => (c.children?.length ?? 0) > 0 && setDrill([...drill, c])}
                >
                  <RiskChip risk={risk} />
                  <span className="min-w-0 flex-1 text-left">
                    <span className="block truncate text-sm font-medium">{c.name}</span>
                    <span className="block text-xs text-muted">{humanSize(c.size)} · {c.fileCount} 文件</span>
                  </span>
                  <span className="hidden h-1.5 w-28 overflow-hidden rounded-full bg-default sm:block">
                    <i className="block h-full rounded-full" style={{ width: `${Math.max(1, (c.size / max) * 100)}%`, background: RISK_BAR_COLOR[risk] }} />
                  </span>
                  <span className="w-16 text-right font-mono text-xs">{humanSize(c.size)}</span>
                </Button>
              );
            })}
          </Card.Content>
        </Card>
      ))}
    </div>
  );
}


function SettingsModal({
  open,
  onClose,
  prefs,
  setPrefs,
}: {
  open: boolean;
  onClose: () => void;
  prefs: Prefs;
  setPrefs: (p: Prefs) => void;
}) {
  const [panel, setPanel] = useState<SettingsPanel>("clean");
  const [query, setQuery] = useState("");

  const items: { id: SettingsPanel; icon: ReactNode; label: string }[] = [
    { id: "clean", icon: ICONS.sliders, label: "通用" },
    { id: "interaction", icon: ICONS.pointer, label: "交互" },
    { id: "capability", icon: ICONS.shield, label: "系统能力" },
    { id: "about", icon: ICONS.info, label: "关于" },
  ];
  const q = query.trim().toLowerCase();
  const visible = (label: string) => !q || label.toLowerCase().includes(q);

  return (
    <Modal.Backdrop isOpen={open} onOpenChange={(o) => !o && onClose()}>
      <Modal.Container size="lg">
        <Modal.Dialog className="h-[min(520px,86vh)] max-w-[920px]">
          <Modal.CloseTrigger />
          <Modal.Header className="flex w-full flex-row items-center justify-between border-b border-border px-3 py-2 sm:px-5 sm:py-3">
            <Modal.Heading>设置 / {items.find((i) => i.id === panel)?.label}</Modal.Heading>
            <Button size="sm" variant="ghost" onPress={() => setPrefs(DEFAULT_PREFS)}>恢复默认设置</Button>
          </Modal.Header>
          <Modal.Body className="min-h-0 overflow-hidden p-0">
            <Tabs orientation="vertical" selectedKey={panel} onSelectionChange={(k) => setPanel(k as SettingsPanel)} className="h-full">
              <div className="flex h-full w-36 shrink-0 flex-col border-r border-border bg-surface sm:w-48">
                <div className="shrink-0 p-2 pb-1">
                  <Input
                    id="settingsSearch"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder="搜索"
                    aria-label="搜索设置"
                    className="h-8 w-full min-w-0"
                    variant="secondary"
                    autoComplete="off"
                  />
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-2 pt-1">
                  <div className="space-y-1 py-1">
                    {items.filter((i) => visible(i.label)).map((i) => (
                      <Button
                        key={i.id}
                        fullWidth
                        size="sm"
                        variant={panel === i.id ? "secondary" : "ghost"}
                        className="justify-start"
                        onPress={() => setPanel(i.id)}
                      >
                        {i.label}
                      </Button>
                    ))}
                  </div>
                </div>
              </div>

              <Tabs.Panel id="clean" className="min-h-0 flex-1 overflow-y-auto p-3 sm:p-6">
                <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted">清理策略</div>
                <Card>
                  <Card.Content className="p-0">
                    <div className="flex flex-wrap items-center justify-between gap-4 border-b border-border px-3 py-2.5 sm:px-4 sm:py-3 last:border-b-0">
                      <div><div className="text-sm font-medium">默认选择</div><div className="text-xs text-muted">扫描后预选哪些风险级别</div></div>
                      <Segmented value={prefs.defaultSelection} options={[{ label: "仅安全", value: "safe" }, { label: "安全 + 待确认", short: "安全+", value: "safe+confirm" }, { label: "不预选", short: "不选", value: "none" }]} onChange={(v) => setPrefs({ ...prefs, defaultSelection: v as Prefs["defaultSelection"] })} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-4 border-b border-border px-3 py-2.5 sm:px-4 sm:py-3 last:border-b-0">
                      <div><div className="text-sm font-medium">删除方式</div><div className="text-xs text-muted">彻底删除不可恢复，需二次确认</div></div>
                      <Segmented value={prefs.deleteMode} options={[{ label: "废纸篓", value: "trash" }, { label: "彻底删除", value: "harddelete" }]} onChange={(v) => setPrefs({ ...prefs, deleteMode: v as Prefs["deleteMode"] })} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-4 border-b border-border px-3 py-2.5 sm:px-4 sm:py-3 last:border-b-0">
                      <div><div className="text-sm font-medium">废纸篓保留期</div><div className="text-xs text-muted">界面偏好，实际由系统废纸篓决定</div></div>
                      <Segmented value={prefs.retention} options={[{ label: "7 天", value: "7" }, { label: "30 天", value: "30" }, { label: "90 天", value: "90" }]} onChange={(v) => setPrefs({ ...prefs, retention: v as Prefs["retention"] })} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-4 px-3 py-2.5 sm:px-4 sm:py-3">
                      <div><div className="text-sm font-medium">自动扫描</div><div className="text-xs text-muted">启动时静默扫描，不改动任何文件</div></div>
                      <HeroSwitch on={prefs.autoScan} onChange={(v) => setPrefs({ ...prefs, autoScan: v })} label="自动扫描" />
                    </div>
                  </Card.Content>
                </Card>
              </Tabs.Panel>

              <Tabs.Panel id="interaction" className="min-h-0 flex-1 overflow-y-auto p-3 sm:p-6">
                <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted">交互</div>
                <Card>
                  <Card.Content className="p-0">
                    <div className="flex items-center justify-between gap-4 border-b border-border px-3 py-2.5 sm:px-4 sm:py-3">
                      <div><div className="text-sm font-medium">简洁模式</div><div className="text-xs text-muted">隐藏说明文案与次要提示</div></div>
                      <HeroSwitch on={prefs.compact} onChange={(v) => setPrefs({ ...prefs, compact: v })} label="简洁模式" />
                    </div>
                    <div className="flex items-center justify-between gap-4 px-4 py-3">
                      <div><div className="text-sm font-medium">危险项二次确认</div><div className="text-xs text-muted">彻底删除时必须逐项确认</div></div>
                      <HeroSwitch on={prefs.dangerConfirm} onChange={(v) => setPrefs({ ...prefs, dangerConfirm: v })} label="危险项二次确认" />
                    </div>
                  </Card.Content>
                </Card>
              </Tabs.Panel>

              <Tabs.Panel id="capability" className="min-h-0 flex-1 overflow-y-auto p-3 sm:p-6">
                <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted">系统能力</div>
                <Card>
                  <Card.Content className="p-4">
                    {["读取用户目录", "移入废纸篓", "列出运行进程", "完全磁盘访问", "系统通知"].map((c) => (
                      <div key={c} className="flex items-center justify-between border-b border-border py-2 text-sm last:border-b-0">
                        <span>{c}</span><Chip size="sm" variant="soft" color="default">示意</Chip>
                      </div>
                    ))}
                    <div className="mt-3 text-xs text-muted">能力实际由后端策略层授予；此处仅展示界面，不代替授权状态。</div>
                  </Card.Content>
                </Card>
              </Tabs.Panel>

              <Tabs.Panel id="about" className="min-h-0 flex-1 overflow-y-auto p-3 sm:p-6">
                <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted">关于</div>
                <div className="mb-3 flex justify-center"><LucianFlow /></div>
                <Card>
                  <Card.Content className="p-4">
                    {[["SenseScrub", "本地运行"], ["数据上传", "无"], ["删除策略", "废纸篓优先"]].map(([k, v]) => (
                      <div key={k} className="flex items-center justify-between border-b border-border py-2 text-sm last:border-b-0">
                        <span>{k}</span><Chip size="sm" variant="soft" color="success">{v}</Chip>
                      </div>
                    ))}
                    <div className="mt-3 text-xs text-muted">它绝不会销毁任何你无法找回的东西：凭据 / 配置 / 模型权重在领域层就被结构性锁死。</div>
                  </Card.Content>
                </Card>
              </Tabs.Panel>
            </Tabs>
          </Modal.Body>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  );
}

function CommandPalette({
  commands,
  onClose,
}: {
  commands: { group: string; label: string; hint: string; run: () => void }[];
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  const q = query.trim().toLowerCase();
  const list = commands.filter((c) => c.label.toLowerCase().includes(q));
  return (
    <Modal.Backdrop isOpen onOpenChange={(o) => !o && onClose()}>
      <Modal.Container placement="top">
        <Modal.Dialog className="mt-[10vh] max-w-xl">
          <Modal.CloseTrigger />
          <Modal.Header className="px-4">
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="输入命令或跳转…" aria-label="搜索命令" autoFocus variant="secondary" />
          </Modal.Header>
          <Modal.Body className="max-h-80 overflow-y-auto p-2">
            {list.map((c, i) => (
              <Button
                key={`${c.group}-${c.label}-${i}`}
                fullWidth
                variant="ghost"
                className="justify-start gap-3"
                onPress={() => { c.run(); onClose(); }}
              >
                <Svg><path d="M5 12h14M13 6l6 6-6 6" /></Svg>
                <span className="flex-1 text-left">{c.label}</span>
                <span className="font-mono text-xs text-muted">{c.hint}</span>
              </Button>
            ))}
            {list.length === 0 && <div className="py-8 text-center text-sm text-muted">无匹配命令</div>}
          </Modal.Body>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  );
}

function ConfirmModal({
  open,
  count,
  size,
  items,
  sensitive,
  hardDelete,
  hardAck,
  setHardAck,
  cleaning,
  preview,
  onCancel,
  onConfirm,
}: {
  open: boolean;
  count: number;
  size: number;
  items: Candidate[];
  sensitive: number;
  hardDelete: boolean;
  hardAck: boolean;
  setHardAck: (v: boolean) => void;
  cleaning: boolean;
  preview: CleanResult | null;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <Modal.Backdrop isOpen={open} onOpenChange={(o) => !o && onCancel()}>
      <Modal.Container size="md">
        <Modal.Dialog>
          <Modal.CloseTrigger />
          <Modal.Header>
            <Modal.Heading>确认清理</Modal.Heading>
          </Modal.Header>
          <Modal.Body className="grid gap-3">
            <div className="text-sm text-muted">{hardDelete ? "彻底删除不可恢复。" : "以下项目将移入废纸篓，可在系统废纸篓中恢复。"}</div>
            <div className="grid grid-cols-3 gap-2 rounded-lg bg-surface-secondary p-3">
              {[["项目数", String(count)], ["释放空间", humanSize(size)], ["已排除", `${preview?.skipped?.length ?? 0} 项`]].map(([k, v]) => (
                <div key={k}><div className="text-xs text-muted">{k}</div><div className="font-mono text-base font-medium">{v}</div></div>
              ))}
            </div>
            <div className="max-h-36 overflow-y-auto rounded-lg border border-border">
              {items.slice(0, 5).map((c) => (
                <div key={keyOf(c)} className="flex gap-3 border-b border-border px-3 py-2 text-xs last:border-b-0">
                  <span className="min-w-0 flex-1 truncate">{c.displayPath}</span><b className="shrink-0 font-mono font-medium">{humanSize(c.size)}</b>
                </div>
              ))}
              {items.length > 5 && <div className="px-3 py-2 text-xs text-muted">以及另外 {items.length - 5} 项…</div>}
            </div>
            {sensitive > 0 && <div className="rounded-lg bg-danger-soft px-3 py-2 text-xs text-danger-soft-foreground">其中含 {sensitive} 项敏感/后悔项（会话记录等），删除后可能无法找回。</div>}
            {hardDelete && (
              <div className="flex items-center gap-3 rounded-lg bg-danger-soft px-3 py-2 text-xs text-danger-soft-foreground">
                <HeroCheckbox on={hardAck} onChange={setHardAck} label="我理解彻底删除无法撤销" />
                <span>我理解彻底删除无法撤销。</span>
              </div>
            )}
            {preview?.note && <div className="text-xs text-muted">{preview.note}</div>}
          </Modal.Body>
          <Modal.Footer>
            <Button variant="ghost" onPress={onCancel} isDisabled={cleaning}>取消</Button>
            <Button variant={hardDelete ? "danger" : "primary"} onPress={onConfirm} isDisabled={cleaning || (hardDelete && !hardAck)}>
              {cleaning ? "清理中…" : "确认清理"}
            </Button>
          </Modal.Footer>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  );
}

export function App() {
  const [view, setView] = useState<View>("overview");
  const [collapsed, setCollapsed] = useState(false);
  const [dark, setDark] = useState(false);
  const [scanLabel, setScanLabel] = useState("扫描于 2 分钟前");

  const [candidates, setCandidates] = useState<Candidate[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const [query, setQuery] = useState("");
  const [risk, setRisk] = useState<RiskFilter>("all");
  const [groupBy, setGroupBy] = useState<GroupBy>("risk");
  const [agentOnly, setAgentOnly] = useState<string | null>(null);
  const [detailId, setDetailId] = useState<string | null>(null);
  const [agentFilter, setAgentFilter] = useState<string | null>(null);

  const [history, setHistory] = useState<HistoryRecord[] | null>(null);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyErr, setHistoryErr] = useState<string | null>(null);
  const [storageRoot, setStorageRoot] = useState<StorageNode | null>(null);
  const [storageLoading, setStorageLoading] = useState(false);
  const [storageErr, setStorageErr] = useState<string | null>(null);
  const [drill, setDrill] = useState<StorageNode[]>([]);

  const [prefs, setPrefs] = useState<Prefs>(DEFAULT_PREFS);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [cleaning, setCleaning] = useState(false);
  const [preview, setPreview] = useState<CleanResult | null>(null);
  const [hardAck, setHardAck] = useState(false);

  const notify = useCallback((msg: string) => { toast(msg); }, []);

  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    document.documentElement.dataset.theme = dark ? "dark" : "light";
  }, [dark]);

  const refresh = useCallback(async () => {
    setLoading(true);
    setLoadErr(null);
    try {
      const res = await loadScan();
      setCandidates(res.candidates);
      setScanLabel(scanAge(res.generatedAt));
      setSelected(new Set(res.candidates.filter((c) => canSelect(c) && c.selected).map(keyOf)));
    } catch (e) {
      setLoadErr(e instanceof Error ? e.message : String(e));
      setCandidates([]);
      setSelected(new Set());
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);
  useEffect(() => Events.On("tray:scan", () => { void refresh(); }), [refresh]);

  const loadHistory = useCallback(async () => {
    setHistoryLoading(true);
    setHistoryErr(null);
    if (import.meta.env.DEV) {
      setHistory([]);
      setHistoryLoading(false);
      return;
    }
    try {
      const res = await History();
      setHistory((res.records ?? []) as unknown as HistoryRecord[]);
    } catch (e) {
      setHistoryErr(e instanceof Error ? e.message : String(e));
    } finally {
      setHistoryLoading(false);
    }
  }, []);

  useEffect(() => {
    if ((view === "history" || view === "overview") && history === null && !historyLoading) void loadHistory();
  }, [view, history, historyLoading, loadHistory]);

  const loadStorage = useCallback(async () => {
    setStorageLoading(true);
    setStorageErr(null);
    if (import.meta.env.DEV) {
      setStorageRoot(devStorageTree(candidates));
      setDrill([]);
      setStorageLoading(false);
      return;
    }
    try {
      setStorageRoot((await Storage()) as unknown as StorageNode);
      setDrill([]);
    } catch (e) {
      setStorageErr(e instanceof Error ? e.message : String(e));
    } finally {
      setStorageLoading(false);
    }
  }, [candidates]);

  useEffect(() => {
    if (view === "storage" && storageRoot === null && !storageLoading) void loadStorage();
  }, [view, storageRoot, storageLoading, loadStorage]);

  const size = selectedSize(candidates, selected);
  const count = selectedCount(candidates, selected);
  const rollups = useMemo(() => rollupByAgent(candidates), [candidates]);
  const selectedItems = useMemo(() => candidates.filter((c) => selected.has(keyOf(c)) && canSelect(c)), [candidates, selected]);
  const sensitiveSelected = useMemo(() => selectedItems.filter((c) => c.risk === "sensitive" || c.risk === "regret").length, [selectedItems]);

  const go = useCallback((v: View) => {
    setView(v);
    if (v !== "review") setDetailId(null);
  }, []);

  const openAgent = useCallback((id: string) => { setAgentFilter(id); setView("agents"); }, []);
  const openAgentReview = useCallback((id: string) => { setAgentOnly(id); setQuery(""); setView("review"); }, []);

  const toggleSelected = useCallback((key: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key); else next.add(key);
      return next;
    });
  }, []);

  const runClean = useCallback(async (confirm: boolean) => {
    if (!selectedItems.length) { notify("请先选择项目"); return; }
    if (import.meta.env.DEV) { notify("清理需在桌面端执行；浏览器仅预览界面"); return; }
    setCleaning(true);
    try {
      const hardDelete = prefs.deleteMode === "harddelete";
      const res = (await Clean(confirm, true, hardDelete, 0, 0)) as CleanResult;
      if (res.dryRun) {
        setPreview(res);
        setHardAck(false);
        setConfirmOpen(true);
      } else {
        setConfirmOpen(false);
        setPreview(null);
        notify(`已清理 ${res.moved ?? 0} 项 · ${humanSize(res.reclaimed ?? 0)}`);
        await refresh();
      }
    } catch (e) {
      setConfirmOpen(false);
      notify(`清理失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setCleaning(false);
    }
  }, [selectedItems, prefs.deleteMode, notify, refresh]);

  const commands = useMemo(() => [
    { group: "跳转", label: "概览", hint: "⌘ 1", run: () => { setAgentFilter(null); go("overview"); } },
    { group: "跳转", label: "缓存明细", hint: "⌘ 2", run: () => { setAgentOnly(null); go("review"); } },
    { group: "跳转", label: "代理", hint: "⌘ 3", run: () => { setAgentFilter(null); go("agents"); } },
    { group: "跳转", label: "清理记录", hint: "⌘ 4", run: () => go("history") },
    { group: "跳转", label: "存储占用", hint: "⌘ 5", run: () => go("storage") },
    { group: "跳转", label: "设置", hint: "⌘ ,", run: () => setSettingsOpen(true) },
    { group: "操作", label: "折叠 / 展开侧边栏", hint: "", run: () => setCollapsed((v) => !v) },
    { group: "操作", label: "重新扫描", hint: "⌘ R", run: () => void refresh() },
    { group: "操作", label: "清理所选项目", hint: "⌘ ↵", run: () => void runClean(false) },
    { group: "操作", label: "只显示安全项", hint: "", run: () => { setRisk("safe"); setAgentOnly(null); go("review"); } },
  ], [go, refresh, runClean]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") { e.preventDefault(); setPaletteOpen(true); return; }
      if (e.key === "Escape") {
        setPaletteOpen(false); setSettingsOpen(false); setConfirmOpen(false);
        setDetailId(null); return;
      }
      if (e.key === "/" && settingsOpen && !paletteOpen && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName ?? "")) {
        e.preventDefault();
        (document.getElementById("settingsSearch") as HTMLInputElement | null)?.focus();
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.key === ",") { e.preventDefault(); setSettingsOpen(true); return; }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "r") { e.preventDefault(); void refresh(); return; }
      if ((e.metaKey || e.ctrlKey) && /^[1-5]$/.test(e.key)) {
        e.preventDefault();
        const list: View[] = ["overview", "review", "agents", "history", "storage"];
        go(list[Number(e.key) - 1]);
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [settingsOpen, paletteOpen, refresh, go]);

  const navTo = (v: View) => {
    if (v === "agents") setAgentFilter(null);
    if (v === "review") setAgentOnly(null);
    go(v);
  };

  const navItems: { id: View; label: string; icon: ReactNode; badge?: number }[] = [
    { id: "overview", label: "概览", icon: ICONS.overview },
    { id: "review", label: "缓存明细", icon: ICONS.review, badge: candidates.length },
    { id: "agents", label: "代理", icon: ICONS.agents, badge: rollups.length },
    { id: "history", label: "清理记录", icon: ICONS.history },
    { id: "storage", label: "存储占用", icon: ICONS.storage },
  ];

  return (
    <div className="flex h-dvh flex-col bg-background text-foreground">
      <Toast.Provider placement="bottom end" />

      <header className="flex h-11 shrink-0 items-center gap-3 border-b border-border bg-surface px-3" style={{ "--wails-draggable": "drag" } as React.CSSProperties}>
        <div className="hidden items-center gap-1.5 md:flex" style={{ "--wails-draggable": "no-drag" } as React.CSSProperties}>
          <i className="size-2.5 rounded-full bg-[#ff5f57]" /><i className="size-2.5 rounded-full bg-[#febc2e]" /><i className="size-2.5 rounded-full bg-[#28c840]" />
        </div>
        <div style={{ "--wails-draggable": "no-drag" } as React.CSSProperties}>
          <IconButton icon={<PanelIcon dir={collapsed ? "right" : "left"} />} label={collapsed ? "展开侧边栏" : "折叠侧边栏"} onPress={() => setCollapsed((v) => !v)} />
        </div>
        <div className="flex items-center gap-2 font-semibold tracking-tight">
          <span className="grid size-5 place-items-center rounded-md bg-accent text-accent-foreground"><Svg size={13}><path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14" /></Svg></span>
          SenseScrub
        </div>
        <div className="ml-auto flex items-center gap-2" style={{ "--wails-draggable": "no-drag" } as React.CSSProperties}>
          <Chip size="sm" variant="secondary" className="hidden md:inline-flex">{scanLabel}</Chip>
          <IconButton icon={dark ? <SunIcon /> : <MoonIcon />} label={dark ? "切换浅色模式" : "切换深色模式"} onPress={() => setDark((v) => !v)} />
          <IconButton icon={ICONS.settings} label="设置" className="md:hidden" onPress={() => setSettingsOpen(true)} />
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        <aside className={`hidden shrink-0 flex-col border-r border-border bg-surface transition-[width] md:flex ${collapsed ? "w-14" : "w-48"}`}>
          <nav className="min-h-0 flex-1 overflow-y-auto p-2 pb-3 pt-3">
            {[
              { label: "使用", items: navItems.slice(0, 3) },
              { label: "观测", items: navItems.slice(3, 5) },
            ].map((group) => (
              <div key={group.label} className={collapsed ? "mb-1 space-y-1" : "mb-2 space-y-1"}>
                {!collapsed && <div className="px-2 pb-1 pt-2 text-[10px] font-semibold uppercase tracking-widest text-muted">{group.label}</div>}
                {group.items.map((n) => (
                  <Button
                    key={n.id}
                    fullWidth
                    size="sm"
                    variant={view === n.id ? "secondary" : "ghost"}
                    className={collapsed ? "w-full justify-center px-0" : "justify-start gap-2"}
                    onPress={() => navTo(n.id)}
                  >
                    {n.icon}
                    {!collapsed && <span className="flex-1 text-left">{n.label}</span>}
                    {!collapsed && n.badge !== undefined && <span className="font-mono text-xs text-muted">{n.badge}</span>}
                  </Button>
                ))}
              </div>
            ))}
          </nav>
          <div className="shrink-0 border-t border-border p-2 pb-3">
            <Button fullWidth size="sm" variant="ghost" className={collapsed ? "w-full justify-center px-0" : "justify-start gap-2"} onPress={() => setSettingsOpen(true)}>
              {ICONS.settings}{!collapsed && "设置"}
            </Button>
            {!collapsed && <div className="flex items-center gap-2 px-2 pb-1 pt-2 text-[10px] text-muted"><i className="size-1.5 rounded-full bg-success" />本机运行 · 无网络请求</div>}
          </div>
        </aside>

        <main className="flex min-w-0 flex-1 flex-col">
          <Tabs
            selectedKey={view}
            onSelectionChange={(k) => navTo(k as View)}
            className="shrink-0 md:hidden"
          >
            <Tabs.ListContainer>
              <Tabs.List aria-label="主导航">
                {([
                  ["overview", "概览"], ["review", "缓存明细"], ["agents", "代理"],
                  ["history", "记录"], ["storage", "存储"],
                ] as [View, string][]).map(([v, label]) => (
                  <Tabs.Tab key={v} id={v} data-view-target={v}>{label}<Tabs.Indicator /></Tabs.Tab>
                ))}
              </Tabs.List>
            </Tabs.ListContainer>
          </Tabs>

          {view === "overview" && (
            <Overview
              candidates={candidates}
              rollups={rollups}
              selectedBytes={size}
              count={count}
              history={history}
              onRescan={() => void refresh()}
              onReview={() => navTo("review")}
              onAgent={openAgent}
            />
          )}

          {view === "agents" && (
            <div className="mx-auto w-full max-w-[1240px] p-4 pb-8 md:p-6">
              <PageHead
                title={agentFilter ? rollups.find((r) => r.id === agentFilter)?.name ?? agentFilter : "代理"}
                subtitle="已检测到的 AI 代理及其缓存占用"
                actions={agentFilter ? <Button size="sm" variant="secondary" onPress={() => setAgentFilter(null)}>← 全部代理</Button> : undefined}
              />
              <Agents rollups={agentFilter ? rollups.filter((r) => r.id === agentFilter) : rollups} onOpen={openAgentReview} />
            </div>
          )}

          {view === "review" && (
            loading ? (
              <div className="grid flex-1 place-items-center"><EmptyState title="正在扫描缓存…" /></div>
            ) : loadErr ? (
              <div className="mx-auto w-full max-w-[1240px] p-4 md:p-6"><EmptyState title={`加载失败：${loadErr}`} action={<Button size="sm" onPress={() => void refresh()}>重试</Button>} /></div>
            ) : candidates.length === 0 ? (
              <div className="mx-auto w-full max-w-[1240px] p-4 md:p-6">
                <EmptyState
                  title="没有扫描数据。"
                  hint="桌面端会自动扫描；开发模式可把 scan.json 放到 web/public/ 后刷新。"
                  action={<Button size="sm" onPress={() => void refresh()}>重新加载</Button>}
                />
              </div>
            ) : (
              <Review
                candidates={candidates}
                selected={selected}
                query={query}
                setQuery={setQuery}
                risk={risk}
                setRisk={setRisk}
                groupBy={groupBy}
                setGroupBy={setGroupBy}
                agentOnly={agentOnly}
                clearAgent={() => setAgentOnly(null)}
                detailId={detailId}
                setDetailId={setDetailId}
                onToggle={toggleSelected}
              />
            )
          )}

          {view === "history" && (
            <div className="mx-auto w-full max-w-[1240px] p-4 pb-8 md:p-6">
              <PageHead title="清理记录" subtitle="本机历史 · 最近 30 天状态来自真实记录" actions={<Button size="sm" variant="secondary" onPress={() => void loadHistory()}>{ICONS.refresh}刷新</Button>} />
              <Card className="mb-4"><Card.Content className="p-3"><LucianUptime records={history ?? []} /></Card.Content></Card>
              <HistoryView records={history} loading={historyLoading} err={historyErr} onReload={() => void loadHistory()} />
            </div>
          )}

          {view === "storage" && (
            <div className="mx-auto w-full max-w-[1240px] p-4 pb-8 md:p-6">
              <PageHead title="存储占用" subtitle="树图下钻或切换列表 · 颜色表示子树最高风险" actions={<Button size="sm" variant="secondary" onPress={() => void loadStorage()}>{ICONS.refresh}重新统计</Button>} />
              <StorageView root={storageRoot} drill={drill} setDrill={setDrill} loading={storageLoading} err={storageErr} onReload={() => void loadStorage()} />
            </div>
          )}

          {view === "review" && (
            <footer className="flex shrink-0 flex-wrap items-center gap-3 border-t border-border bg-surface px-4 py-2 text-sm">
              <span className="font-medium">已选 <b className="font-mono">{count}</b> 项 · <b className="font-mono">{humanSize(size)}</b></span>
              <span className="text-xs text-muted">受保护与锁定项已自动排除</span>
              <span className="flex-1" />
              <Button size="sm" isDisabled={count === 0 || cleaning} onPress={() => void runClean(false)}>清理所选</Button>
            </footer>
          )}
        </main>
      </div>

      <ConfirmModal
        open={confirmOpen}
        count={count}
        size={size}
        items={selectedItems}
        sensitive={sensitiveSelected}
        hardDelete={prefs.deleteMode === "harddelete"}
        hardAck={hardAck}
        setHardAck={setHardAck}
        cleaning={cleaning}
        preview={preview}
        onCancel={() => setConfirmOpen(false)}
        onConfirm={() => void runClean(true)}
      />
      <SettingsModal open={settingsOpen} onClose={() => setSettingsOpen(false)} prefs={prefs} setPrefs={setPrefs} />
      {paletteOpen && <CommandPalette commands={commands} onClose={() => setPaletteOpen(false)} />}

    </div>
  );
}
