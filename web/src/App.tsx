/**
 * App.tsx — root shell for the SenseScrub GUI (M2).
 *
 * Carries the design system (theme/accent/mood on <html>) and hosts the
 * sidebar + main views. No synthetic data: candidates come from the Wails
 * backend binding when running in the desktop app, or from a local
 * `scan.json` dropped next to the dev server (the output of
 * `sensesearch scan --pretty`).
 */
import { useCallback, useEffect, useMemo, useState } from "react";
import { Organism } from "@/components/Organism";
import {
  deriveMood,
  healthPercent,
  selectedSize,
  humanSize,
  selectedCount,
  breakdown,
  keyOf,
  rollupByAgent,
} from "@/store";
import type { AgentRollup } from "@/store";
import type { Candidate, Preferences, ScanResult } from "@/types";
import { RISK_META } from "@/types";

const DEFAULT_PREFS: Preferences = {
  theme: "dusk",
  accent: "coral",
  voice: "playful",
  organism: { enabled: true, reducedMotion: "auto" },
  defaultSelection: "safe",
  deleteMode: "trash",
  trashRetentionDays: 30,
};

/** Shape the backend must provide. Matches `scan` JSON output. */
type ScanLoader = () => Promise<ScanResult>;

/**
 * Shape of a clean request/response, mirroring the backend's CleanResult
 * (web/wailsjs/go/models.ts gui.CleanResult). confirm=true actually deletes;
 * confirm=false returns a dry-run preview and deletes nothing.
 */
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
  paths?: string[];
  skipped?: { path: string; reason: string }[];
};

/** One past cleanup, mirroring gui.HistoryRecord. */
type HistoryRecord = {
  id: string;
  at: string;
  moved: number;
  failed: number;
  reclaimed: number;
  reversible: boolean;
  reversibleUntil: string;
};

/** The methods the desktop backend exposes to the UI. */
type BackendApp = {
  Scan?: ScanLoader;
  Clean?: (args: {
    confirm: boolean;
    allowSensitive: boolean;
    hardDelete: boolean;
    maxEntries: number;
    maxBytes: number;
  }) => Promise<CleanResult>;
  History?: () => Promise<{ records: HistoryRecord[]; count: number }>;
  Storage?: () => Promise<StorageNode>;
};

/** One node of the storage-occupancy tree (mirrors engine.StorageNode). */
type StorageNode = {
  id: string;
  name: string;
  path: string;
  size: number;
  fileCount: number;
  children: StorageNode[];
  agent: string;
  kind: string;
  risk: string;
  locked: boolean;
};

declare global {
  interface Window {
    go?: { main?: { App?: BackendApp } };
  }
}

function backend(): BackendApp | undefined {
  return window.go?.main?.App;
}

async function loadScan(): Promise<Candidate[]> {
  // 1) Wails binding (desktop app, M2).
  const scan = backend()?.Scan;
  if (scan) {
    const res = await scan();
    return res.candidates ?? [];
  }
  // 2) Dev fallback: a scan.json placed in web/public/ or served at root.
  try {
    const r = await fetch("/scan.json", { cache: "no-store" });
    if (r.ok) {
      const data = (await r.json()) as ScanResult;
      return data.candidates ?? [];
    }
  } catch {
    // no dev fixture — fall through to empty
  }
  return [];
}

/** Short avatar label: first letter, or a known acronym for multi-word names. */
function shortName(name: string): string {
  const parts = name
    .replace(/[^\p{L}\p{N} ]/gu, "")
    .trim()
    .split(/\s+/);
  if (parts.length === 0 || !parts[0]) return name.slice(0, 1).toUpperCase();
  if (parts.length === 1) return parts[0].slice(0, 1).toUpperCase();
  return (parts[0][0] + parts[1][0]).toUpperCase();
}

/**
 * AgentCard — one agent's rollup as a `.acard`. Purely presentational: it
 * renders the rollup it's handed and reports clicks via onOpen. Risk segments
 * use RISK_META's global (never-themed) colors so safety meaning stays fixed.
 */
function AgentCard({ r, onOpen }: { r: AgentRollup; onOpen: () => void }) {
  const total = r.total || 1;
  return (
    <article
      className={`acard${r.running ? " running" : ""}`}
      style={{ ["--c" as string]: r.color }}
      onClick={onOpen}
    >
      <div className="acard-h">
        <div className="acard-av" style={{ background: r.color }}>
          {shortName(r.name)}
        </div>
        <div>
          <div className="acard-n">
            {r.name}
            {r.running && (
              <span className="chip chip-run">
                <i />
                运行中
              </span>
            )}
          </div>
          <div className="acard-p">{r.componentCount} 类组件</div>
        </div>
        <div className="acard-v">
          <div className="v">{humanSize(r.total)}</div>
          <div className="u">可回收 {humanSize(r.reclaimable)}</div>
        </div>
      </div>
      <div className="stackbar">
        {r.byRisk.map((seg) => {
          const meta = RISK_META[seg.risk];
          return (
            <i
              key={seg.risk}
              className={meta.cls}
              style={{ flex: seg.size / total }}
              title={`${meta.label} ${humanSize(seg.size)}`}
            />
          );
        })}
      </div>
      <div className="legend">
        {r.byRisk.map((seg) => {
          const meta = RISK_META[seg.risk];
          return (
            <span key={seg.risk}>
              <b className={meta.cls} />
              {meta.label} {humanSize(seg.size)}
            </span>
          );
        })}
      </div>
      <div className="acard-f">
        <span className="hint">
          {r.reclaimable > 0 ? "可安全回收" : "无可回收项"}
        </span>
        <button
          className="btn btn-g btn-sm"
          onClick={(e) => {
            e.stopPropagation();
            onOpen();
          }}
        >
          查看明细 →
        </button>
      </div>
    </article>
  );
}

/**
 * HistoryView — past cleanups with reversibility. Read-only: it renders facts
 * the backend's history store reports; undo is a separate explicit action.
 */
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
  if (loading) {
    return (
      <div className="empty-state" role="status">
        正在读取历史…
      </div>
    );
  }
  if (err) {
    return (
      <div className="empty-state err">
        <p>读取历史失败：{err}</p>
        <button className="btn" onClick={onReload}>
          重试
        </button>
      </div>
    );
  }
  if (!records || records.length === 0) {
    return (
      <div className="empty-state">
        <p>还没有清理记录。</p>
        <p className="hint">
          每次清理都会记录在这里，可撤销的项会标注剩余时间。
        </p>
        <button className="btn" onClick={onReload}>
          刷新
        </button>
      </div>
    );
  }
  return (
    <div className="hist">
      {records.map((r) => (
        <div className="hist-row" key={r.id}>
          <div className="hist-s">
            <span className="val">{humanSize(r.reclaimed)}</span>
            <span className="cnt">
              {r.moved} 项{r.failed > 0 ? ` · ${r.failed} 失败` : ""}
            </span>
          </div>
          <div className="hist-d">
            <div>{fmtTime(r.at)}</div>
            {r.reversible ? (
              <span className="chip" title={r.reversibleUntil}>
                可撤销
              </span>
            ) : (
              <span className="chip chip-orphan">已过期</span>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}

/** Human-friendly local time for a RFC3339 timestamp. */
function fmtTime(iso: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return isNaN(d.getTime()) ? iso : d.toLocaleString();
}

/**
 * StorageView — a drill-down view of what is occupying space (STORAGE_MAP.md).
 * Shows the current node's children as size-proportional rows; clicking a row
 * drills in, and a breadcrumb path lets you jump back to any ancestor. The
 * backend rolls sizes up parent-ward and propagates the highest risk, so each
 * row colors by its worst-case tier (same global risk palette as the main UI).
 */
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
  if (loading) {
    return <div className="empty-state" role="status">正在统计占用…</div>;
  }
  if (err) {
    return (
      <div className="empty-state err">
        <p>统计失败：{err}</p>
        <button className="btn" onClick={onReload}>重试</button>
      </div>
    );
  }
  if (!root) {
    return <div className="empty-state"><p>没有存储数据。</p></div>;
  }

  const current = drill.length > 0 ? drill[drill.length - 1] : root;
  const children = [...current.children].sort((a, b) => b.size - a.size);
  const parentSize = current.size || 1;
  // Breadcrumb = root plus the drill path, so you can jump to any ancestor.
  const crumbs = [root, ...drill];

  return (
    <>
      <header className="ph">
        <div className="ph-t">
          <h1>{current.name}</h1>
          <p>{humanSize(current.size)} · {current.fileCount} 个文件 · 点击条目下钻</p>
        </div>
      </header>

      {/* Breadcrumb: click any ancestor to jump back to that level. */}
      <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginBottom: 12, alignItems: "center" }}>
        {crumbs.map((n, i) => (
          <span key={n.id} style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
            {i > 0 && <span style={{ color: "var(--ink-3)" }}>›</span>}
            <button
              className="btn btn-g btn-sm"
              onClick={() => setDrill(crumbs.slice(0, i + 1).slice(1))}
              style={{ opacity: i === crumbs.length - 1 ? 1 : 0.7 }}
            >
              {n.name}
            </button>
          </span>
        ))}
      </div>

      {children.length === 0 ? (
        <div className="empty-state"><p>这一层没有更深的条目。</p></div>
      ) : (
        <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
          {children.map((c) => {
            const meta = RISK_META[(c.risk as Candidate["risk"]) ?? "unknown"];
            const pct = Math.round((c.size / parentSize) * 100);
            return (
              <button
                key={c.id}
                onClick={() => setDrill([...drill, c])}
                style={{
                  display: "grid",
                  gridTemplateColumns: "1fr auto",
                  gap: 12,
                  alignItems: "center",
                  textAlign: "left",
                  background: "var(--card)",
                  border: "1px solid var(--line)",
                  borderRadius: "var(--r-md)",
                  padding: "10px 14px",
                  cursor: c.children.length > 0 ? "pointer" : "default",
                }}
              >
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 6 }}>
                    <span className={`risk ${meta.cls}`}><i />{meta.emoji}</span>
                    <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                      {c.name}
                      {c.locked && <span className="chip chip-lock">锁定</span>}
                    </span>
                  </div>
                  {/* Size-proportional bar; colored by the worst risk in the subtree. */}
                  <div style={{ height: 6, background: "var(--hover)", borderRadius: 3, overflow: "hidden" }}>
                    <div
                      style={{
                        width: `${Math.max(pct, 1)}%`,
                        height: "100%",
                        background: `var(--${meta.cls.replace("r-", "")})`,
                      }}
                    />
                  </div>
                </div>
                <div style={{ textAlign: "right" }}>
                  <div className="val">{humanSize(c.size)}</div>
                  <div className="hint">{pct}%</div>
                </div>
              </button>
            );
          })}
        </div>
      )}
    </>
  );
}

export function App() {
  const [prefs] = useState<Preferences>(DEFAULT_PREFS);
  const [candidates, setCandidates] = useState<Candidate[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  // Initial selection = backend's pre-selected safe items.
  const [selected, setSelected] = useState<Set<string>>(new Set());
  // Confirmation flow: null = closed; otherwise show the grouped confirmation.
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [cleaning, setCleaning] = useState(false);
  const [cleanDone, setCleanDone] = useState<CleanResult | null>(null);
  const [cleanErr, setCleanErr] = useState<string | null>(null);
  // Active view. The sidebar nav switches between them; the table view is the
  // flat "缓存明细" list, the agent view rolls candidates up per agent.
  const [view, setView] = useState<
    "home" | "agents" | "details" | "history" | "storage"
  >("details");
  const [agentFilter, setAgentFilter] = useState<string | null>(null);
  // Past cleanups, loaded on demand when the history view opens.
  const [history, setHistory] = useState<HistoryRecord[] | null>(null);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyErr, setHistoryErr] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    setLoading(true);
    setLoadErr(null);
    setCleanDone(null);
    try {
      const cands = await loadScan();
      setCandidates(cands);
      setSelected(new Set(cands.filter((c) => c.selected).map(keyOf)));
    } catch (e) {
      setLoadErr(e instanceof Error ? e.message : String(e));
      setCandidates([]);
      setSelected(new Set());
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  // Load past cleanups when the history view opens (lazy, read-only).
  const loadHistory = useCallback(async () => {
    const hist = backend()?.History;
    if (!hist) {
      setHistoryErr("桌面后端未就绪");
      return;
    }
    setHistoryLoading(true);
    setHistoryErr(null);
    try {
      const res = await hist();
      setHistory(res.records ?? []);
    } catch (e) {
      setHistoryErr(e instanceof Error ? e.message : String(e));
    } finally {
      setHistoryLoading(false);
    }
  }, []);

  useEffect(() => {
    if (view === "history" && history === null) void loadHistory();
  }, [view, history, loadHistory]);

  // Storage tree + current drill-down path. Loaded lazily when the view opens.
  const [storageRoot, setStorageRoot] = useState<StorageNode | null>(null);
  const [storageLoading, setStorageLoading] = useState(false);
  const [storageErr, setStorageErr] = useState<string | null>(null);
  const [drill, setDrill] = useState<StorageNode[]>([]);

  const loadStorage = useCallback(async () => {
    const fn = backend()?.Storage;
    if (!fn) {
      setStorageErr("桌面后端未就绪");
      return;
    }
    setStorageLoading(true);
    setStorageErr(null);
    try {
      setStorageRoot(await fn());
      setDrill([]);
    } catch (e) {
      setStorageErr(e instanceof Error ? e.message : String(e));
    } finally {
      setStorageLoading(false);
    }
  }, []);

  useEffect(() => {
    if (view === "storage" && storageRoot === null) void loadStorage();
  }, [view, storageRoot, loadStorage]);

  const mood = useMemo(
    () => deriveMood(candidates, selected),
    [candidates, selected],
  );
  const health = useMemo(() => healthPercent(candidates), [candidates]);
  const size = selectedSize(candidates, selected);
  const count = selectedCount(candidates, selected);
  const brk = breakdown(candidates, selected);
  // Per-agent rollup for the agents grid; recomputed only when candidates change.
  const rollups = useMemo(() => rollupByAgent(candidates), [candidates]);
  // Total reclaimable across everything (locked excluded) — drives the home hero.
  const totalReclaimable = useMemo(
    () => candidates.filter((c) => !c.locked).reduce((s, c) => s + c.size, 0),
    [candidates],
  );
  const totalSize = useMemo(
    () => candidates.reduce((s, c) => s + c.size, 0),
    [candidates],
  );

  // The items currently selected AND selectable (never locked).
  const selectedItems = useMemo(
    () => candidates.filter((c) => selected.has(keyOf(c)) && !c.locked),
    [candidates, selected],
  );
  // Sensitive/regret items the user has explicitly chosen — these need the
  // distinct acknowledgment the confirm dialog provides.
  const sensitiveSelected = useMemo(
    () =>
      selectedItems.filter((c) => c.risk === "sensitive" || c.risk === "regret")
        .length,
    [selectedItems],
  );

  /** Run the cleanup. confirm=true actually deletes; false is a dry preview. */
  const runClean = useCallback(
    async (confirm: boolean) => {
      const clean = backend()?.Clean;
      if (!clean) {
        setCleanErr("桌面后端未就绪（开发模式下无清理后端）");
        return;
      }
      setCleaning(true);
      setCleanErr(null);
      setCleanDone(null);
      try {
        const res = await clean({
          confirm,
          // Sensitive items are only included when the user has acknowledged
          // them in the confirm dialog (confirm=true). A dry preview shows them.
          allowSensitive: confirm ? true : true,
          hardDelete: false, // GUI is trash-only; hard delete needs explicit opt-in UI (not wired).
          maxEntries: 0,
          maxBytes: 0,
        });
        if (res.dryRun) {
          setConfirmOpen(true);
        } else {
          setCleanDone(res);
          setConfirmOpen(false);
          // Drop moved items from the list; resync selection.
          await refresh();
        }
      } catch (e) {
        setCleanErr(e instanceof Error ? e.message : String(e));
        setConfirmOpen(false);
      } finally {
        setCleaning(false);
      }
    },
    [refresh],
  );

  // Clicking a mini agent jumps to the agents view filtered to that agent.
  const openAgent = useCallback((id: string) => {
    setAgentFilter(id);
    setView("agents");
  }, []);

  return (
    <div
      className="app"
      data-prefs-theme={prefs.theme}
      data-prefs-accent={prefs.accent}
    >
      <aside className="sidebar">
        <nav className="nav">
          <button
            className={view === "home" ? "on" : undefined}
            onClick={() => {
              setView("home");
              setAgentFilter(null);
            }}
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
            >
              <path d="M3 10.5 12 3l9 7.5" />
              <path d="M5 9.5V21h14V9.5" />
            </svg>
            首页
          </button>
          <button
            className={view === "agents" ? "on" : undefined}
            onClick={() => {
              setView("agents");
              setAgentFilter(null);
            }}
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
            >
              <rect x="4" y="7" width="16" height="13" rx="2" />
              <path d="M12 7V4M8 4h8" />
              <circle cx="9" cy="13" r="1" />
              <circle cx="15" cy="13" r="1" />
            </svg>
            Agent <span className="badge">{rollups.length}</span>
          </button>
          <button
            className={view === "details" ? "on" : undefined}
            onClick={() => setView("details")}
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
            >
              <path d="M3 6h18M3 12h18M3 18h12" />
            </svg>
            缓存明细
          </button>
          <button
            className={view === "history" ? "on" : undefined}
            onClick={() => setView("history")}
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
            >
              <circle cx="12" cy="12" r="9" />
              <path d="M12 7v5l3 2" />
            </svg>
            历史
          </button>
          <button
            className={view === "storage" ? "on" : undefined}
            onClick={() => setView("storage")}
          >
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
              <rect x="3" y="3" width="7" height="7" />
              <rect x="14" y="3" width="7" height="7" />
              <rect x="14" y="14" width="7" height="7" />
              <rect x="3" y="14" width="7" height="7" />
            </svg>
            存储
          </button>
        </nav>

        {rollups.length > 0 && (
          <div>
            <div className="sb-h">已识别 · {rollups.length}</div>
            <div className="agents-mini">
              {rollups.map((r) => (
                <button
                  className="agm"
                  key={r.id}
                  onClick={() => openAgent(r.id)}
                >
                  <span className="agm-av" style={{ background: r.color }}>
                    {shortName(r.name)}
                  </span>
                  <span className="agm-n">{r.name}</span>
                  {r.running && (
                    <span className="chip chip-run">
                      <i />
                    </span>
                  )}
                </button>
              ))}
            </div>
          </div>
        )}

        {prefs.organism.enabled && (
          <div className="organism">
            <Organism
              health={health}
              mood={mood}
              size={110}
              onPet={() => undefined}
            />
            <div className="org-h">{health}%</div>
            <div className="org-lbl">生命体健康</div>
          </div>
        )}
      </aside>

      <main className="main">
        {view === "home" ? (
          <>
            <header className="ph">
              <div className="ph-t">
                <h1>可安全回收 {humanSize(totalReclaimable)}</h1>
                <p>共 {humanSize(totalSize)} · 保护项已锁死 · 默认移入废纸篓</p>
              </div>
            </header>
            <div className="grid">
              {rollups.map((r) => (
                <AgentCard key={r.id} r={r} onOpen={() => openAgent(r.id)} />
              ))}
            </div>
          </>
        ) : view === "agents" ? (
          <>
            <header className="ph">
              <div className="ph-t">
                <h1>
                  {agentFilter
                    ? (rollups.find((r) => r.id === agentFilter)?.name ??
                      agentFilter)
                    : "全部 Agent"}
                </h1>
                <p>
                  {agentFilter
                    ? "点击其它 agent 切换"
                    : "按 agent 查看缓存构成"}
                </p>
              </div>
              {agentFilter && (
                <button
                  className="btn btn-g btn-sm"
                  onClick={() => setAgentFilter(null)}
                >
                  ← 全部
                </button>
              )}
            </header>
            <div className="grid">
              {(agentFilter
                ? rollups.filter((r) => r.id === agentFilter)
                : rollups
              ).map((r) => (
                <AgentCard key={r.id} r={r} onOpen={() => openAgent(r.id)} />
              ))}
            </div>
          </>
        ) : (
          <header className="ph">
            <div className="ph-t">
              <h1>缓存明细</h1>
              <p>按安全分级智能预选 · 保护项锁死 · 默认移入废纸篓</p>
            </div>
          </header>
        )}

        {view === "storage" ? (
          <StorageView
            root={storageRoot}
            drill={drill}
            setDrill={setDrill}
            loading={storageLoading}
            err={storageErr}
            onReload={() => void loadStorage()}
          />
        ) : view === "history" ? (
          <HistoryView
            records={history}
            loading={historyLoading}
            err={historyErr}
            onReload={() => void loadHistory()}
          />
        ) : view === "details" ? (
          <>
            {loading ? (
              <div className="empty-state" role="status">
                正在扫描缓存…
              </div>
            ) : loadErr ? (
              <div className="empty-state err">
                <p>加载失败：{loadErr}</p>
                <button className="btn" onClick={() => void refresh()}>
                  重试
                </button>
              </div>
            ) : candidates.length === 0 ? (
              <div className="empty-state">
                <p>没有扫描数据。</p>
                <p className="hint">
                  在桌面应用中将自动扫描；开发模式下把{" "}
                  <code>sensesearch scan --pretty</code> 的输出保存为{" "}
                  <code>web/public/scan.json</code> 后刷新。
                </p>
                <button className="btn" onClick={() => void refresh()}>
                  重新加载
                </button>
              </div>
            ) : (
              <table className="tbl">
                <tbody>
                  {candidates.map((c) => {
                    const k = keyOf(c);
                    const meta = RISK_META[c.risk];
                    const isOn = selected.has(k);
                    return (
                      <tr key={k} className={c.locked ? "dis" : undefined}>
                        <td>
                          <div
                            className={`cb ${c.locked ? "lock" : isOn ? "on" : ""}`}
                            role="checkbox"
                            aria-checked={isOn}
                            aria-disabled={c.locked}
                            tabIndex={c.locked ? -1 : 0}
                            onClick={() => {
                              if (c.locked) return;
                              setSelected((prev) => {
                                const next = new Set(prev);
                                if (next.has(k)) next.delete(k);
                                else next.add(k);
                                return next;
                              });
                            }}
                          />
                        </td>
                        <td className="path">{c.displayPath}</td>
                        <td>
                          <span className={`risk ${meta.cls}`}>
                            <i />
                            {meta.emoji} {meta.label}
                          </span>
                        </td>
                        <td className="num">{humanSize(c.size)}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </>
        ) : null}

        <footer className={`abar ${count > 0 ? "show" : ""}`}>
          <span className="lbl">已选</span>
          <span className="val">{humanSize(size)}</span>
          <span className="cnt">
            {count} 项 · 🟢{brk.safe} · 🟡🔴{brk.cautious} · ⛔锁定 {brk.locked}
          </span>
          <span className="trashn">🗑 进废纸篓 · 随时可还原</span>
          <button
            className="btn primary"
            disabled={count === 0 || cleaning}
            onClick={() => void runClean(false)}
          >
            清理所选
          </button>
        </footer>

        {cleanErr && (
          <div className="empty-state err" role="alert">
            <p>清理失败：{cleanErr}</p>
          </div>
        )}

        {confirmOpen && (
          <div
            className="ov"
            role="dialog"
            aria-modal="true"
            aria-label="确认清理"
          >
            <div className="modal">
              <h2>
                确认清理 {count} 项 · {humanSize(size)}
              </h2>
              <p className="hint">
                🗑 进废纸篓 · 可撤销 · 保留 30 天 · 绝不硬删
              </p>
              {sensitiveSelected > 0 && (
                <p className="hint err">
                  ⚠️ 其中含 {sensitiveSelected}{" "}
                  项敏感/后悔项（会话记录等），删除后无法找回，请确认。
                </p>
              )}
              <ul className="grp">
                {selectedItems.slice(0, 20).map((c) => (
                  <li key={keyOf(c)}>
                    <span className={`risk ${RISK_META[c.risk].cls}`}>
                      <i /> {RISK_META[c.risk].emoji}
                    </span>{" "}
                    {c.displayPath}
                  </li>
                ))}
                {selectedItems.length > 20 && (
                  <li className="hint">…另有 {selectedItems.length - 20} 项</li>
                )}
              </ul>
              <div className="modal-actions">
                <button
                  className="btn"
                  onClick={() => setConfirmOpen(false)}
                  disabled={cleaning}
                >
                  取消
                </button>
                <button
                  className="btn primary"
                  disabled={cleaning}
                  onClick={() => void runClean(true)}
                >
                  {cleaning ? "清理中…" : "确认清理"}
                </button>
              </div>
            </div>
          </div>
        )}

        {cleanDone && (
          <div className="empty-state" role="status">
            <p>
              ✅ 已清理 {cleanDone.moved ?? 0} 项，回收{" "}
              {humanSize(cleanDone.reclaimed ?? 0)}
            </p>
            <p className="hint">{cleanDone.note}</p>
            <button className="btn" onClick={() => setCleanDone(null)}>
              知道了
            </button>
          </div>
        )}
      </main>
    </div>
  );
}
