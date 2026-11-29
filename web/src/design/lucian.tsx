/**
 * Lucian UX/UI Prompt elements — #152 / #097 / #472 / #201 / #238
 * MIT License (c) 2026 Seokwoooo · https://lucianlabs.dev/uxui-prompt
 *
 * React ports. All five widgets are read-only: they receive props, animate
 * themselves, and never mutate disk state. Timers and rAF loops are cleaned up
 * on unmount so React StrictMode double-mount stays safe.
 */
import { useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties } from "react";
import { humanSize } from "@/store";

type Format = (value: number) => string;

function useReducedMotion(): { current: boolean } {
  const ref = useRef(false);
  useEffect(() => {
    ref.current =
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  }, []);
  return ref;
}

/* ---------------------------------------------------------------- #152 --- */
export type LucianTreeNode = {
  id: string;
  name: string;
  size: number;
  color: string;
  children?: LucianTreeNode[];
};

export function LucianTreemap({
  root,
  format = humanSize,
}: {
  root: LucianTreeNode;
  format?: Format;
}) {
  const [folder, setFolder] = useState<LucianTreeNode | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  const source = (folder?.children?.length ? folder.children : folder ? [] : root.children) ?? [];
  const tiles = useMemo(() => {
    const sorted = [...source].sort((a, b) => b.size - a.size);
    if (sorted.length <= 3) return sorted;
    const rest = sorted.slice(2);
    return [
      ...sorted.slice(0, 2),
      {
        id: "__rest",
        name: `其他 ${rest.length} 项`,
        size: rest.reduce((s, n) => s + n.size, 0),
        color: "var(--muted)",
      },
    ];
  }, [source]);
  const selected = tiles.find((t) => t.id === picked) ?? null;

  return (
    <div className="ux u152">
      <div className="path" aria-live="polite">
        <button
          type="button"
          className="back"
          aria-label="返回上一级"
          title="返回上一级"
          disabled={!folder}
          onClick={() => { setFolder(null); setPicked(null); }}
        >
          ↖
        </button>
        <span className="truncate">{folder ? `${root.name} / ${folder.name}` : root.name}</span>
      </div>
      <div className={`map ${folder ? "zoom" : ""}`}>
        {tiles.map((tile) => (
          <button
            key={tile.id}
            type="button"
            style={{ background: tile.color }}
            aria-pressed={picked === tile.id}
            title={`${tile.name} · ${format(tile.size)}`}
            onClick={() => {
              if ((tile.children?.length ?? 0) > 0) {
                setFolder(tile);
                setPicked(null);
              } else {
                setPicked(picked === tile.id ? null : tile.id);
              }
            }}
          >
            <span className="truncate">{tile.name}</span>
            <small>{format(tile.size)}</small>
          </button>
        ))}
        {tiles.length === 0 && <span className="text-xs text-muted">这一层没有条目</span>}
      </div>
      <div className="status">
        {selected ? `已选中 ${selected.name} · ${format(selected.size)}` : "点击方块进入目录或选中条目"}
      </div>
    </div>
  );
}

/* ---------------------------------------------------------------- #097 --- */
export type LucianSlice = { label: string; value: number; color: string };

export function LucianDonut({
  data,
  format = humanSize,
  onSelect,
}: {
  data: LucianSlice[];
  format?: Format;
  onSelect?: (index: number) => void;
}) {
  const [on, setOn] = useState<boolean[]>(() => data.map(() => true));
  const [act, setAct] = useState(-1);
  const [fr, setFr] = useState<number[]>(() => data.map(() => (data.length ? 1 / data.length : 0)));
  const [shown, setShown] = useState(0);
  const frRef = useRef(fr);
  const shownRef = useRef(0);
  const countRef = useRef(0);
  const dataRef = useRef(data);
  dataRef.current = data;
  const reduced = useReducedMotion();
  const sig = data.map((d) => `${d.label}:${d.value}:${d.color}`).join("|");

  useEffect(() => { setOn(dataRef.current.map(() => true)); }, [sig]);

  useEffect(() => {
    const source = dataRef.current;
    const total = source.reduce((s, d, i) => s + (on[i] ? d.value : 0), 0) || 1;
    const target = source.map((d, i) => (on[i] ? d.value / total : 0));
    const from = frRef.current.slice();
    const t0 = performance.now();
    const dur = reduced.current ? 1 : 520;
    let id = 0;
    const step = (now: number) => {
      const k = Math.min(1, (now - t0) / dur);
      const e = k < 0.5 ? 4 * k * k * k : 1 - Math.pow(-2 * k + 2, 3) / 2;
      const next = from.map((v, i) => v + (target[i] - v) * e);
      frRef.current = next;
      setFr(next);
      if (k < 1) id = requestAnimationFrame(step);
    };
    id = requestAnimationFrame(step);
    return () => cancelAnimationFrame(id);
  }, [on, sig, reduced]);

  useEffect(() => {
    const to = dataRef.current.reduce((s, d, i) => s + (on[i] ? d.value : 0), 0);
    const from = shownRef.current;
    const t0 = performance.now();
    const dur = reduced.current ? 1 : 500;
    const my = ++countRef.current;
    let id = 0;
    const step = (now: number) => {
      if (my !== countRef.current) return;
      const k = Math.min(1, (now - t0) / dur);
      const e = 1 - Math.pow(1 - k, 3);
      const v = from + (to - from) * e;
      shownRef.current = v;
      setShown(v);
      if (k < 1) id = requestAnimationFrame(step);
    };
    id = requestAnimationFrame(step);
    return () => { cancelAnimationFrame(id); countRef.current += 1; };
  }, [on, sig, reduced]);

  const total = data.reduce((s, d) => s + d.value, 0) || 1;
  const activeTotal = data.reduce((s, d, i) => s + (on[i] ? d.value : 0), 0) || 1;
  const enabled = on.filter(Boolean).length;
  const hovered = act >= 0 && on[act] ? data[act] : null;
  const R = 48;
  const C = 2 * Math.PI * R;
  let acc = 0;
  const segs = data.map((d, i) => {
    const len = (fr[i] ?? 0) * C;
    const vis = Math.max(0, len - 2);
    const offset = -acc - 1;
    const mid = ((acc + len / 2) / C) * Math.PI * 2;
    acc += len;
    const shift = i === act && on[i] ? `translate(${(Math.cos(mid) * 5).toFixed(2)}px,${(Math.sin(mid) * 5).toFixed(2)}px)` : undefined;
    return { d, i, vis, offset, shift };
  });

  const toggle = (i: number) => {
    if (on[i] && enabled === 1) return;
    setOn((prev) => prev.map((v, k) => (k === i ? !v : v)));
    setAct(-1);
  };

  return (
    <div
      className={`ux u097 ${act >= 0 && on[act] ? "has" : ""}`}
      onPointerLeave={() => setAct(-1)}
    >
      <div className="u097-dn">
        <svg viewBox="0 0 132 132" aria-hidden="true">
          <circle className="u097-trk" cx="66" cy="66" r={R} />
          {segs.map((s) => (
            <circle
              key={s.i}
              className={`u097-sg ${s.i === act && on[s.i] ? "on" : ""}`}
              cx="66"
              cy="66"
              r={R}
              stroke={s.d.color}
              strokeDasharray={`${s.vis.toFixed(2)} ${C.toFixed(2)}`}
              strokeDashoffset={s.offset.toFixed(2)}
              style={{ transform: s.shift }}
              onPointerEnter={() => setAct(s.i)}
              onClick={() => toggle(s.i)}
            />
          ))}
        </svg>
        <div className="u097-c sw" aria-live="polite">
          <small>{hovered ? hovered.label : enabled === data.length ? "合计" : `${enabled} 项已选`}</small>
          <b>{format(hovered ? hovered.value : shown)}</b>
          <span>
            {hovered
              ? `${Math.round((hovered.value / activeTotal) * 100)}%`
              : enabled === data.length
                ? `${data.length} 个代理`
                : `共 ${format(total)}`}
          </span>
        </div>
      </div>
      <div className="u097-lg" role="group" aria-label="代理占比">
        {data.map((d, i) => (
          <button
            key={d.label}
            type="button"
            className={`u097-it ${i === act ? "on" : ""}`}
            style={{ "--c": d.color } as CSSProperties}
            aria-pressed={on[i]}
            title={`查看 ${d.label}（点击扇区可显示/隐藏）`}
            onPointerEnter={() => setAct(i)}
            onFocus={() => setAct(i)}
            onClick={() => (onSelect ? onSelect(i) : toggle(i))}
          >
            <i aria-hidden="true" />
            <span>{d.label}</span>
            <small>{format(d.value)}</small>
          </button>
        ))}
      </div>
    </div>
  );
}

/* ---------------------------------------------------------------- #472 --- */
export type LucianSegment = { label: string; value: number; color: string };

export function LucianMeter({
  title = "存储占用",
  segments,
  format = humanSize,
}: {
  title?: string;
  segments: LucianSegment[];
  format?: Format;
}) {
  const [active, setActive] = useState(-1);
  const [isIn, setIsIn] = useState(false);
  const [used, setUsed] = useState(0);
  const rootRef = useRef<HTMLDivElement>(null);
  const usedRef = useRef(0);
  const targetRef = useRef(0);
  const reduced = useReducedMotion();
  const total = segments.reduce((s, x) => s + x.value, 0);
  targetRef.current = total;
  const sig = segments.map((s) => `${s.label}:${s.value}`).join("|");

  useEffect(() => {
    const el = rootRef.current;
    if (!el) return;
    if (typeof IntersectionObserver === "undefined") { setIsIn(true); return; }
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) { setIsIn(true); io.disconnect(); }
    }, { threshold: 0.3 });
    io.observe(el);
    return () => io.disconnect();
  }, []);

  useEffect(() => {
    if (!isIn) return;
    const to = targetRef.current;
    if (reduced.current) { setUsed(to); usedRef.current = to; return; }
    const from = usedRef.current;
    const t0 = performance.now();
    let id = 0;
    const step = (now: number) => {
      const k = Math.min(1, Math.max(0, (now - t0 - 80) / 900));
      const e = 1 - Math.pow(1 - k, 3);
      const v = from + (to - from) * e;
      usedRef.current = v;
      setUsed(v);
      if (k < 1) id = requestAnimationFrame(step);
    };
    id = requestAnimationFrame(step);
    return () => cancelAnimationFrame(id);
  }, [isIn, sig, reduced]);

  return (
    <div
      ref={rootRef}
      className={`ux u472 ${isIn ? "is-in" : ""} ${active >= 0 ? "is-hl" : ""}`}
    >
      <section className="u472-c">
        <div className="u472-hd">
          <h3>{title}</h3>
          <div className="u472-sw">
            <p className="u472-us">
              <b>{format(used)}</b> / {format(total)} 已识别
            </p>
            <p className="u472-si" aria-hidden="true">
              <i style={{ background: segments[active]?.color }} />
              <span className="u472-tl">{segments[active]?.label}</span>
              <b className="u472-tv">{format(segments[active]?.value ?? 0)}</b>
              <em className="u472-tp">· {total ? Math.round(((segments[active]?.value ?? 0) / total) * 100) : 0}%</em>
            </p>
          </div>
        </div>
        <div
          className="u472-bar"
          onPointerLeave={() => setActive(-1)}
        >
          {segments.map((s, i) => (
            <span
              key={s.label}
              className={`u472-s ${active === i ? "is-on" : ""}`}
              style={{
                "--u472-i": i,
                "--u472-w": `${total ? (s.value / total) * 100 : 0}%`,
                "--u472-c": s.color,
              } as CSSProperties}
              onPointerEnter={() => setActive(i)}
            />
          ))}
        </div>
        <ul className="u472-lg">
          {segments.map((s, i) => (
            <li key={s.label}>
              <button
                type="button"
                className={active === i ? "is-on" : ""}
                style={{ "--u472-c": s.color } as CSSProperties}
                onPointerEnter={() => setActive(i)}
                onPointerLeave={() => setActive(-1)}
                onFocus={() => setActive(i)}
                onBlur={() => setActive(-1)}
                onClick={() => setActive(i)}
              >
                <i aria-hidden="true" />
                <span>{s.label}</span>
              </button>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

/** Compact #472 variant for agent cards: hover/legend share detail. */
export function LucianAgentMeter({
  segments,
  format = humanSize,
}: {
  segments: LucianSegment[];
  format?: Format;
}) {
  const [active, setActive] = useState(-1);
  const total = segments.reduce((s, x) => s + x.value, 0);
  const shown = active >= 0 ? segments[active] : null;

  return (
    <div
      className={`ux u472 u472-mini ${active >= 0 ? "is-hl" : ""}`}
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <div className="u472-hd">
        <h3>缓存构成</h3>
        <div className="u472-sw">
          <p className="u472-us">
            <b>{format(total)}</b> 占用
          </p>
          <p className="u472-si" aria-hidden="true">
            <i style={{ background: shown?.color }} />
            <span className="u472-tl">{shown?.label}</span>
            <b className="u472-tv">{format(shown?.value ?? 0)}</b>
            <em className="u472-tp">· {total ? Math.round(((shown?.value ?? 0) / total) * 100) : 0}%</em>
          </p>
        </div>
      </div>
      <div className="u472-bar" onPointerLeave={() => setActive(-1)}>
        {segments.map((s, i) => (
          <span
            key={s.label}
            className={`u472-s ${active === i ? "is-on" : ""}`}
            style={{
              "--u472-i": i,
              "--u472-w": `${total ? (s.value / total) * 100 : 0}%`,
              "--u472-c": s.color,
            } as CSSProperties}
            onPointerEnter={() => setActive(i)}
          />
        ))}
      </div>
      <ul className="u472-lg">
        {segments.map((s, i) => (
          <li key={s.label}>
            <button
              type="button"
              className={active === i ? "is-on" : ""}
              style={{ "--u472-c": s.color } as CSSProperties}
              onPointerEnter={() => setActive(i)}
              onPointerLeave={() => setActive(-1)}
              onFocus={() => setActive(i)}
              onBlur={() => setActive(-1)}
              onClick={(e) => { e.stopPropagation(); setActive(i); }}
            >
              <i aria-hidden="true" />
              <span>{s.label}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

/* ---------------------------------------------------------------- #201 --- */
const FLOW_NODES = [
  { title: "扫描缓存", sub: "只读扫描已安装代理", done: "扫描完成 · 未改动文件" },
  { title: "风险分级", sub: "按策略判定 6 级风险", done: "保护 / 敏感项已锁定" },
  { title: "生成计划", sub: "预览可回收项", done: "计划已生成 · 待确认" },
  { title: "预览结果", sub: "仅演示，不执行清理", done: "演示结束 · 未清理" },
];
const FLOW_POS = [[27.9, 20], [27.9, 41.8], [5, 69.4], [50.9, 69.4]];
const FLOW_COL = ["#F59E0B", "#8B5CF6", "#10B981", "#0EA5E9"];
const FLOW_ICO = [
  '<rect x="3" y="2" width="8" height="10" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.5"/><path d="M5 5h4M5 7.5h4M5 10h2" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>',
  '<path d="M7 1.5l1.3 3.2 3.2 1.3-3.2 1.3L7 10.5 5.7 7.3 2.5 6l3.2-1.3z" fill="currentColor"/><circle cx="11" cy="11" r="1.4" fill="currentColor"/>',
  '<path d="M3.5 9.5V6.5a3.5 3.5 0 0 1 7 0v3l1 1.5h-9z" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/><path d="M5.8 12.5h2.4" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/>',
  '<circle cx="7" cy="5" r="2.3" fill="none" stroke="currentColor" stroke-width="1.5"/><path d="M2.5 12.5c.6-2.4 2.3-3.6 4.5-3.6s3.9 1.2 4.5 3.6" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/>',
];

export function LucianFlow() {
  const rootRef = useRef<HTMLDivElement>(null);
  const timers = useRef<number[]>([]);
  const rafs = useRef<number[]>([]);
  const gen = useRef(0);
  const [running, setRunning] = useState(false);
  const [finished, setFinished] = useState(false);
  const [elapsed, setElapsed] = useState("");
  const reduced = useReducedMotion();

  useEffect(() => () => {
    gen.current += 1;
    timers.current.forEach(clearTimeout);
    rafs.current.forEach(cancelAnimationFrame);
  }, []);

  const later = (g: number, ms: number, fn: () => void) => {
    timers.current.push(window.setTimeout(() => {
      if (g === gen.current && rootRef.current?.isConnected) fn();
    }, reduced.current ? Math.min(ms, 60) : ms));
  };

  const flow = (g: number, k: number, ms: number, done: () => void) => {
    const root = rootRef.current;
    const path = root?.querySelectorAll<SVGPathElement>(".u201-cv path")[k];
    const dot = root?.querySelectorAll<SVGCircleElement>(".u201-cv circle")[k];
    if (!root || !path || !dot) { done(); return; }
    path.classList.add("is-on");
    if (reduced.current) { done(); return; }
    const length = path.getTotalLength();
    const t0 = performance.now();
    dot.style.opacity = "1";
    const step = (now: number) => {
      if (g !== gen.current) return;
      const q = Math.min(1, (now - t0) / ms);
      const e = q < 0.5 ? 2 * q * q : 1 - Math.pow(-2 * q + 2, 2) / 2;
      const pt = path.getPointAtLength(length * e);
      dot.setAttribute("cx", String(pt.x));
      dot.setAttribute("cy", String(pt.y));
      if (q < 1) rafs.current.push(requestAnimationFrame(step));
      else { dot.style.opacity = "0"; done(); }
    };
    rafs.current.push(requestAnimationFrame(step));
  };

  const stepNode = (g: number, i: number, ms: number, after: () => void) => {
    const node = rootRef.current?.querySelectorAll<HTMLElement>(".u201-nd")[i];
    if (!node) { after(); return; }
    node.classList.add("is-run");
    later(g, ms, () => {
      node.classList.remove("is-run");
      node.classList.add("is-done");
      const sub = node.querySelector(".u201-tx span");
      const time = node.querySelector(".u201-ms");
      if (sub) sub.textContent = FLOW_NODES[i].done;
      if (time) time.textContent = `${(ms / 1000).toFixed(1)} s`;
      after();
    });
  };

  const go = () => {
    const g = ++gen.current;
    const root = rootRef.current;
    if (!root) return;
    timers.current.forEach(clearTimeout);
    rafs.current.forEach(cancelAnimationFrame);
    root.querySelectorAll(".u201-nd").forEach((node, i) => {
      node.classList.remove("is-run", "is-done");
      const sub = node.querySelector(".u201-tx span");
      if (sub) sub.textContent = FLOW_NODES[i].sub;
    });
    root.querySelectorAll(".u201-cv path").forEach((p) => p.classList.remove("is-on"));
    root.querySelectorAll(".u201-cv circle").forEach((c) => { (c as SVGCircleElement).style.opacity = "0"; });
    root.querySelector(".u201-ft")?.classList.remove("is-on");
    setRunning(true);
    setFinished(false);
    const t0 = performance.now();
    stepNode(g, 0, 300, () => flow(g, 0, 520, () => stepNode(g, 1, 1100, () => {
      let left = 2;
      const end = () => {
        if (--left) return;
        setRunning(false);
        setFinished(true);
        setElapsed(`${((performance.now() - t0) / 1000).toFixed(1)} s`);
        root.querySelector(".u201-ft")?.classList.add("is-on");
      };
      flow(g, 1, 640, () => stepNode(g, 2, 500, end));
      flow(g, 2, 640, () => stepNode(g, 3, 800, end));
    })));
  };

  return (
    <div ref={rootRef} className="ux u201">
      <div className="u201-hd">
        <div>
          <b>清理流程演示</b>
          <small>不执行任何清理</small>
        </div>
        <button type="button" className="u201-run" disabled={running} onClick={go}>
          <svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 1.5l6 3.5-6 3.5z" fill="currentColor" /></svg>
          {running ? "运行中" : finished ? "再演示" : "演示"}
        </button>
      </div>
      <svg className="u201-cv" viewBox="0 0 340 340" aria-hidden="true">
        <path d="M170 112 V142" />
        <path d="M170 186 C170 214 92 206 92 236" />
        <path d="M170 186 C170 214 248 206 248 236" />
        <circle r="4" /><circle r="4" /><circle r="4" />
      </svg>
      {FLOW_NODES.map((n, i) => (
        <div
          key={n.title}
          className="u201-nd"
          role="listitem"
          style={{ left: `${FLOW_POS[i][0]}%`, top: `${FLOW_POS[i][1]}%` }}
        >
          <span className="u201-ic" style={{ background: FLOW_COL[i] }}>
            <svg viewBox="0 0 14 14" aria-hidden="true" dangerouslySetInnerHTML={{ __html: FLOW_ICO[i] }} />
          </span>
          <span className="u201-tx"><b>{n.title}</b><span>{n.sub}</span></span>
          <span className="u201-s" aria-hidden="true" />
          <em className="u201-ms" />
        </div>
      ))}
      <div className="u201-ft" role="status">{elapsed ? `演示结束 · ${elapsed} · 未清理任何文件` : ""}</div>
    </div>
  );
}

/* ---------------------------------------------------------------- #238 --- */
export type LucianUptimeRecord = { at: string; failed: number; reclaimed: number };

type Day = { key: string; label: string; records: LucianUptimeRecord[]; status: "ok" | "w" | "none" };

function dayKey(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function LucianUptime({
  records,
  format = humanSize,
}: {
  records: LucianUptimeRecord[];
  format?: Format;
}) {
  const rootRef = useRef<HTMLDivElement>(null);
  const [isIn, setIsIn] = useState(false);
  const [open, setOpen] = useState(false);
  const [tip, setTip] = useState<{ x: number; y: number; title: string; body: string } | null>(null);
  const days = useMemo<Day[]>(() => {
    const byDay = new Map<string, LucianUptimeRecord[]>();
    for (const r of records) {
      const d = new Date(r.at);
      if (isNaN(d.getTime())) continue;
      const key = dayKey(d);
      byDay.set(key, [...(byDay.get(key) ?? []), r]);
    }
    return Array.from({ length: 30 }, (_, i) => {
      const d = new Date();
      d.setHours(0, 0, 0, 0);
      d.setDate(d.getDate() - (29 - i));
      const key = dayKey(d);
      const recs = byDay.get(key) ?? [];
      const status = recs.length === 0 ? "none" : recs.some((r) => r.failed > 0) ? "w" : "ok";
      return {
        key,
        label: `${d.getMonth() + 1}/${d.getDate()}`,
        records: recs,
        status,
      };
    });
  }, [records]);
  const failed = records.filter((r) => r.failed > 0);

  useEffect(() => {
    const el = rootRef.current;
    if (!el) return;
    if (typeof IntersectionObserver === "undefined") { setIsIn(true); return; }
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) { setIsIn(true); io.disconnect(); }
    }, { threshold: 0.2 });
    io.observe(el);
    return () => io.disconnect();
  }, []);

  const hover = (clientX: number, bar: HTMLElement) => {
    const root = rootRef.current;
    if (!root) return;
    const rect = bar.getBoundingClientRect();
    const idx = Math.max(0, Math.min(29, Math.floor(((clientX - rect.left) / rect.width) * 30)));
    const day = days[idx];
    const br = bar.children[idx]?.getBoundingClientRect();
    const rr = root.getBoundingClientRect();
    if (!br) return;
    setTip({
      x: br.left + br.width / 2 - rr.left,
      y: br.top - rr.top - 4,
      title: idx === 29 ? "今天" : `${29 - idx} 天前 · ${day.label}`,
      body: day.records.length === 0
        ? "无清理记录"
        : `${day.records.length} 次清理 · 回收 ${format(day.records.reduce((s, r) => s + r.reclaimed, 0))}${day.status === "w" ? " · 有失败项" : ""}`,
    });
  };

  return (
    <div ref={rootRef} className={`ux u238 ${isIn ? "is-in" : ""}`}>
      <div className="u238-hd">
        <span className="u238-pu" aria-hidden="true" />
        <div>
          <b>{failed.length ? "近期存在失败项" : "本机运行正常"}</b>
          <small>最近 30 天 · 数据来自本机清理记录</small>
        </div>
        <span>{records.length} 次清理</span>
      </div>
      <div className="u238-ls">
        <div className={`u238-it ${open ? "is-open" : ""}`}>
          <div className="u238-tp">
            <button
              type="button"
              className="u238-nm"
              aria-expanded={open}
              onClick={() => setOpen((v) => !v)}
            >
              <svg viewBox="0 0 9 9" aria-hidden="true"><path d="M3 1.5l3 3-3 3" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" /></svg>
              <span>清理引擎</span>
            </button>
            <em>{days.filter((d) => d.status !== "none").length} / 30 天</em>
          </div>
          <div
            className="u238-bar"
            onPointerMove={(e) => hover(e.clientX, e.currentTarget)}
            onPointerLeave={() => setTip(null)}
          >
            {days.map((d) => (
              <i key={d.key} className={d.status === "w" ? "w" : d.status === "none" ? "none" : ""} />
            ))}
          </div>
          <div className="u238-ax"><span>30 天前</span><span>今天</span></div>
          <div className="u238-hx">
            <div>
              {failed.length === 0 ? (
                <p><i style={{ background: "var(--ux-success)" }} /><span>最近 30 天没有失败记录</span><small>正常</small></p>
              ) : (
                failed.slice(0, 5).map((r) => (
                  <p key={r.at}>
                    <i style={{ background: "var(--ux-warning)" }} />
                    <span>{new Date(r.at).toLocaleDateString("zh-CN")} · {r.failed} 项失败</span>
                    <small>已记录</small>
                  </p>
                ))
              )}
              <p><i style={{ background: "var(--ux-surface-3)" }} /><span>灰色柱表示当天没有清理记录</span></p>
            </div>
          </div>
        </div>
      </div>
      {tip && (
        <div className="u238-tt is-on" role="tooltip" style={{ left: tip.x, top: tip.y, transform: "translate(-50%,-100%)" }}>
          <b>{tip.title}</b><span>{tip.body}</span>
        </div>
      )}
    </div>
  );
}
