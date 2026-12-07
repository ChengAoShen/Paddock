// The board's timeline view (CONCEPTS §3 时间线视图要排整齐): a fixed
// column of lane heads on the left (logo, name, status dot); on the right
// a time area that scrolls and zooms sideways, with a ruler whose labels
// never overlap and a "now" line. Lanes come in project segments with
// folding heads; each stretch of activity is a rounded bar (solid while
// working, an orange outline while waiting, red on error) labelled only
// when it is wide enough; team messages are thin vertical lines between
// lanes. Every row is the same height.

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Agent, Workspace } from "../mygo";
import { navigate, clock } from "../lib";
import { Icon, Mark, vendorColor } from "../ui";
import { t as tr } from "../i18n";
import { roleName } from "./board";
import { clipName } from "./canvas_nodes";

const ROW = 32, HEAD = 216, RULER = 32, MINPX = 72;
const FOLD = "paddock.timeline.fold";
const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 10080].map((m) => m * 60e3);

type Row = { kind: "seg"; key: string; title: string; n: number } | { kind: "lane"; a: Agent };

function loadFold(): Record<string, boolean> { try { return JSON.parse(localStorage.getItem(FOLD) || "{}"); } catch { return {}; } }

export function Timeline({ w, agents }: { w: Workspace; agents: Agent[] }) {
  const [fold, setFold] = useState(loadFold);
  const [ppm, setPpm] = useState(0); // pixels per millisecond; 0 until fitted
  const scroller = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(800);
  const now = Date.now();

  // Lanes: agents come sorted; a project and a tree take the place of their first agent.
  const rows = useMemo(() => {
    const taskOf = new Map(w.tasks.map((t) => [t.id, t]));
    const at = new Map(agents.map((a, i) => [a.id, i]));
    const order = new Map<string, number>();
    for (const a of agents) if (!order.has(a.task_id)) order.set(a.task_id, order.size);
    const depth = (a: Agent) => (a.role === "lead" ? 0 : a.role === "subagent" ? 2 : 1);
    const projects = [...new Set(agents.map((a) => taskOf.get(a.task_id)?.project_id ?? ""))];
    const out: Row[] = [];
    for (const pid of projects) {
      const lanes = agents.filter((a) => (taskOf.get(a.task_id)?.project_id ?? "") === pid)
        .sort((a, b) => (order.get(a.task_id) ?? 0) - (order.get(b.task_id) ?? 0) || depth(a) - depth(b) || at.get(a.id)! - at.get(b.id)!);
      out.push({ kind: "seg", key: pid, title: w.projects.find((p) => p.id === pid)?.name ?? (pid || "—"), n: lanes.length });
      if (!fold[pid]) for (const a of lanes) out.push({ kind: "lane", a });
    }
    return out;
  }, [agents, w.tasks, w.projects, fold]);

  // The time range: the earliest start in view (at most a week back) to now.
  const t0 = useMemo(() => {
    const starts = agents.flatMap((a) => [Date.parse(a.started), ...(a.timeline ?? []).map((s) => Date.parse(s.start))]).filter((x) => !isNaN(x));
    return Math.max(Math.min(now - 10 * 60e3, ...starts), now - 7 * 24 * 3600e3);
  }, [agents]);
  const t1 = now;
  const PADR = 64; // room after "now"
  const fit = () => setPpm(Math.max(1e-7, (width - HEAD - PADR) / (t1 - t0)));

  useLayoutEffect(() => {
    const el = scroller.current!;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    setWidth(el.clientWidth);
    return () => ro.disconnect();
  }, []);
  // First view: the recent stretch (the last three hours at most, from the
  // earliest start in it), at the right end; scroll or zoom out for more.
  useEffect(() => {
    if (ppm || width <= HEAD) return;
    const recent = agents.flatMap((a) => [Date.parse(a.started), ...(a.timeline ?? []).map((s) => Date.parse(s.start))]).filter((v) => v > now - 3 * 3600e3);
    const from = Math.min(now - 15 * 60e3, ...recent);
    const nk = Math.max((width - HEAD - PADR) / (t1 - t0), (width - HEAD - PADR) / (t1 - from));
    setPpm(nk);
    scrollTo.current = Infinity;
  }, [width]);
  // A scroll to make once the new zoom has rendered (Infinity: the right
  // end). In a layout effect, not requestAnimationFrame: a window in the
  // background runs no frames, and the timeline would open a day back.
  const scrollTo = useRef<number | null>(null);
  useLayoutEffect(() => {
    const el = scroller.current, v = scrollTo.current;
    if (!el || v == null) return;
    scrollTo.current = null;
    el.scrollLeft = v === Infinity ? el.scrollWidth : v;
  });
  const k = ppm || (width - HEAD - PADR) / (t1 - t0);
  const total = Math.max(width - HEAD, (t1 - t0) * k + PADR);
  const x = (ms: number) => (ms - t0) * k;

  // Zoom with ⌘/ctrl + wheel or a pinch, about the pointer.
  const zoomAt = (f: number, clientX?: number) => {
    const el = scroller.current!;
    const r = el.getBoundingClientRect();
    const px = (clientX ?? r.left + HEAD + (r.width - HEAD) / 2) - r.left - HEAD;
    const ms = t0 + (el.scrollLeft + px) / k;
    const fitK = (width - HEAD - PADR) / (t1 - t0);
    const nk = Math.min(Math.max(k * f, fitK), 2 / 1000); // at most 2px a second
    setPpm(nk);
    scrollTo.current = (ms - t0) * nk - px;
  };
  useEffect(() => {
    const el = scroller.current!;
    const wheel = (e: WheelEvent) => { if (!e.ctrlKey && !e.metaKey) return; e.preventDefault(); zoomAt(Math.exp(-e.deltaY * 0.01), e.clientX); };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  });

  // Ruler: the smallest step whose labels are at least MINPX apart.
  const step = STEPS.find((s) => s * k >= MINPX) ?? STEPS[STEPS.length - 1];
  const ticks: number[] = [];
  const offset = new Date().getTimezoneOffset() * 60e3;
  for (let tk = Math.ceil((t0 - offset) / step) * step + offset; tk <= t1 + PADR / k; tk += step) ticks.push(tk);
  const label = (ms: number) => {
    const d = new Date(ms);
    if (step >= 24 * 3600e3 || (d.getHours() === 0 && d.getMinutes() === 0)) return tr("{0}/{1}", d.getMonth() + 1, d.getDate());
    return clock(d.toISOString());
  };

  // Messages between two lanes on screen: a thin vertical line at their time.
  const laneY = new Map<string, number>();
  rows.forEach((r, i) => { if (r.kind === "lane") laneY.set(r.a.id, i * ROW + ROW / 2); });
  const msgs = w.messages.filter((m) => laneY.has(m.from) && laneY.has(m.to) && m.from !== m.to);

  const toggle = (key: string) => setFold((f) => { const n = { ...f, [key]: !f[key] }; try { localStorage.setItem(FOLD, JSON.stringify(n)); } catch { /* */ } return n; });
  const nowX = x(now);
  const height = rows.length * ROW;

  return <div class="tl2">
    <div class="tl2-scroll" ref={scroller}>
      <div class="tl2-grid" style={{ width: HEAD + total, height: RULER + height }}>
        {/* Ruler, stuck to the top; its corner stuck to the left too. */}
        <div class="tl2-ruler" style={{ width: HEAD + total }}>
          <div class="tl2-corner">{tr("{0} agents", agents.length)}</div>
          <div class="tl2-ticks" style={{ width: total }}>
            {ticks.filter((tk) => Math.abs(x(tk) - nowX) > 56).map((tk) => <span key={tk} class="tl2-tick" style={{ left: x(tk) }}><i />{label(tk)}</span>)}
            <span class="tl2-nowtag" style={{ left: nowX }}>{tr("now")}</span>
          </div>
        </div>
        <div class="tl2-rows">
          {rows.map((r, i) => r.kind === "seg"
            ? <div key={"s" + r.key} class="tl2-row seg" style={{ top: i * ROW }}>
              <button class="tl2-head seg" onClick={() => toggle(r.key)} aria-expanded={!fold[r.key]}>
                <Icon name={fold[r.key] ? "chevron.right" : "chevron.down"} size={12} />
                <Icon name="folder" size={14} /><b class="nowrap">{r.title}</b><span class="faint">{r.n}</span>
              </button>
              <div class="tl2-track" style={{ width: total }} />
            </div>
            : <Lane key={r.a.id} a={r.a} top={i * ROW} total={total} x={x} now={now} />)}
          {/* Grid lines, now, and messages over the time area. */}
          <svg class="tl2-over" style={{ left: HEAD, width: total, height }} aria-hidden="true">
            {ticks.map((tk) => <line key={tk} x1={x(tk)} x2={x(tk)} y1={0} y2={height} class="tl2-grid-l" />)}
            {msgs.map((m) => { const mx = x(Date.parse(m.time)), y1 = laneY.get(m.from)!, y2 = laneY.get(m.to)!;
              return <g key={m.id} class="tl2-msg"><title>{m.text}</title>
                <line x1={mx} x2={mx} y1={y1} y2={y2} /><circle cx={mx} cy={y1} r={2.5} /><circle cx={mx} cy={y2} r={3.5} class="to" /></g>; })}
            <line x1={nowX} x2={nowX} y1={0} y2={height} class="tl2-now" />
          </svg>
        </div>
      </div>
    </div>
    <div class="glass cv-zoom tl2-zoom">
      <button class="cv-icon" onClick={() => zoomAt(0.8)} aria-label={tr("Zoom out (⌘−)")} title={tr("Zoom out (⌘−)")}><Icon name="minus" size={14} /></button>
      <button class="cv-icon" onClick={() => zoomAt(1.25)} aria-label={tr("Zoom in (⌘+)")} title={tr("Zoom in (⌘+)")}><Icon name="plus" size={14} /></button>
      <i class="cv-sep" />
      <button class="cv-icon cv-fit" onClick={() => { fit(); if (scroller.current) scroller.current.scrollLeft = 0; }} title={tr("Fit to window (⌘0)")}>{tr("Fit")}</button>
    </div>
  </div>;
}

/** One agent's lane: its head (stuck to the left) and its bars. */
function Lane({ a, top, total, x, now }: { a: Agent; top: number; total: number; x: (ms: number) => number; now: number }) {
  const spans = a.timeline?.length ? a.timeline
    : [{ start: a.started, end: ["done", "stopped", "idle", "error"].includes(a.status) ? a.updated : undefined, kind: a.status === "waiting" ? "wait" : "tool", label: a.activity }];
  const st = a.offline ? "" : a.status;
  return <div class={"tl2-row" + (a.offline ? " offline" : "")} style={{ top, "--glow": vendorColor(a.icon) } as Record<string, string | number>}
    title={a.offline ? tr("Its machine is offline: what it did last is greyed") : undefined}>
    <button class={"tl2-head d" + (a.role === "lead" ? 0 : a.role === "subagent" ? 2 : 1)} title={roleName(a)}
      onClick={() => navigate("/session/" + (a.role === "subagent" && a.parent_id ? a.parent_id : a.id))}>
      <Mark icon={a.icon} name={a.program_name} size={20} />
      <span class="nowrap grow">{clipName(roleName(a))}</span>
      <i class={"dot " + st} />
    </button>
    <div class="tl2-track" style={{ width: total }}>
      {spans.map((s, i) => {
        const l = x(Date.parse(s.start)), r = x(s.end ? Date.parse(s.end) : now), wpx = Math.max(4, r - l);
        const last = i === spans.length - 1;
        const kind = last && a.status === "error" ? "err" : s.kind === "wait" ? "wait" : s.kind;
        return <div key={i} class={"tl2-bar " + kind} style={{ left: l, width: wpx }} title={[s.label, clock(s.start)].filter(Boolean).join(" · ")}>
          {wpx >= 56 && s.label ? <span class="nowrap">{s.label}</span> : null}
        </div>;
      })}
    </div>
  </div>;
}
