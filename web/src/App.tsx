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
} from "@/store";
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

declare global {
  interface Window {
    go?: { main?: { App?: { Scan?: ScanLoader } } };
  }
}

async function loadScan(): Promise<Candidate[]> {
  // 1) Wails binding (desktop app, M2).
  const wails = window.go?.main?.App?.Scan;
  if (wails) {
    const res = await wails();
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

export function App() {
  const [prefs] = useState<Preferences>(DEFAULT_PREFS);
  const [candidates, setCandidates] = useState<Candidate[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  // Initial selection = backend's pre-selected safe items.
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const refresh = useCallback(async () => {
    setLoading(true);
    setLoadErr(null);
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

  const mood = useMemo(() => deriveMood(candidates, selected), [candidates, selected]);
  const health = useMemo(() => healthPercent(candidates), [candidates]);
  const size = selectedSize(candidates, selected);
  const count = selectedCount(candidates, selected);
  const brk = breakdown(candidates, selected);

  return (
    <div className="app" data-prefs-theme={prefs.theme} data-prefs-accent={prefs.accent}>
      <aside className="sidebar">
        {prefs.organism.enabled && (
          <div className="organism">
            <Organism health={health} mood={mood} size={110} onPet={() => undefined} />
            <div className="org-h">{health}%</div>
            <div className="org-lbl">生命体健康</div>
          </div>
        )}
      </aside>

      <main className="main">
        <header className="ph">
          <div className="ph-t">
            <h1>缓存明细</h1>
            <p>按安全分级智能预选 · 保护项锁死 · 默认移入废纸篓</p>
          </div>
        </header>

        {loading ? (
          <div className="empty-state" role="status">正在扫描缓存…</div>
        ) : loadErr ? (
          <div className="empty-state err">
            <p>加载失败：{loadErr}</p>
            <button className="btn" onClick={() => void refresh()}>重试</button>
          </div>
        ) : candidates.length === 0 ? (
          <div className="empty-state">
            <p>没有扫描数据。</p>
            <p className="hint">在桌面应用中将自动扫描；开发模式下把 <code>sensesearch scan --pretty</code> 的输出保存为 <code>web/public/scan.json</code> 后刷新。</p>
            <button className="btn" onClick={() => void refresh()}>重新加载</button>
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

        <footer className={`abar ${count > 0 ? "show" : ""}`}>
          <span className="lbl">已选</span>
          <span className="val">{humanSize(size)}</span>
          <span className="cnt">
            {count} 项 · 🟢{brk.safe} · 🟡🔴{brk.cautious} · ⛔锁定 {brk.locked}
          </span>
          <span className="trashn">🗑 进废纸篓 · 随时可还原</span>
        </footer>
      </main>
    </div>
  );
}
