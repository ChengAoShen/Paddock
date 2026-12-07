// The board's canvas (CONCEPTS §3 "团队看板的画布交互", "看板的精致度要求"):
// one global agent map — each project a region, each task's team a tree in
// it — on a pannable, zoomable surface. Layout and sort run in a Web
// Worker (canvas_worker.ts, canvas_layout.ts); cards change detail with the
// zoom (canvas_nodes.tsx); edges are soft curves (canvas_edges.tsx). Also
// the board's filters and search (route query and a small store) and its
// top-bar controls (BoardViewSwitch, BoardFilterBar).

import { useAway } from "../vlist";
import "../canvas.css";
import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { Paddock, Shell, type Agent, type Workspace, type TeamMessage } from "../mygo";
import { navigate, ago, tokens, money, errText, workspace, can, isPhone, useRoute, useWorkspace, shortPaths } from "../lib";
import { Icon, Mark } from "../ui";
import { Dropdown } from "../dropdown";
import { AgentHoverCard } from "../treeops";
import { t as tr } from "../i18n";
import { StatePill, roleName } from "./board";
import { layout, cull, subtree, rank, type Layout, type LayoutInput, type GroupBy, type FoldBase, type Offset, type Rect, type SortMode, type Dir, type Spacing } from "./canvas_layout";
import { Edges, lineMid } from "./canvas_edges";
import { AgentCard, SummaryCard, Strip, Chip, WfCard, GroupHead, Bypass, baseKey, MachineLine, type Machine, lodOf, modelLine, nameOf, clipName, type Ctx, type Lod } from "./canvas_nodes";

export { modelLine };

// ── Preferences, kept between launches, shared by the board's views ──

export interface Prefs {
  groupBy: GroupBy; sort: SortMode; dir: Dir; spacing: Spacing; base: FoldBase;
  fold: Record<string, boolean>; pos: Record<string, Record<string, Offset>>; pinTop: string[];
  /** Bumped by Tidy up: the canvas drops its order snapshot. */
  tidyAt?: number;
}
const PREFS = "paddock.canvas.v2";
function loadPrefs(): Prefs {
  const d: Prefs = { groupBy: "project", sort: "attention", dir: "lr", spacing: "compact", base: "auto", fold: {}, pos: {}, pinTop: [] };
  try { return { ...d, ...JSON.parse(localStorage.getItem(PREFS) || "{}") }; } catch { return d; }
}
let prefsNow = loadPrefs();
const prefSubs = new Set<() => void>();
export function setPrefs(f: (p: Prefs) => Prefs) {
  prefsNow = f(prefsNow);
  try { localStorage.setItem(PREFS, JSON.stringify(prefsNow)); } catch { /* full or private */ }
  prefSubs.forEach((s) => s());
}
export function usePrefs(): Prefs {
  const [, tick] = useState(0);
  useEffect(() => { const s = () => tick((n) => n + 1); prefSubs.add(s); return () => { prefSubs.delete(s); }; }, []);
  return prefsNow;
}

// ── Search, shared by the top bar's field and the canvas ──

let searchNow = { q: "", i: 0 };
const searchSubs = new Set<() => void>();
export function setBoardSearch(p: Partial<typeof searchNow>) { searchNow = { ...searchNow, ...p }; searchSubs.forEach((s) => s()); }
function useBoardSearch() {
  const [, tick] = useState(0);
  useEffect(() => { const s = () => tick((n) => n + 1); searchSubs.add(s); return () => { searchSubs.delete(s); }; }, []);
  return searchNow;
}

// ── The board's filters, in the route query ───────────────
//   /board?view=graph|timeline|columns&project=<id>[,<id>]&status=running,waiting,error,done&agent=<program>[,…]&device=<name>[,…]

export interface BoardFilters { project: string[]; status: string[]; agent: string[]; device: string[] }
export const FILTER_KEYS = ["project", "status", "agent", "device"] as const;
const list = (q: URLSearchParams, k: string) => (q.get(k) ?? "").split(",").map((s) => s.trim()).filter(Boolean);

export function useBoardFilters(): BoardFilters {
  const r = useRoute();
  const q = r.query.toString();
  return useMemo(() => ({ project: list(r.query, "project"), status: list(r.query, "status"), agent: list(r.query, "agent"), device: list(r.query, "device") }), [q]);
}

/** setBoardQuery changes some of the board's query parameters (a history entry, so back and forward work). */
export function setBoardQuery(patch: Record<string, string | string[] | undefined>) {
  const h = location.hash.replace(/^#/, "");
  const [path, qs = ""] = h.split("?");
  const q = new URLSearchParams(qs);
  for (const [k, v] of Object.entries(patch)) {
    const s = Array.isArray(v) ? v.join(",") : v ?? "";
    if (s) q.set(k, s); else q.delete(k);
  }
  q.delete("task");
  const out = q.toString();
  navigate((path.startsWith("/board") ? path : "/board") + (out ? "?" + out.replace(/%2C/gi, ",") : ""));
}

export const anyFilter = (f: BoardFilters) => FILTER_KEYS.some((k) => f[k].length > 0);

/** What the filters keep, or undefined when there are none. */
export function filterKeep(f: BoardFilters, w: Workspace): ((a: Agent) => boolean) | undefined {
  if (!anyFilter(f)) return undefined;
  const proj = new Map(w.tasks.map((t) => [t.id, t.project_id]));
  const pending = new Set(w.approvals.map((p) => p.session_id));
  return (a: Agent) => {
    if (f.project.length && !f.project.includes(proj.get(a.task_id) ?? "")) return false;
    if (f.agent.length && !f.agent.includes(a.program)) return false;
    if (f.device.length && !f.device.includes(a.device || w.hub.name)) return false;
    if (f.status.length && !f.status.some((st) => st === "running" ? a.status === "running" || a.status === "starting"
      : st === "waiting" ? a.status === "waiting" || pending.has(a.id)
      : st === "done" ? a.status === "done" || a.status === "stopped" : a.status === st)) return false;
    return true;
  };
}

export const approvalsOf = (w: Workspace) => {
  const m = new Map<string, number>();
  for (const p of w.approvals) m.set(p.session_id, (m.get(p.session_id) ?? 0) + 1);
  return m;
};

// ── The layout engine: a Web Worker, or in place ──────────

let worker: Worker | null | undefined;
function getWorker(): Worker | null {
  if (worker !== undefined) return worker;
  try { worker = new Worker(new URL("./canvas_worker.ts", import.meta.url), { type: "module" }); worker.onerror = () => { worker = null; }; }
  catch { worker = null; }
  return worker;
}
let seq = 0;
function useLayout(inp: LayoutInput, sync: boolean): Layout {
  const prevIds = useRef<Set<string>>();
  const [L, setL] = useState<Layout>(() => { const l = layout(inp); prevIds.current = new Set(l.byId.keys()); return l; });
  const latest = useRef(0);
  useEffect(() => {
    const id = ++seq;
    latest.current = id;
    const done = (l: Layout) => { if (latest.current !== id) return; prevIds.current = new Set(l.byId.keys()); setL(l); };
    const wk = sync ? null : getWorker();
    if (!wk) { const t0 = performance.now(); done(layout(inp, prevIds.current)); stats.layoutMs = performance.now() - t0; return; }
    const t0 = performance.now();
    const on = (e: MessageEvent) => {
      if (e.data?.id !== id) return;
      wk.removeEventListener("message", on);
      stats.layoutMs = performance.now() - t0;
      if (e.data.error) { done(layout(inp, prevIds.current)); return; }
      done(e.data.L);
    };
    wk.addEventListener("message", on);
    wk.postMessage({ id, inp, prev: prevIds.current });
    return () => wk.removeEventListener("message", on);
  }, [inp]);
  return L;
}

const MINK = 0.1, MAXK = 2.5, MINIMAP_AT = 12, REORDER_MS = 3500;
const clampK = (k: number) => Math.min(MAXK, Math.max(MINK, k));
const q = (v: number, step: number) => Math.round(v / step) * step;

interface View { tx: number; ty: number; k: number }

// ── The canvas ─────────────────────────────────────────────

export function Canvas({ w, filters, phone, onClose }: { w: Workspace; filters: BoardFilters; phone?: boolean; onClose?: () => void }) {
  const prefs = usePrefs();
  const search = useBoardSearch();
  const [phoneSearch, setPhoneSearch] = useState(false);
  const [drag, setDrag] = useState<{ id: string; dx: number; dy: number } | null>(null);
  const [sheet, setSheet] = useState("");
  const [selected, setSelected] = useState("");
  const [menu, setMenu] = useState("");
  const [renaming, setRenaming] = useState("");
  const [hover, setHover] = useState<{ id: string; x: number; y: number } | null>(null);
  const hoverId = useRef("");
  hoverId.current = hover?.id ?? "";
  const [cullState, setCull] = useState<{ rect: Rect; lod: Lod } | null>(null);
  const [prevLod, setPrevLod] = useState<Lod | undefined>();
  const [order, setOrder] = useState<Record<string, number> | undefined>();
  const [vsize, setVsize] = useState({ w: 1200, h: 800 });

  const vpRef = useRef<HTMLDivElement>(null);
  const worldRef = useRef<HTMLDivElement>(null);
  const zoomRef = useRef<HTMLSpanElement>(null);
  const miniRef = useRef<HTMLCanvasElement>(null);
  const miniViewRef = useRef<HTMLDivElement>(null);
  const view = useRef<View>({ tx: 0, ty: 0, k: 1 });
  const size = useRef({ w: 0, h: 0 });
  const cullRef = useRef(cullState);
  cullRef.current = cullState;
  const pendingFocus = useRef<{ id: string; zoom?: number } | null>(null);
  const anchor = useRef<{ id: string; sx: number; sy: number } | null>(null);
  const placed = useRef(false);
  const lastInput = useRef(0);
  const motion = useMemo(() => !matchMedia("(prefers-reduced-motion: reduce)").matches, []);
  // Opening the graph (or coming back to it from another view) lays it out
  // at once and again in the worker: the cards take their places without
  // moving for the first moment, and animate only changes after that.
  const [fresh, setFresh] = useState(true);
  useEffect(() => { const t = setTimeout(() => setFresh(false), 1200); return () => clearTimeout(t); }, []);
  const away = useAway(); // no SMIL flow while away (vlist.tsx)

  const approvals = useMemo(() => approvalsOf(w), [w.approvals]);
  const keepFn = useMemo(() => filterKeep(filters, w), [filters, w.tasks, w.approvals, w.agents, w.hub.name]);
  const keep = useMemo(() => keepFn ? new Set(w.agents.filter(keepFn).map((a) => a.id)) : null, [keepFn, w.agents]);
  const nfilters = FILTER_KEYS.reduce((s, k) => s + filters[k].length, 0);

  const offsets = useMemo(() => {
    const base = prefs.pos[prefs.groupBy] ?? {};
    if (!drag) return base;
    const o = { ...base }, cur = base[drag.id] ?? { x: 0, y: 0 };
    o[drag.id] = { x: cur.x + drag.dx, y: cur.y + drag.dy };
    return o;
  }, [prefs.pos, prefs.groupBy, drag]);

  const names = useMemo(() => {
    const m: Record<string, string> = {};
    for (const a of w.agents) m["v:" + a.program] = a.program_name;
    for (const [k, l] of [["waiting", "Waiting for approval"], ["error", "Error"], ["running", "Running"], ["idle", "Idle"], ["done", "Done"]]) m["s:" + k] = tr(l);
    return m;
  }, [w.agents]);

  const input = useMemo<LayoutInput>(() => ({
    agents: w.agents, tasks: w.tasks, projects: w.projects, messages: w.messages, approvals, groupBy: prefs.groupBy, sort: prefs.sort,
    order, pinTop: prefs.pinTop, dir: prefs.dir, spacing: prefs.spacing, base: prefs.base, fold: prefs.fold, offsets, keep, hub: w.hub.name,
    view: vsize, names, workflows: (w.workflows ?? []).map((f) => ({ id: f.id, project_id: f.project_id, task_id: f.task_id, title: f.title })),
  }), [w.agents, w.tasks, w.projects, w.messages, w.workflows, approvals, prefs.groupBy, prefs.sort, order, prefs.pinTop, prefs.dir, prefs.spacing,
    prefs.base, prefs.fold, offsets, keep, w.hub.name, vsize, names]);
  const L = useLayout(input, !!drag);
  // the layout's cards now, for handlers made at an earlier render
  const nodesRef = useRef(L.nodes);
  nodesRef.current = L.nodes;
  const lastSeen = useRef<View | null>(null);

  const subCount = useMemo(() => {
    const m = new Map<string, number>();
    for (const a of w.agents) if (a.role === "subagent" && a.parent_id) m.set(a.parent_id, (m.get(a.parent_id) ?? 0) + 1);
    return m;
  }, [w.agents]);
  const lastMsg = useMemo(() => {
    const m = new Map<string, TeamMessage>();
    for (const x of w.messages) { m.set(x.from, x); if (!m.has(x.to) || m.get(x.to)!.time < x.time) m.set(x.to, x); }
    for (const x of w.messages) m.set(x.from, x); // its own words win
    return m;
  }, [w.messages]);

  // Search: agents, tasks, projects and messages.
  const hits = useMemo(() => {
    const qs = search.q.trim().toLowerCase();
    if (!qs) return [] as { id: string; group?: string }[];
    const out: { id: string; group?: string }[] = [], seen = new Set<string>();
    const add = (id: string, group?: string) => { if (!seen.has(id)) { seen.add(id); out.push({ id, group }); } };
    for (const a of w.agents) if ([a.name, a.program_name, a.model, a.activity, a.device, a.branch].some((s) => s?.toLowerCase().includes(qs))) add(a.id);
    for (const tk of w.tasks) if (tk.title.toLowerCase().includes(qs)) add("t:" + tk.id, "t:" + tk.id);
    for (const p of w.projects ?? []) if (p.name.toLowerCase().includes(qs)) add("p:" + p.id, "p:" + p.id);
    for (const m of w.messages) if (m.text.toLowerCase().includes(qs) && w.agents.some((a) => a.id === m.from)) add(m.from);
    return out;
  }, [search.q, w.agents, w.tasks, w.messages]);
  const hitSet = useMemo(() => new Set(hits.map((h) => h.id)), [hits]);

  // ── The view ──

  const visible = (): Rect => {
    const { tx, ty, k } = view.current;
    return { x: -tx / k, y: -ty / k, w: size.current.w / k, h: size.current.h / k };
  };
  // Everything in view (then the minimap has nothing to show).
  const [allInView, setAllInView] = useState(true);
  const inViewNow = () => { const v = visible(), b = L.bounds; return v.x <= b.x + 1 && v.y <= b.y + 1 && v.x + v.w >= b.x + b.w - 1 && v.y + v.h >= b.y + b.h - 1; };
  const recull = (force = false) => {
    const v = visible(), lod = lodOf(view.current.k), c = cullRef.current;
    const inside = c && v.x >= c.rect.x && v.y >= c.rect.y && v.x + v.w <= c.rect.x + c.rect.w && v.y + v.h <= c.rect.y + c.rect.h;
    if (!force && c && inside && c.lod === lod) return;
    const mx = v.w * 0.6, my = v.h * 0.6;
    const next = { rect: { x: v.x - mx, y: v.y - my, w: v.w + 2 * mx, h: v.h + 2 * my }, lod };
    if (c && c.lod !== lod) { setPrevLod(c.lod); clearTimeout(fadeTimer.current); fadeTimer.current = window.setTimeout(() => setPrevLod(undefined), 280); }
    cullRef.current = next;
    setCull(next);
  };
  const fadeTimer = useRef(0);
  // A region's head stays in view, under the toolbar, while any of its
  // region is (the world pans by transform, so CSS sticky cannot).
  const stickHeads = () => {
    const el = worldRef.current;
    if (!el) return;
    const { tx, ty, k } = view.current, top = ((phone ? 12 : 72) - ty) / k, left = (8 - tx) / k;
    el.querySelectorAll<HTMLElement>(".cv-group[data-gy]").forEach((g) => {
      const x = Number(g.dataset.gx), y = Number(g.dataset.gy), w = Number(g.dataset.gw), h = Number(g.dataset.gh);
      const head = g.firstElementChild as HTMLElement | null;
      if (!head) return;
      const dy = Math.max(0, Math.min(top - y, h - 48 / k));
      const dx = Math.max(0, Math.min(left - x, w - head.offsetWidth - 32));
      const v = dx > 0.5 || dy > 0.5 ? `translate(${dx}px, ${dy}px)` : "";
      if (head.style.transform !== v) head.style.transform = v;
      head.classList.toggle("stuck", dy > 0.5 || dx > 0.5);
    });
  };
  const apply = () => {
    // The view moves only while a card stays on screen (its middle, below
    // the panel's toolbar): the work can never be dragged off into empty
    // space and lost. A move that would show none keeps the last view.
    const ns = nodesRef.current, W = size.current.w, H = size.current.h;
    if (ns.length && W && H) {
      const v = view.current, t0 = phone ? 64 : 80, m = 24;
      const seen = ns.some((n) => {
        const cx = v.tx + (n.x + n.w / 2) * v.k, cy = v.ty + (n.y + n.h / 2) * v.k;
        return cx > m && cx < W - m && cy > t0 + m && cy < H - m;
      });
      if (seen) lastSeen.current = { ...v };
      else if (lastSeen.current) Object.assign(v, lastSeen.current);
    }
    const { tx, ty, k } = view.current, el = worldRef.current;
    if (el) {
      el.style.transform = `translate(${tx}px, ${ty}px) scale(${k})`;
      // Semantic zoom: text classes hold a readable size on screen,
      // clamp(size × k, min, max), through --k (canvas.css "Type on the canvas").
      const kk = String(q(k, 0.02));
      if (el.style.getPropertyValue("--k") !== kk) el.style.setProperty("--k", kk);
    }
    if (zoomRef.current) zoomRef.current.textContent = Math.round(k * 100) + "%";
    drawMiniView();
    miniDim();
    stickHeads();
    recull();
    const iv = inViewNow();
    setAllInView((was) => (was === iv ? was : iv));
  };
  const zoomAt = (cx: number, cy: number, k: number) => {
    const v = view.current, r = vpRef.current!.getBoundingClientRect();
    const px = cx - r.left, py = cy - r.top, nk = clampK(k);
    v.tx = px - ((px - v.tx) / v.k) * nk;
    v.ty = py - ((py - v.ty) / v.k) * nk;
    v.k = nk;
    moving();
    apply();
  };
  const anim = useRef(0);
  const animateTo = (to: View, ms = 300) => {
    cancelAnimationFrame(anim.current);
    const from = { ...view.current }, t0 = performance.now();
    if (!motion || away) ms = 0;
    const step = (now: number) => {
      const p = ms ? Math.min(1, (now - t0) / ms) : 1, e = 1 - Math.pow(1 - p, 3);
      view.current = { tx: from.tx + (to.tx - from.tx) * e, ty: from.ty + (to.ty - from.ty) * e, k: from.k + (to.k - from.k) * e };
      moving();
      apply();
      if (p < 1) anim.current = requestAnimationFrame(step);
    };
    // Away, no frames run (a callback waiting for one keeps the canvas):
    // the view moves at once.
    if (away) { step(t0); return; }
    anim.current = requestAnimationFrame(step);
  };
  useEffect(() => () => { cancelAnimationFrame(anim.current); cancelAnimationFrame(dragRaf.current); }, []);
  const top = phone ? 64 : 80; // room for the panel's own controls
  const fitView = (r: Rect, maxK = 1, minK = MINK): View => {
    // Insets: the toolbar above, the zoom control below (64 = 16 + 32 + 16).
    const W = size.current.w, H = size.current.h, m = 40, bottom = 64;
    const k = Math.max(minK, clampK(Math.min((W - 2 * m) / Math.max(r.w, 1), (H - top - bottom) / Math.max(r.h, 1), maxK)));
    return { k, tx: (W - r.w * k) / 2 - r.x * k, ty: top + Math.max(0, (H - top - bottom - r.h * k) / 2) - r.y * k };
  };
  const centerOn = (n: Rect, k = view.current.k): View => ({
    k, tx: size.current.w / 2 - (n.x + n.w / 2) * k, ty: (size.current.h + top) / 2 - (n.y + n.h / 2) * k,
  });
  /** The first view: everything, whole (the levels of detail keep it
   *  readable); nothing starts cut off at the panel's edge. */
  const firstView = (): View => fitView(L.bounds, 1);
  const fitAll = () => animateTo(fitView(L.bounds, 1));
  const zoomBy = (f: number) => { userView.current = true; const r = vpRef.current!.getBoundingClientRect(); const v = view.current; const to = clampK(v.k * f);
    const px = r.width / 2, py = r.height / 2; animateTo({ k: to, tx: px - ((px - v.tx) / v.k) * to, ty: py - ((py - v.ty) / v.k) * to }, 180); };
  const zoomTo100 = () => zoomBy(1 / view.current.k);
  // For the screenshot scripts and the debug console.
  Object.assign(stats, { hover: (id: string) => { const n = L.byId.get(id), v = view.current; if (n) setHover({ id, x: v.tx + (n.x + n.w) * v.k + 12, y: Math.max(8, v.ty + n.y * v.k) }); else setHover(null); }, focus: (id: string, k: number) => { const n = id ? L.byId.get(id) : L.nodes.find((x) => x.kind === "lead"); if (n) animateTo({ k, tx: size.current.w / 2 - (n.x + n.w / 2) * k, ty: size.current.h / 2 - (n.y + n.h / 2) * k }); }, zoom: (k: number) => zoomBy(k / view.current.k), fit: fitAll, prefs: setPrefs, layoutInfo: () => JSON.stringify({ b: L.bounds, size: size.current, view: view.current, g: L.groups.filter((g) => g.level === "region").map((g) => [g.title, g.x, g.y, g.w, g.h]) }),
    home: (k?: number) => { const f = firstView(); if (!k) return animateTo(f); const g = L.groups.find((x) => x.level === "region") ?? L.groups[0]; animateTo(g ? { k, tx: 24 - g.x * k, ty: top - g.y * k } : { ...f, k }); } });

  // Until the person moves the view, it follows the layout: the first
  // layout (from the worker) or a resize re-fits instead of keeping a
  // view made for a layout that's gone.
  const userView = useRef(false);
  useEffect(() => {
    if (!placed.current || userView.current || size.current.w === 0) return;
    view.current = firstView();
    apply();
  }, [L, vsize]);

  // Size, and the first placement.
  useLayoutEffect(() => {
    const el = vpRef.current!;
    const ro = new ResizeObserver(() => {
      size.current = { w: el.clientWidth, h: el.clientHeight };
      setVsize((v) => { const n = { w: q(el.clientWidth, 100), h: q(el.clientHeight, 100) }; return n.w === v.w && n.h === v.h ? v : n; });
      if (!placed.current && size.current.w > 0) { placed.current = true; view.current = firstView(); }
      apply();
      recull(true);
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // New filters or grouping: fit what is left.
  const firstFilter = useRef(true);
  useEffect(() => {
    if (firstFilter.current) { firstFilter.current = false; return; }
    pendingFocus.current = { id: "*" };
  }, [keep, prefs.groupBy, prefs.dir]);
  // A new sort mode applies now.
  useEffect(() => { setOrder(undefined); }, [prefs.sort, prefs.groupBy, prefs.tidyAt]);

  // After a layout: keep the anchor still, go where search asked, and
  // schedule a reorder when the sort wants one.
  const reorderTimer = useRef(0);
  useEffect(() => {
    recull(true);
    drawMini();
    if (anchor.current) {
      const a = anchor.current, n = L.byId.get(a.id);
      anchor.current = null;
      if (n) { const v = view.current; animateTo({ k: v.k, tx: v.tx + (a.sx - (v.tx + n.x * v.k)), ty: v.ty + (a.sy - (v.ty + n.y * v.k)) }, 450); }
    }
    const pf = pendingFocus.current;
    if (pf && placed.current) {
      pendingFocus.current = null;
      if (pf.id === "*") animateTo(fitView(L.bounds, 1));
      else if (pf.id.startsWith("g:")) {
        const want = pf.id.slice(2), key = L.groupByKey.has(want) ? want : L.groups.find((x) => baseKey(x.key) === want)?.key ?? want;
        const g = L.groupByKey.get(key), n = L.byId.get("sum:" + key);
        if (n) animateTo(centerOn(n, Math.max(view.current.k, 0.85)));
        else if (g) animateTo(fitView(g, 1, Math.min(0.5, view.current.k)));
      } else {
        const n = L.byId.get(pf.id);
        if (n) animateTo(centerOn(n, pf.zoom ?? Math.max(view.current.k, 0.85)));
      }
    }
    // The order the sort wants, against the one on screen.
    const want: Record<string, number> = {};
    L.desired.forEach((k, i) => { want[k] = i; });
    if (!order) { setOrder(want); return; }
    const known = L.desired.filter((k) => k in order);
    const same = known.every((k, i) => i === 0 || order[known[i - 1]] < order[k]);
    clearTimeout(reorderTimer.current);
    if (same) return;
    const tryApply = () => {
      if (Date.now() - lastInput.current < REORDER_MS || drag || renaming || menu) { reorderTimer.current = window.setTimeout(tryApply, 1000); return; }
      // Keep what the person looks at where it is.
      const id = selected || nearestCenter();
      const n = id ? L.byId.get(id) : undefined;
      if (n) { const v = view.current; anchor.current = { id, sx: v.tx + n.x * v.k, sy: v.ty + n.y * v.k }; }
      setOrder(want);
    };
    reorderTimer.current = window.setTimeout(tryApply, REORDER_MS);
  }, [L]);
  const nearestCenter = () => {
    const v = visible(), cx = v.x + v.w / 2, cy = v.y + v.h / 2;
    let best = "", d = Infinity;
    for (const n of L.nodes) {
      if (!n.agent) continue;
      const dd = Math.hypot(n.x + n.w / 2 - cx, n.y + n.h / 2 - cy);
      if (dd < d) { d = dd; best = n.id; }
    }
    return best;
  };

  // Reveal a search hit: open its region, its tree and its parent's sub-agents.
  const regionKey = (a: Agent) => {
    switch (prefs.groupBy) {
      case "project": return "p:" + (w.tasks.find((t) => t.id === a.task_id)?.project_id ?? "");
      case "device": return "d:" + (a.device || w.hub.name);
      case "vendor": return "v:" + a.program;
      case "status": return "s:" + ["waiting", "error", "running", "idle", "done"][rank(a, approvals)];
    }
  };
  const reveal = (h: { id: string; group?: string }) => {
    if (h.group) {
      const gk = h.group;
      if (gk.startsWith("p:") && prefs.groupBy !== "project") return;
      const tree = gk.startsWith("t:") ? w.agents.find((a) => a.task_id === gk.slice(2)) : undefined;
      const fold: Record<string, boolean> = { ["g:" + gk]: true };
      if (tree) fold["g:" + regionKey(tree)] = true;
      setPrefs((p) => ({ ...p, fold: { ...p.fold, ...fold } }));
      pendingFocus.current = { id: "g:" + gk };
      return;
    }
    const a = w.agents.find((x) => x.id === h.id);
    if (!a) return;
    const fold: Record<string, boolean> = { ["g:" + regionKey(a)]: true, ["g:t:" + a.task_id]: true };
    if (a.role === "subagent" && a.parent_id) fold["a:" + a.parent_id] = true;
    const need = !L.byId.has(a.id);
    pendingFocus.current = { id: a.id };
    setSelected(a.id);
    if (need) setPrefs((p) => ({ ...p, fold: { ...p.fold, ...fold } }));
    else { const n = L.byId.get(a.id)!; pendingFocus.current = null; animateTo(centerOn(n, Math.max(view.current.k, 0.85))); }
  };
  useEffect(() => { if (hits.length) reveal(hits[Math.min(search.i, hits.length - 1)]); }, [search.q, search.i]);

  // ── Input: wheel, trackpad pinch, keys ──

  useEffect(() => {
    const el = vpRef.current!;
    let gesture = false, gk0 = 1;
    const onWheel = (e: WheelEvent) => {
      if ((e.target as Element).closest?.(".cv-scroll")) return;
      e.preventDefault();
      lastInput.current = Date.now();
      userView.current = true;
      setHover(null);
      cancelAnimationFrame(anim.current);
      const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? size.current.h : 1;
      if (e.ctrlKey || e.metaKey) {
        if (gesture) return;
        const rate = e.ctrlKey && !e.metaKey ? 0.01 : 0.0025; // a pinch sends ctrl+wheel with small deltas
        zoomAt(e.clientX, e.clientY, view.current.k * Math.exp(-e.deltaY * unit * rate));
      } else {
        const v = view.current;
        v.tx -= (e.shiftKey && !e.deltaX ? e.deltaY : e.deltaX) * unit;
        v.ty -= (e.shiftKey && !e.deltaX ? 0 : e.deltaY) * unit;
        moving();
        apply();
      }
    };
    // WebKit's own pinch events.
    const onGS = (e: Event) => { e.preventDefault(); gesture = true; gk0 = view.current.k; };
    const onGC = (e: Event) => { e.preventDefault(); lastInput.current = Date.now(); const g = e as unknown as { scale: number; clientX: number; clientY: number }; zoomAt(g.clientX, g.clientY, gk0 * g.scale); };
    const onGE = (e: Event) => { e.preventDefault(); gesture = false; };
    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("gesturestart", onGS);
    el.addEventListener("gesturechange", onGC);
    el.addEventListener("gestureend", onGE);
    return () => {
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("gesturestart", onGS);
      el.removeEventListener("gesturechange", onGC);
      el.removeEventListener("gestureend", onGE);
    };
  }, []);

  const keysRef = useRef<(e: KeyboardEvent) => void>();
  keysRef.current = (e: KeyboardEvent) => {
    const mod = e.metaKey || e.ctrlKey;
    const typing = (e.target as Element)?.closest?.("input, textarea, select, [contenteditable]");
    if (mod && e.key.toLowerCase() === "f") {
      e.preventDefault();
      const top = document.querySelector<HTMLInputElement>(".cv-tsearch input");
      if (top) { top.focus(); top.select(); } else { setPhoneSearch(true); setTimeout(() => phoneInput.current?.focus(), 0); }
      return;
    }
    if (e.key === "Escape" && !typing) { setSheet(""); setSelected(""); setMenu(""); if (search.q) setBoardSearch({ q: "", i: 0 }); return; }
    if (e.key === "Enter" && !typing && selected) { act("open", selected); return; }
    if (!mod || typing) return;
    if (e.key === "=" || e.key === "+") { e.preventDefault(); zoomBy(1.25); }
    else if (e.key === "-" || e.key === "_") { e.preventDefault(); zoomBy(0.8); }
    else if (e.key === "0") { e.preventDefault(); fitAll(); }
    else if (e.key === "1") { e.preventDefault(); zoomTo100(); }
  };
  useEffect(() => {
    const f = (e: KeyboardEvent) => keysRef.current?.(e);
    window.addEventListener("keydown", f);
    return () => window.removeEventListener("keydown", f);
  }, []);
  const phoneInput = useRef<HTMLInputElement>(null);

  // will-change only while moving: a still layer re-rasterizes sharp.
  const moveTimer = useRef(0);
  const moving = () => {
    worldRef.current?.classList.add("cv-moving");
    clearTimeout(moveTimer.current);
    moveTimer.current = window.setTimeout(() => worldRef.current?.classList.remove("cv-moving"), 160);
  };

  // ── Input: pointers (pan, pinch, drag nodes, taps) ──

  const ptrs = useRef(new Map<number, { x: number; y: number }>());
  const g = useRef<{ mode: "pan" | "pinch" | "drag" | ""; x0: number; y0: number; tx0: number; ty0: number; k0: number; d0: number; wx: number; wy: number; node: string; rename: string; moved: boolean }>(
    { mode: "", x0: 0, y0: 0, tx0: 0, ty0: 0, k0: 1, d0: 1, wx: 0, wy: 0, node: "", rename: "", moved: false });
  const lastTap = useRef<{ t: number; id: string } | null>(null);
  const dragRaf = useRef(0);
  const hoverTimer = useRef(0);

  const startPan = (x: number, y: number) => {
    const s = g.current, v = view.current;
    Object.assign(s, { mode: "pan", x0: x, y0: y, tx0: v.tx, ty0: v.ty });
  };
  const startPinch = () => {
    const [a, b] = [...ptrs.current.values()], s = g.current, v = view.current, r = vpRef.current!.getBoundingClientRect();
    const cx = (a.x + b.x) / 2 - r.left, cy = (a.y + b.y) / 2 - r.top;
    Object.assign(s, { mode: "pinch", d0: Math.hypot(a.x - b.x, a.y - b.y) || 1, k0: v.k, wx: (cx - v.tx) / v.k, wy: (cy - v.ty) / v.k, moved: true });
  };
  const onPointerDown = (e: PointerEvent) => {
    const tgt = e.target as Element;
    lastInput.current = Date.now();
    clearTimeout(hoverTimer.current); setHover(null);
    if (tgt.closest(".cv-ui, button, select, input, a, .cv-menu, .wfmenu, .dd, .ddmenu")) return;
    if (e.button !== 0 && e.pointerType === "mouse") return;
    cancelAnimationFrame(anim.current);
    if (menu) setMenu("");
    vpRef.current!.setPointerCapture(e.pointerId);
    ptrs.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (ptrs.current.size === 2) { startPinch(); return; }
    if (ptrs.current.size > 2) return;
    const nodeEl = tgt.closest("[data-node]") as HTMLElement | null;
    const id = nodeEl?.dataset.node ?? "";
    const s = g.current;
    s.node = id; s.moved = false;
    s.rename = (tgt.closest("[data-rename]") as HTMLElement | null)?.dataset.rename ?? "";
    startPan(e.clientX, e.clientY);
    if (id && e.pointerType !== "touch" && !phone && L.byId.get(id)?.agent) s.mode = "drag";
  };
  const onPointerMove = (e: PointerEvent) => {
    if (!ptrs.current.has(e.pointerId)) return;
    ptrs.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    lastInput.current = Date.now();
    const s = g.current, v = view.current;
    if (s.mode === "pinch" && ptrs.current.size >= 2) {
      const [a, b] = [...ptrs.current.values()], r = vpRef.current!.getBoundingClientRect();
      const cx = (a.x + b.x) / 2 - r.left, cy = (a.y + b.y) / 2 - r.top;
      userView.current = true;
      v.k = clampK(s.k0 * Math.hypot(a.x - b.x, a.y - b.y) / s.d0);
      v.tx = cx - s.wx * v.k; v.ty = cy - s.wy * v.k;
      moving(); apply();
      return;
    }
    const dx = e.clientX - s.x0, dy = e.clientY - s.y0;
    if (!s.moved && Math.hypot(dx, dy) > 4) { s.moved = true; userView.current = true; }
    if (!s.moved) return;
    if (s.mode === "pan") { v.tx = s.tx0 + dx; v.ty = s.ty0 + dy; moving(); apply(); }
    else if (s.mode === "drag") {
      cancelAnimationFrame(dragRaf.current);
      dragRaf.current = requestAnimationFrame(() => setDrag({ id: s.node, dx: dx / v.k, dy: dy / v.k }));
    }
  };
  const onPointerUp = (e: PointerEvent) => {
    if (!ptrs.current.delete(e.pointerId)) return;
    const s = g.current;
    if (s.mode === "pinch") {
      if (ptrs.current.size === 1) { const [p] = [...ptrs.current.values()]; startPan(p.x, p.y); s.moved = true; }
      else if (!ptrs.current.size) s.mode = "";
      return;
    }
    if (ptrs.current.size) return;
    if (s.mode === "drag" && s.moved) {
      cancelAnimationFrame(dragRaf.current);
      const v = view.current, dx = (e.clientX - s.x0) / v.k, dy = (e.clientY - s.y0) / v.k, id = s.node;
      setPrefs((p) => {
        const pos = { ...(p.pos[p.groupBy] ?? {}) }, cur = pos[id] ?? { x: 0, y: 0 };
        pos[id] = { x: cur.x + dx, y: cur.y + dy };
        return { ...p, pos: { ...p.pos, [p.groupBy]: pos } };
      });
      setDrag(null);
    } else if (!s.moved && e.type === "pointerup") tap(s.node, s.rename, e.clientX, e.clientY);
    s.mode = "";
  };
  const openTimer = useRef(0);
  useEffect(() => () => clearTimeout(openTimer.current), []);
  const tap = (id: string, rename: string, x: number, y: number) => {
    const now = Date.now(), lt = lastTap.current;
    if (lt && now - lt.t < 320 && lt.id === id) {
      lastTap.current = null;
      clearTimeout(openTimer.current); // a double click zooms or renames instead of opening
      if (rename && !phone && lodOf(view.current.k) !== "far") { setRenaming(rename); return; }
      const n = id ? L.byId.get(id) : undefined;
      if (n) animateTo(centerOn(n, view.current.k < 1.15 ? 1.4 : Math.min(MAXK, view.current.k * 1.4)));
      else { const v = view.current, r = vpRef.current!.getBoundingClientRect(), to = clampK(v.k * 1.6), px = x - r.left, py = y - r.top;
        animateTo({ k: to, tx: px - ((px - v.tx) / v.k) * to, ty: py - ((py - v.ty) / v.k) * to }, 220); }
      return;
    }
    lastTap.current = { t: now, id };
    const n = id ? L.byId.get(id) : undefined;
    if (!n?.agent) { setSelected(""); setSheet(""); return; }
    setSelected(n.agent.id);
    if (phone || isPhone()) { setSheet(n.agent.id); return; }
    // A click opens the agent's conversation, once it is clear no second
    // click follows
    const aid = n.agent.id;
    clearTimeout(openTimer.current);
    openTimer.current = window.setTimeout(() => act("open", aid), 330);
  };
  // The hover card, after a moment on a card.
  const onOver = (e: PointerEvent) => {
    if (e.pointerType === "touch" || g.current.mode) return;
    const el = (e.target as Element).closest("[data-node]") as HTMLElement | null;
    const id = el?.dataset.node;
    if (!id || hover?.id === id) return;
    clearTimeout(hoverTimer.current);
    hoverTimer.current = window.setTimeout(() => {
      const n = L.byId.get(id), v = view.current;
      if (!n?.agent || lodOf(v.k) === "near" && !n.agent) return;
      const x1 = v.tx + (n.x + n.w) * v.k + 12, y = Math.max(8, v.ty + n.y * v.k);
      const x = x1 + 292 > size.current.w ? v.tx + n.x * v.k - 292 : x1;
      setHover({ id, x, y: Math.min(y, size.current.h - 220) });
    }, 550);
  };
  const onOut = (e: PointerEvent) => {
    const to = (e.relatedTarget as Element | null)?.closest?.("[data-node]") as HTMLElement | null;
    const from = (e.target as Element).closest("[data-node]") as HTMLElement | null;
    if (to && from && to === from) return;
    clearTimeout(hoverTimer.current);
    if (hover) setHover(null);
  };

  // ── Minimap ──

  // The minimap steps back (fades, lets clicks through) while the hovered
  // or selected card lies under it, so it never hides what you point at.
  const miniDim = () => {
    const m = vpRef.current?.querySelector(".cv-mini") as HTMLElement | null;
    if (!m) return;
    const ids = [hoverId.current, selected].filter(Boolean);
    const r = m.getBoundingClientRect();
    const under = ids.some((id) => {
      const n = vpRef.current!.querySelector(`[data-node="${CSS.escape(id)}"]`);
      const b = n?.getBoundingClientRect();
      return !!b && b.right > r.left - 8 && b.left < r.right + 8 && b.bottom > r.top - 8 && b.top < r.bottom + 8;
    });
    m.classList.toggle("dim", under);
  };

  // Only when there's somewhere to go: many agents, not all in view.
  const showMini = L.nodes.filter((n) => n.agent).length >= MINIMAP_AT && !allInView;
  const miniScale = () => {
    const c = miniRef.current, b = L.bounds;
    if (!c) return null;
    const s = Math.min(c.width / (b.w + 200), c.height / (b.h + 200));
    return { s, ox: (c.width - b.w * s) / 2 - b.x * s, oy: (c.height - b.h * s) / 2 - b.y * s };
  };
  const drawMini = () => {
    const c = miniRef.current, m = miniScale();
    if (!c || !m) return;
    const ctx = c.getContext("2d")!, css = getComputedStyle(c);
    const col = (v: string) => css.getPropertyValue(v).trim() || "gray";
    const color: Record<string, string> = { running: col("--green"), starting: col("--green"), waiting: col("--orange"), error: col("--red") };
    ctx.clearRect(0, 0, c.width, c.height);
    ctx.fillStyle = col("--hairline");
    for (const gr of L.groups) if (!gr.collapsed && gr.level === "region") ctx.fillRect(m.ox + gr.x * m.s, m.oy + gr.y * m.s, gr.w * m.s, gr.h * m.s);
    for (const n of L.nodes) {
      const a = n.agent;
      ctx.fillStyle = n.kind === "summary" || n.kind === "strip" ? col("--accent") : a ? (approvals.get(a.id) ? color.waiting : color[a.status] ?? col("--gray")) : col("--dash");
      ctx.fillRect(m.ox + n.x * m.s, m.oy + n.y * m.s, Math.max(2, n.w * m.s), Math.max(2, n.h * m.s));
    }
    drawMiniView();
  };
  const drawMiniView = () => {
    const el = miniViewRef.current, m = miniScale();
    if (!el || !m) return;
    const v = visible(), d = miniRef.current!.width / (miniRef.current!.clientWidth || 180);
    const x = Math.max(0, (m.ox + v.x * m.s) / d), y = Math.max(0, (m.oy + v.y * m.s) / d);
    el.style.transform = `translate(${x}px, ${y}px)`;
    el.style.width = Math.min(180 - x, (v.w * m.s) / d) + "px";
    el.style.height = Math.min(112 - y, (v.h * m.s) / d) + "px";
  };
  useEffect(() => { drawMini(); }, [showMini]);
  useEffect(() => { miniDim(); }, [hover?.id, selected, showMini]);
  const miniJump = (e: PointerEvent) => {
    const c = miniRef.current!, m = miniScale()!, r = c.getBoundingClientRect();
    const px = ((e.clientX - r.left) / r.width) * c.width, py = ((e.clientY - r.top) / r.height) * c.height;
    const wx = (px - m.ox) / m.s, wy = (py - m.oy) / m.s, v = view.current;
    v.tx = size.current.w / 2 - wx * v.k; v.ty = size.current.h / 2 - wy * v.k;
    lastInput.current = Date.now();
    apply();
  };

  // ── Actions ──

  const setFold = (key: string, open: boolean) => setPrefs((p) => ({ ...p, fold: { ...p.fold, [key]: open } }));
  const revoke = async (id: string) => {
    try { await Paddock.setMode(id, "ask", 0); workspace.refresh(); } catch (e) { alert(errText(e)); }
  };
  const act: Ctx["onAct"] = async (what, id) => {
    setMenu("");
    const a = w.agents.find((x) => x.id === id);
    try {
      switch (what) {
        case "open": if (a) navigate("/session/" + (a.role === "subagent" && a.parent_id ? a.parent_id : a.id)); break;
        case "fork": { const nid = await Paddock.fork(id, {}); workspace.refresh(); if (nid) navigate("/session/" + nid); break; }
        case "terminal": await Shell.openTerminal(id); break;
        case "stop": await Paddock.control(id, "stop"); workspace.refresh(); break;
        case "resume": await Paddock.control(id, "resume"); workspace.refresh(); break;
        case "rename": setRenaming(id); break;
        case "only": { const p = a && w.tasks.find((t) => t.id === a.task_id)?.project_id; if (p) setBoardQuery({ project: p }); break; }
        case "pin": setPrefs((p) => ({ ...p, pinTop: p.pinTop.includes(id) ? p.pinTop.filter((x) => x !== id) : [id, ...p.pinTop] })); setOrder(undefined); break;
      }
    } catch (e) { alert(errText(e)); }
  };
  const rename = async (id: string, name: string | null) => {
    setRenaming("");
    const a = w.agents.find((x) => x.id === id);
    const v = name?.trim();
    if (!a || !v || v === a.name) return;
    try { await Paddock.renameAgent(id, v); workspace.refresh(); } catch (e) { alert(errText(e)); }
  };
  // Machines: a colour slot each (this one first), online state, the device.
  const machines = useMemo(() => {
    const names = [w.hub.name, ...w.devices.filter((d) => !["phone", "desktop"].includes(d.kind)).map((d) => d.name), ...w.agents.map((a) => a.device || w.hub.name)];
    const slot = new Map<string, number>();
    for (const n of names) if (n && !slot.has(n)) slot.set(n, slot.size % 6);
    const dev = new Map(w.devices.map((d) => [d.name, d]));
    const used = new Set(w.agents.map((a) => a.device || w.hub.name));
    return { slot, dev, multi: used.size > 1 };
  }, [w.devices, w.agents, w.hub.name]);
  const machine = (a: Agent): Machine => {
    const name = a.device || w.hub.name, d = machines.dev.get(name);
    return { name, slot: machines.slot.get(name) ?? 0, dev: d, online: !a.offline && (d ? d.online : true) };
  };
  const canFull = can(w, "full");
  const ctx: Ctx = { w, approvals, lastMsg, subCount, canFull, renaming, onRename: rename, onRevoke: revoke, onFold: setFold, onAct: act, pinTop: prefs.pinTop, machine, multi: machines.multi && prefs.groupBy !== "device" };

  // ── Render ──

  const c = cullState ? cull(L, cullState.rect) : { nodes: [], edges: [], lines: [], labels: [], groups: [] };
  const lod = cullState?.lod ?? "normal";
  const words = lod === "near"; // message chips and dispatch labels: the near level only
  stats.rendered = c.nodes.length; stats.total = L.nodes.length;
  const many = c.nodes.length > 40;
  const searching = hits.length > 0;
  const dragIds = drag ? new Set(subtree(L, drag.id)) : null;
  const sheetAgent = sheet ? w.agents.find((a) => a.id === sheet) : undefined;
  const hoverAgent = hover && !drag ? w.agents.find((a) => a.id === hover.id) : undefined;

  return <div ref={vpRef} class={"cv" + (phone ? " cv-phone" : "")} onPointerDown={onPointerDown} onPointerMove={onPointerMove}
    onPointerUp={onPointerUp} onPointerCancel={onPointerUp} onPointerOver={onOver} onPointerOut={onOut} aria-label={tr("Agent graph")}>
    <div ref={worldRef} class={"cv-world lod-" + lod + (many ? " cv-many" : "") + (drag ? " cv-dragging" : "") + (motion && !fresh ? "" : " cv-still")}>
      {c.groups.map((gr) => <GroupHead key={gr.key} g={gr} ctx={ctx} region={prefs.groupBy} hit={hitSet.has(baseKey(gr.key))} />)}
      <Edges edges={c.edges} lines={lod !== "far" ? c.lines : []} instant={!!drag} motion={motion && !away && !fresh} far={lod === "far"} />
      {words && c.lines.map((l) => { const [mx, my] = lineMid(l);
        return <div key={"c" + l.id} class="glass linechip cv-msg" title={l.text} style={{ transform: `translate(${mx}px, ${my}px) translate(-50%, -50%)` }}>
          <b>{clipName(nameOf(w, l.from))} → {clipName(nameOf(w, l.to))}</b>{"："}{l.text}</div>; })}
      {words && c.edges.filter((e) => e.flow && e.text).map((e) =>
        <div key={"f" + e.id} class="glass linechip cv-msg" title={e.text} style={{ transform: `translate(${(e.x1 + e.x2) / 2}px, ${(e.y1 + e.y2) / 2}px) translate(-50%, -50%)` }}>
          <b>{clipName(nameOf(w, e.flow === 1 ? e.from : e.to))} → {clipName(nameOf(w, e.flow === 1 ? e.to : e.from))}</b>{"："}{e.text}</div>)}
      {words && c.labels.map((l) => <div key={l.id} class="glass linechip cv-label" style={{ transform: `translate(${l.x}px, ${l.y}px)` }}>{tr("Dispatched {0} subtasks", l.n)}</div>)}
      {c.nodes.map((n) => {
        const isHit = n.agent ? hitSet.has(n.agent.id) : !!n.sum && hitSet.has(baseKey(n.sum));
        const dim = (searching && !isHit) || n.ghost;
        const cls = "cv-n k-" + n.kind + (n.isNew ? " cv-enter" : "") + (dim ? " cv-dim" : "") + (isHit ? " cv-hit" : "")
          + (dragIds?.has(n.id) ? " cv-lift" : "") + (menu === n.id ? " cv-top" : "") + (n.pinned ? " pinned" : "");
        return <div key={n.id} class={cls} data-node={n.id} style={{ transform: `translate(${n.x}px, ${n.y}px)`, width: n.w, height: n.h }}>
          {n.kind === "summary" ? <SummaryCard g={L.groupByKey.get(n.sum!)!} ctx={ctx} lod={lod} prev={prevLod} />
            : n.kind === "strip" ? <Strip g={L.groupByKey.get(n.sum!)!} ctx={ctx} region={prefs.groupBy} />
            : n.kind === "chip" ? <Chip n={n} ctx={ctx} />
            : n.kind === "wf" ? <WfCard n={n} ctx={ctx} lod={lod} />
            : <AgentCard n={n} ctx={ctx} lod={lod} prev={prevLod} selected={selected === n.id} menu={menu === n.id} setMenu={(o) => setMenu(o ? n.id : "")} />}
        </div>;
      })}
    </div>

    {L.nodes.length === 0 && <div class="cv-empty">
      <Icon name="board" size={28} />
      <b>{nfilters ? tr("No agents match the filters.") : tr("No agents yet.")}</b>
      {nfilters ? <button class="cv-btn glass" onClick={() => setBoardQuery({ project: undefined, status: undefined, agent: undefined, device: undefined })}>{tr("Clear filters")}</button>
        : <button class="cv-btn glass" onClick={() => navigate("/new")}><Icon name="plus" size={13} />{tr("New task")}</button>}
    </div>}

    {/* The panel's own controls: layout and order of this canvas. */}
    {phone && <div class="cv-ui cv-tools">
      {onClose && <button class="glass cv-btn sq" onClick={onClose} aria-label={tr("Close")}><Icon name="chevron.left" size={14} /></button>}
      {<div class={"glass cv-psearch" + (phoneSearch ? " open" : "")}>
        <button class="cv-icon" aria-label={tr("Find (⌘F)")} onClick={() => { setPhoneSearch(!phoneSearch); setBoardSearch({ q: "", i: 0 }); setTimeout(() => phoneInput.current?.focus(), 0); }}><Icon name="magnifyingglass" size={14} /></button>
        {phoneSearch && <input ref={phoneInput} value={search.q} placeholder={tr("Find agents, tasks, messages")} onInput={(e) => setBoardSearch({ q: (e.target as HTMLInputElement).value, i: 0 })} />}
      </div>}
    </div>}

    {/* Zoom and minimap, bottom right. No legend: an edge says what it is on hover. */}
    <div class="cv-ui cv-corner">
      {showMini && <div class="glass cv-mini" onPointerDown={(e) => { (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId); miniJump(e); }}
        onPointerMove={(e) => e.buttons && miniJump(e)} aria-label={tr("Minimap")}>
        <canvas ref={miniRef} width={360} height={224} />
        <div ref={miniViewRef} class="cv-miniview" />
      </div>}
      <div class="glass cv-zoom">
        <button class="cv-icon" onClick={() => zoomBy(0.8)} aria-label={tr("Zoom out (⌘−)")} title={tr("Zoom out (⌘−)")}><Icon name="minus" size={13} /></button>
        <button class="cv-pct" ref={zoomRef as never} onClick={zoomTo100} title={tr("Actual size (⌘1)")}>100%</button>
        <button class="cv-icon" onClick={() => zoomBy(1.25)} aria-label={tr("Zoom in (⌘+)")} title={tr("Zoom in (⌘+)")}><Icon name="plus" size={13} /></button>
        <i class="cv-sep" />
        <button class="cv-icon cv-fit" onClick={fitAll} title={tr("Fit to window (⌘0)")}>{tr("Fit")}</button>
      </div>
    </div>

    {hoverAgent && <div class="cv-ui cv-hoverwrap"><div class="cv-hc" style={{ transform: `translate(${hover!.x}px, ${hover!.y}px)` }}><AgentHoverCard a={hoverAgent} w={w} />{machines.multi && <MachineLine m={machine(hoverAgent)} />}</div></div>}
    {sheetAgent && <AgentSheet a={sheetAgent} w={w} n={approvals.get(sheetAgent.id) ?? 0} onClose={() => setSheet("")} canFull={canFull} onRevoke={revoke} />}
  </div>;
}

const groupWords: Record<GroupBy, string> = { project: "By project", device: "By machine", vendor: "By vendor", status: "By status" };
export const sortWords: Record<SortMode, string> = { attention: "Needs attention first", recent: "Recent activity", name: "Name", cost: "Cost", created: "Created" };
const foldWords: Record<FoldBase, string> = { open: "Expand all", closed: "Collapse all", auto: "Only active" };

/** Numbers for the benchmark and the debug console. */
export const stats: { layoutMs: number; rendered: number; total: number; [k: string]: unknown } = { layoutMs: 0, rendered: 0, total: 0 };
(globalThis as Record<string, unknown>).__paddockCanvas = stats;

// ── Phone: a node's details in a sheet ────────────────────

function AgentSheet({ a, w, n, onClose, canFull, onRevoke }: { a: Agent; w: Workspace; n: number; onClose: () => void; canFull: boolean; onRevoke: (id: string) => void }) {
  const t = w.tasks.find((x) => x.id === a.task_id);
  const open = a.role === "subagent" && a.parent_id ? a.parent_id : a.id;
  return <div class="cv-ui cv-sheetwrap" onClick={onClose}>
    <div class="glass cv-sheet" onClick={(e) => e.stopPropagation()} role="dialog" aria-label={a.name}>
      <div class="row" style={{ gap: 10 }}>
        <Mark icon={a.icon} name={a.program_name} size={34} />
        <div class="grow" style={{ minWidth: 0 }}>
          <div class="nowrap" style={{ fontWeight: 600, fontSize: 16 }}>{roleName(a)} · {a.program_name}</div>
          <div class="nowrap faint small">{modelLine(a, w)}</div>
        </div>
        <button class="cv-icon" onClick={onClose} aria-label={tr("Close")}><Icon name="xmark" size={14} /></button>
      </div>
      <div class="row wrap" style={{ gap: 6 }}>
        {n > 0 ? <span class="pill waiting">{tr("Awaiting approval · {0}", n)}</span> : <StatePill a={a} w={w} />}
        {a.mode === "bypass" && <Bypass a={a} ctx={{ canFull, onRevoke }} />}
      </div>
      {a.activity && <div class="small" title={a.activity} style={{ overflowWrap: "anywhere" }}>{shortPaths(a.activity)}</div>}
      <Kv k={tr("Task")} v={t?.title} />
      <Kv k={tr("Machine")} v={a.device} />
      <Kv k="Tokens" v={tokens(a.tokens_in + a.tokens_out)} />
      <Kv k={tr("Cost")} v={money(a.cost_usd)} />
      <button class="btn primary lg" onClick={() => navigate("/session/" + open)}>{tr("Open session")}</button>
    </div>
  </div>;
}
const Kv = ({ k, v }: { k: string; v?: ComponentChildren }) => v ? <div class="row small" style={{ gap: 8 }}><span class="faint" style={{ width: 64 }}>{k}</span><span class="nowrap grow">{v}</span></div> : null;

// ── Phone: the trees by project, folded; the graph one tap away ──

export function PhoneTasks({ w, tasks }: { w: Workspace; tasks: Workspace["tasks"] }) {
  const approvals = useMemo(() => approvalsOf(w), [w.approvals]);
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [graph, setGraph] = useState<string[] | null>(null);
  if (graph !== null) {
    return <div class="cv-phonefull"><Canvas w={w} filters={{ project: graph, status: [], agent: [], device: [] }} phone onClose={() => setGraph(null)} /></div>;
  }
  const projects = [...new Set(tasks.map((t) => t.project_id))];
  const pname = (id: string) => w.projects?.find((p) => p.id === id)?.name ?? id;
  return <div class="col" style={{ gap: 12 }}>
    {tasks.length > 0 && <button class="btn" onClick={() => setGraph([])}><Icon name="board" size={14} /> {tr("Show the graph")}</button>}
    {projects.map((pid) => <div key={pid} class="col" style={{ gap: 8 }}>
      <div class="row" style={{ minHeight: 0, paddingTop: 4 }}>
        <span class="sectlabel grow">{pname(pid)}</span>
        <button class="btn ghost sm" onClick={() => setGraph([pid])}>{tr("Graph")}</button>
      </div>
      {tasks.filter((t) => t.project_id === pid).map((t) => {
        const team = w.agents.filter((a) => a.task_id === t.id);
        const pend = team.reduce((s, a) => s + (approvals.get(a.id) ?? 0), 0);
        const cost = team.reduce((s, a) => s + (a.cost_usd || 0), 0);
        const isOpen = open[t.id] ?? false;
        return <section key={t.id} class="glass" style={{ borderRadius: "var(--r-strip)", padding: 12 }}>
          <div class="row click" onClick={() => setOpen({ ...open, [t.id]: !isOpen })} aria-expanded={isOpen}>
            <span class={"dot " + t.status} />
            <div class="grow" style={{ minWidth: 0 }}>
              <b class="nowrap" style={{ display: "block" }}>{t.title}</b>
              <span class="tiny faint">{tr("{0} agents", team.length)} · {money(cost)} · {ago(t.updated)}</span>
            </div>
            {pend > 0 && <span class="pill waiting">{tr("Awaiting approval · {0}", pend)}</span>}
            <Icon name={isOpen ? "chevron.down" : "chevron.right"} size={12} />
          </div>
          {isOpen && <div class="col" style={{ gap: 6, marginTop: 6 }}>
            {team.filter((a) => a.role !== "subagent").map((a) => <div key={a.id} class="frost row click" style={{ borderRadius: "var(--r-tile)", padding: "8px 10px" }} onClick={() => navigate("/session/" + a.id)}>
              <Mark icon={a.icon} name={a.program_name} size={24} />
              <div class="grow" style={{ minWidth: 0 }}><div class="nowrap" style={{ fontWeight: 600 }}>{roleName(a)} · {a.program_name}</div><div class="nowrap tiny faint">{a.activity}</div></div>
              {(approvals.get(a.id) ?? 0) > 0 ? <span class="pill waiting">{tr("Awaiting approval · {0}", approvals.get(a.id)!)}</span> : <StatePill a={a} w={w} />}
              {a.mode === "bypass" && <span class="pill cv-bypass">bypass</span>}
            </div>)}
          </div>}
        </section>;
      })}
    </div>)}
  </div>;
}

// ── The board's toolbar: a glass bar inside the top of its panel ──

const VIEWS = [["graph", "Graph", "board"], ["timeline", "Timeline", "chart.bar.xaxis"], ["columns", "Columns", "rectangle.split.3x1"]] as const;
const STATUSES = [["running", "Running"], ["waiting", "Waiting for approval"], ["error", "Error"], ["done", "Done"]] as const;

/** BoardBar is the board's own toolbar (CONCEPTS §3 按钮布局): the view
 *  switch on the left, the filters, group and sort in the middle, New on
 *  the right. The filters live in the route query (project, status,
 *  agent, device) and apply to all three views. */
export function BoardBar({ view }: { view: string }) {
  const w = useWorkspace();
  const f = useBoardFilters();
  const prefs = usePrefs();
  const projects = (w?.projects ?? []).map((p) => ({ value: p.id, label: p.name }));
  const programs = [...new Map((w?.agents ?? []).map((a) => [a.program, a.program_name])).entries()].map(([value, label]) => ({ value, label }));
  const devices = [...new Set([...(w?.agents ?? []).map((a) => a.device || w!.hub.name),
    ...(w?.devices ?? []).filter((d) => !["phone", "desktop"].includes(d.kind)).map((d) => d.name)])].map((d) => ({ value: d, label: d }));
  const set = (k: string) => (v: string | string[]) => setBoardQuery({ [k]: v as string[] });
  const graph = view === "graph";
  return <div class="glass cv-bar" role="toolbar" aria-label={tr("Board")}>
    <div role="tablist" aria-label={tr("View")} class="seg cv-views">
      {VIEWS.map(([v, l, ic]) => <button key={v} role="tab" aria-selected={v === view} class={v === view ? "on" : ""} title={tr(l)} aria-label={tr(l)} onClick={() => setBoardQuery({ view: v === "graph" ? undefined : v })}><Icon name={ic} size={15} /><span class="cv-vl">{tr(l)}</span></button>)}
    </div>
    <span class="cv-barsep" />
    <div class="cv-barmid">
      <Dropdown multi placeholder={tr("Project")} title={tr("Project")} value={f.project} options={projects} onChange={set("project")} />
      <Dropdown multi placeholder={tr("Status")} title={tr("Status")} value={f.status} options={STATUSES.map(([k, l]) => ({ value: k, label: tr(l) }))} onChange={set("status")} />
      <Dropdown multi placeholder={tr("Agent type")} title={tr("Agent type")} value={f.agent} options={programs} onChange={set("agent")} />
      <Dropdown multi placeholder={tr("Machine")} title={tr("Machine")} value={f.device} options={devices} onChange={set("device")} />
      {anyFilter(f) && <button class="cv-fclear" onClick={() => setBoardQuery({ project: undefined, status: undefined, agent: undefined, device: undefined })} title={tr("Clear filters")} aria-label={tr("Clear filters")}><Icon name="xmark" size={12} /></button>}
      <span class="cv-barsep" />
      <Dropdown title={tr("Sort")} value={prefs.sort} onChange={(v) => setPrefs((p) => ({ ...p, sort: v as SortMode }))}
        options={(Object.keys(sortWords) as SortMode[]).map((k) => ({ value: k, label: tr(sortWords[k]) }))} />
      {graph && <LayoutMenu />}
    </div>
    <span class="spacer" />
    <button class="btn primary cv-new" onClick={() => navigate("/new" + (f.project.length === 1 ? "?project=" + encodeURIComponent(f.project[0]) : ""))}>
      <Icon name="plus" size={14} />{tr("New team")}</button>
  </div>;
}

/** The canvas's layout options, in one glass popover: folding, spacing,
 *  direction, and lay out again. */
function LayoutMenu() {
  const prefs = usePrefs();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const down = (e: MouseEvent) => { if (ref.current && !ref.current.contains(e.target as Node) && !(e.target as Element).closest?.(".ddmenu")) setOpen(false); };
    addEventListener("mousedown", down);
    return () => removeEventListener("mousedown", down);
  }, [open]);
  const dragged = Object.keys(prefs.pos[prefs.groupBy] ?? {}).length > 0;
  return <div class="cv-lay" ref={ref}>
    <button class={"dd frost cv-laybtn" + (open ? " open" : "")} aria-expanded={open} onClick={() => setOpen(!open)} title={tr("Layout")} aria-label={tr("Layout")}>
      <Icon name="square.grid.2x2" size={15} />{dragged && <i class="cv-pdot" />}</button>
    {open && <div class="glass cv-laymenu" role="dialog" aria-label={tr("Layout")}>
      <label>{tr("Group")}</label>
      <Dropdown value={prefs.groupBy} onChange={(v) => setPrefs((p) => ({ ...p, groupBy: v as GroupBy }))}
        options={(["project", "device", "vendor", "status"] as GroupBy[]).map((k) => ({ value: k, label: tr(groupWords[k]) }))} />
      <label>{tr("Folding")}</label>
      <Dropdown value={prefs.base} onChange={(v) => quickFold(v as FoldBase)} options={(["open", "closed", "auto"] as FoldBase[]).map((k) => ({ value: k, label: tr(foldWords[k]) }))} />
      <label>{tr("Spacing")}</label>
      <div class="seg" role="group" aria-label={tr("Spacing")}>
        {(["compact", "spacious"] as Spacing[]).map((k) => <button key={k} class={prefs.spacing === k ? "on" : ""} aria-pressed={prefs.spacing === k}
          onClick={() => setPrefs((p) => ({ ...p, spacing: k }))}>{tr(k === "compact" ? "Compact" : "Spacious")}</button>)}
      </div>
      <label>{tr("Direction")}</label>
      <div class="seg" role="group" aria-label={tr("Direction")}>
        {(["lr", "tb"] as Dir[]).map((k) => <button key={k} class={prefs.dir === k ? "on" : ""} aria-pressed={prefs.dir === k}
          onClick={() => setPrefs((p) => ({ ...p, dir: k }))}>{tr(k === "lr" ? "Left to right" : "Top down")}</button>)}
      </div>
      <span />
      <button class="btn" onClick={() => { tidyBoard(); setOpen(false); }} title={tr("Lay out again and forget dragged positions")}>{tr("Tidy up")}</button>
    </div>}
  </div>;
}

/** Lay out again: forget dragged positions and the order snapshot. */
export function tidyBoard() { setPrefs((p) => ({ ...p, pos: { ...p.pos, [p.groupBy]: {} }, tidyAt: Date.now() })); }
function quickFold(base: FoldBase) {
  setPrefs((p) => ({ ...p, base, fold: Object.fromEntries(Object.entries(p.fold).filter(([k]) => k.startsWith("g:p:") || k.startsWith("g:d:"))) }));
}
