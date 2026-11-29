/**
 * App.tsx — root shell for the SenseScrub GUI (M2).
 *
 * This is the scaffold that carries the design system: it applies the
 * personalization attributes (theme/accent/mood) to <html> and hosts the
 * sidebar + main views. The detailed views are filled in during M2; this file
 * establishes the structure and the preferences-driven theming contract.
 *
 * Backend access goes through a thin binding layer; when running under `vite`
 * dev (no Wails backend), it falls back to a synthetic fixture so the UI is
 * previewable in a plain browser.
 */
import { useMemo, useState } from "react";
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
import type { Candidate, Preferences } from "@/types";
import { RISK_META } from "@/types";
import { FIXTURE_CANDIDATES } from "@/fixture";

const DEFAULT_PREFS: Preferences = {
  theme: "dusk",
  accent: "coral",
  voice: "playful",
  organism: { enabled: true, reducedMotion: "auto" },
  defaultSelection: "safe",
  deleteMode: "trash",
  trashRetentionDays: 30,
};

export function App() {
  const [prefs] = useState<Preferences>(DEFAULT_PREFS);
  const [candidates] = useState<Candidate[]>(FIXTURE_CANDIDATES);
  // Initial selection = backend's pre-selected safe items.
  const [selected, setSelected] = useState<Set<string>>(
    () =>
      new Set(FIXTURE_CANDIDATES.filter((c) => c.selected).map(keyOf)),
  );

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
