// The board canvas's layout and sort: pure functions, no DOM, so they run
// in a Web Worker (canvas_worker.ts) and in a headless benchmark.
//
// Regions (a project, a machine, a vendor or a status) hold trees — one per
// task: lead → workers → sub-agents — laid out as layered tidy trees with
// nodes of different sizes, left to right (or top down). Trees sit in rows
// inside their region; regions are packed on a skyline so no large gaps
// stay. Order follows the sort mode but only changes when the caller
// applies a new order snapshot, so the canvas doesn't jump. Manual drags
// are offsets from the automatic position that carry a node's subtree
// along; the tree's block grows to hold them, so other trees keep clear.

import type { Agent, Task } from "../mygo";

export type NodeKind = "lead" | "worker" | "sub" | "chip" | "summary" | "strip" | "wf";
export type GroupBy = "project" | "device" | "vendor" | "status";
export type SortMode = "attention" | "recent" | "name" | "cost" | "created";
export type Dir = "lr" | "tb";
export type Spacing = "compact" | "spacious";

export interface LNode {
  id: string;        // the agent id; "chip:<parent>", "sum:<group key>" or "wf:<workflow id>"
  kind: NodeKind;
  x: number; y: number; w: number; h: number;
  group: string;     // the region's key
  sum?: string;      // summary: the key of the group (region or tree) it stands for
  agent?: Agent;
  parent?: string;
  hidden?: number;   // chip: how many sub-agents (or rounds) it stands for
  rounds?: string;   // chip: stands for a loop's earlier rounds; the tree's fold key
  wf?: string;       // wf: the workflow (a schedule or trigger with no run now)
  ghost?: boolean;   // an ancestor kept for context by a filter
  pinned?: boolean;  // dragged by hand
  isNew?: boolean;   // not in the previous layout: animates in
}
/** A tree edge, parent to child, drawn as a soft curve. h: left to right.
 *  flow: the latest team message runs along it (1 parent→child, -1 back). */
export interface LEdge {
  id: string; kind: "dispatch" | "sub"; from: string; to: string; h: boolean;
  x1: number; y1: number; x2: number; y2: number; flow?: 1 | -1; time?: string; text?: string;
  /** net: the two ends run on different machines (the message goes over the network). */
  net?: boolean;
  /** cross: from a team's segment in one region to its parent in another. */
  cross?: boolean;
}
/** The latest team message between two agents not parent and child. */
export interface LLine { id: string; x1: number; y1: number; x2: number; y2: number; from: string; to: string; text: string; time: string; side: "up" | "right" | "none"; net?: boolean }
export interface LLabel { id: string; kind: "dispatch"; x: number; y: number; n: number }
/** A region or a tree in it (a task's team). */
export interface LGroup {
  key: string; level: "region" | "tree"; title: string; status: string; collapsed: boolean;
  x: number; y: number; w: number; h: number;
  agents: Agent[]; approvals: number; cost: number; taskId?: string; trees?: number; pinned?: boolean; big?: boolean;
}
export interface Rect { x: number; y: number; w: number; h: number }
export interface Layout {
  nodes: LNode[]; edges: LEdge[]; lines: LLine[]; labels: LLabel[]; groups: LGroup[];
  bounds: Rect; byId: Map<string, LNode>; groupByKey: Map<string, LGroup>;
  /** The order the sort mode wants (region and tree keys, agent ids), for
   *  the caller to apply as the next snapshot when it's a good moment. */
  desired: string[];
}

export interface Offset { x: number; y: number }
export type FoldBase = "auto" | "open" | "closed";

export interface LayoutInput {
  agents: Agent[];
  tasks: Task[];
  projects?: { id: string; name: string }[];
  messages?: { task_id: string; from: string; to: string; text: string; time: string }[];
  approvals: Map<string, number>;      // session id → pending approvals
  groupBy: GroupBy;
  sort: SortMode;
  order?: Record<string, number>;      // the applied order snapshot
  pinTop?: string[];                   // region and tree keys pinned first
  dir?: Dir;
  spacing?: Spacing;
  base: FoldBase;
  fold: Record<string, boolean>;       // "g:<group key>" or "a:<agent id>" → open
  offsets: Record<string, Offset>;     // agent id → manual offset
  keep?: Set<string> | null;           // ids the filters keep; ancestors stay as ghosts
  hub?: string;                        // this machine's name
  view?: { w: number; h: number };     // the viewport, for "bigger than a screen"
  names?: Record<string, string>;      // group-key titles (vendors, statuses), from the caller
  workflows?: { id: string; project_id: string; task_id?: string; title: string; created?: string }[];
}

export const SIZE: Record<NodeKind, [number, number]> = {
  lead: [272, 104], worker: [248, 104], sub: [176, 56], chip: [136, 28], summary: [280, 104], strip: [420, 48], wf: [240, 72],
};
const GAPS: Record<Spacing, { main: number; cross: number; sub: number; tree: number; region: number }> = {
  compact: { main: 72, cross: 16, sub: 10, tree: 48, region: 64 },
  spacious: { main: 112, cross: 32, sub: 18, tree: 80, region: 104 },
};
const PAD = 32, HEAD = 48, TREE_HEAD = 40;

// ── Sorting ───────────────────────────────────────────────

export const lively = (a: Agent, approvals: Map<string, number>) =>
  a.status === "running" || a.status === "starting" || a.status === "waiting" || a.status === "error" || (approvals.get(a.id) ?? 0) > 0;

const finished = (s: string) => s === "done" || s === "stopped" || s === "idle";

/** Attention rank: waiting for approval > error > running > idle > done. */
export function rank(a: Agent, approvals: Map<string, number>): number {
  if (a.status === "waiting" || (approvals.get(a.id) ?? 0) > 0) return 0;
  if (a.status === "error") return 1;
  if (a.status === "running" || a.status === "starting") return 2;
  if (a.status === "idle" || a.status === "queued") return 3;
  return 4;
}

interface Keyed { key: string; rank: number; recent: number; name: string; cost: number; created: number; done: boolean }
const t = (iso?: string) => (iso ? Date.parse(iso) || 0 : 0);
function keyedAgent(a: Agent, approvals: Map<string, number>): Keyed {
  return { key: a.id, rank: rank(a, approvals), recent: t(a.updated), name: a.name, cost: a.cost_usd || 0, created: t(a.started), done: finished(a.status) };
}
function keyedGroup(key: string, title: string, list: Agent[], approvals: Map<string, number>): Keyed {
  let r = 9, recent = 0, cost = 0, created = Infinity;
  for (const a of list) {
    r = Math.min(r, rank(a, approvals)); recent = Math.max(recent, t(a.updated)); cost += a.cost_usd || 0; created = Math.min(created, t(a.started));
  }
  return { key, rank: r, recent, name: title, cost, created: created === Infinity ? 0 : created, done: list.every((a) => finished(a.status)) };
}
function cmp(mode: SortMode) {
  return (a: Keyed, b: Keyed) => {
    let d = 0;
    switch (mode) {
      case "attention": d = a.rank - b.rank || b.recent - a.recent; break;
      case "recent": d = b.recent - a.recent; break;
      case "name": d = a.name.localeCompare(b.name); break;
      case "cost": d = b.cost - a.cost; break;
      case "created": d = b.created - a.created; break;
    }
    return d || a.name.localeCompare(b.name) || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0);
  };
}
/** sortAgents orders a flat list the board's way (timeline lanes, kanban cards). */
export function sortAgents(list: Agent[], mode: SortMode, approvals: Map<string, number>): Agent[] {
  const c = cmp(mode);
  return list.map((a) => [a, keyedAgent(a, approvals)] as const).sort((x, y) => c(x[1], y[1])).map((x) => x[0]);
}

/** Orders items: pinned first, then (done trees last when sinkDone) the
 *  applied snapshot, then the newcomers in the wanted order. Records the
 *  wanted order in desired. */
function arrange<T>(items: T[], k: (x: T) => Keyed, mode: SortMode, order: Record<string, number> | undefined, pin: string[], desired: string[], sinkDone: boolean): T[] {
  const c = cmp(mode);
  const ks = items.map((x) => [x, k(x)] as const);
  const pinIdx = (key: string) => { const i = pin.indexOf(key); return i < 0 ? Infinity : i; };
  const want = [...ks].sort((a, b) => pinIdx(a[1].key) - pinIdx(b[1].key) || (sinkDone ? Number(a[1].done) - Number(b[1].done) : 0) || c(a[1], b[1]));
  for (const [, kk] of want) desired.push(kk.key);
  if (!order) return want.map((x) => x[0]);
  const wi = new Map(want.map((x, i) => [x[1].key, i]));
  return [...ks].sort((a, b) => {
    const pa = pinIdx(a[1].key), pb = pinIdx(b[1].key);
    if (pa !== pb) return pa - pb;
    const oa = order[a[1].key] ?? Infinity, ob = order[b[1].key] ?? Infinity;
    return oa !== ob ? oa - ob : wi.get(a[1].key)! - wi.get(b[1].key)!;
  }).map((x) => x[0]);
}

// ── Layout ────────────────────────────────────────────────

interface TNode { n: LNode; kids: TNode[]; ext: number; depth: number }
/** A laid-out piece in local coordinates: an open tree or a summary card. */
interface Block { nodes: LNode[]; edges: LEdge[]; lines: LLine[]; labels: LLabel[]; groups: LGroup[]; minX: number; minY: number; maxX: number; maxY: number }
const empty = (): Block => ({ nodes: [], edges: [], lines: [], labels: [], groups: [], minX: 0, minY: 0, maxX: 0, maxY: 0 });

// idle and queued share a rank: a group reads queued only when one is
const statusOf = (list: Agent[], approvals: Map<string, number>) => {
  const r = Math.min(...list.map((a) => rank(a, approvals)), 4);
  return r === 3 ? (list.some((a) => a.status === "queued") ? "queued" : "idle") : ["waiting", "error", "running", "", "done"][r];
};

function bbox(b: Block) {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (const n of b.nodes) {
    minX = Math.min(minX, n.x); minY = Math.min(minY, n.y);
    maxX = Math.max(maxX, n.x + n.w); maxY = Math.max(maxY, n.y + n.h);
  }
  Object.assign(b, { minX, minY, maxX, maxY });
}

function shift(b: Block, ox: number, oy: number, into: Block) {
  for (const n of b.nodes) { n.x += ox; n.y += oy; into.nodes.push(n); }
  for (const e of b.edges) { e.x1 += ox; e.x2 += ox; e.y1 += oy; e.y2 += oy; into.edges.push(e); }
  for (const l of b.labels) { l.x += ox; l.y += oy; into.labels.push(l); }
  for (const l of b.lines) { l.x1 += ox; l.x2 += ox; l.y1 += oy; l.y2 += oy; into.lines.push(l); }
  for (const g of b.groups) { g.x += ox; g.y += oy; into.groups.push(g); }
}

/** Rows, in order: the trees of a region. */
function rows(blocks: Block[], gap: number, rowMax: number): Block {
  const out = empty();
  let x = 0, y = 0, rowH = 0, maxX = 0;
  for (const b of blocks) {
    const w = b.maxX - b.minX, h = b.maxY - b.minY;
    if (x > 0 && x + w > rowMax) { x = 0; y += rowH + gap; rowH = 0; }
    shift(b, x - b.minX, y - b.minY, out);
    maxX = Math.max(maxX, x + w);
    x += w + gap;
    rowH = Math.max(rowH, h);
  }
  out.maxX = maxX; out.maxY = y + rowH;
  return out;
}

/** Skyline placement, in order: each box goes where it sits highest, left
 *  first, within maxW — compact, without the gaps rows leave. Sizes
 *  include the gap; only positions come back, so widths can be tried. */
function skyPlace(sizes: { w: number; h: number }[], gap: number, maxW: number) {
  let sky: { x: number; w: number; y: number }[] = [{ x: 0, w: maxW, y: 0 }];
  let maxX = 0, maxY = 0;
  const pos: { x: number; y: number }[] = [];
  for (const { w, h } of sizes) {
    let best = { x: 0, y: Infinity };
    for (const s of sky) {
      if (s.x + w > maxW && s.x > 0) continue;
      let y = 0;
      for (const o of sky) if (o.x < s.x + w && o.x + o.w > s.x) y = Math.max(y, o.y);
      if (y < best.y - 0.5) best = { x: s.x, y };
    }
    if (best.y === Infinity) best = { x: 0, y: Math.max(...sky.map((s) => s.y)) };
    pos.push(best);
    maxX = Math.max(maxX, best.x + w - gap); maxY = Math.max(maxY, best.y + h - gap);
    // Raise the skyline under the box.
    const x0 = best.x, x1 = best.x + w, next: typeof sky = [];
    for (const s of sky) {
      if (s.x + s.w <= x0 || s.x >= x1) { next.push(s); continue; }
      if (s.x < x0) next.push({ x: s.x, w: x0 - s.x, y: s.y });
      if (s.x + s.w > x1) next.push({ x: x1, w: s.x + s.w - x1, y: s.y });
    }
    next.push({ x: x0, w: x1 - x0, y: best.y + h });
    next.sort((a, c) => a.x - c.x);
    sky = next.reduce<typeof sky>((acc, s) => { const l = acc[acc.length - 1]; if (l && l.y === s.y && l.x + l.w === s.x) l.w += s.w; else acc.push({ ...s }); return acc; }, []);
  }
  return { pos, maxX, maxY };
}

/** Packs blocks on a skyline at the width whose result fits view largest
 *  (the "fit" zoom), trying widths from the widest block to one row; with
 *  no view, at maxW. */
function skyline(blocks: Block[], gap: number, maxW: number, view?: { w: number; h: number }): Block {
  const sizes = blocks.map((b) => ({ w: b.maxX - b.minX + gap, h: b.maxY - b.minY + gap }));
  let best = skyPlace(sizes, gap, maxW);
  if (view && view.w > 0 && view.h > 0 && blocks.length > 1) {
    const widest = Math.max(...sizes.map((z) => z.w)), row = sizes.reduce((t, z) => t + z.w, 0);
    // The fit's margins (canvas.tsx fitView: 40 around, 64 under).
    const vw = Math.max(1, view.w - 80), vh = Math.max(1, view.h - 104);
    const score = (r: typeof best) => Math.min(vw / Math.max(1, r.maxX), vh / Math.max(1, r.maxY));
    let bs = score(best);
    for (let i = 0; i <= 32; i++) {
      const r = skyPlace(sizes, gap, widest + ((row - widest) * i) / 32 + 1);
      const sc = score(r);
      if (sc > bs * 1.001) { best = r; bs = sc; }
    }
  }
  const out = empty();
  blocks.forEach((b, i) => shift(b, best.pos[i].x - b.minX, best.pos[i].y - b.minY, out));
  out.maxX = best.maxX; out.maxY = best.maxY;
  return out;
}

export function layout(inp: LayoutInput, prevIds?: Set<string>): Layout {
  const { approvals } = inp;
  const sp = GAPS[inp.spacing ?? "compact"];
  const desired: string[] = [];
  const byAgent = new Map(inp.agents.map((a) => [a.id, a]));
  const taskById = new Map(inp.tasks.map((x) => [x.id, x]));
  const pin = inp.pinTop ?? [];

  // The filters: what they keep, plus those agents' ancestors (and their
  // tree's lead) as ghosts, for context.
  const show = new Map<string, boolean>(); // id → ghost?
  for (const a of inp.agents) {
    if (inp.keep && !inp.keep.has(a.id)) continue;
    show.set(a.id, false);
    let p = a.parent_id ? byAgent.get(a.parent_id) : undefined;
    for (let i = 0; p && i < 12; i++) {
      if (!show.has(p.id)) show.set(p.id, true);
      p = p.parent_id ? byAgent.get(p.parent_id) : undefined;
    }
    const lead = taskById.get(a.task_id)?.lead;
    if (lead && !show.has(lead) && byAgent.has(lead)) show.set(lead, true);
  }

  const regionOf = (a: Agent): string => {
    switch (inp.groupBy) {
      case "project": return taskById.get(a.task_id)?.project_id ?? "";
      case "device": return a.device || inp.hub || "";
      case "vendor": return a.program || "";
      case "status": return ["waiting", "error", "running", "idle", "done"][rank(a, approvals)];
    }
  };
  const prefix = { project: "p:", device: "d:", vendor: "v:", status: "s:" }[inp.groupBy];
  const members = new Map<string, Agent[]>();
  for (const a of inp.agents) {
    if (!show.has(a.id)) continue;
    const k = regionOf(a);
    let l = members.get(k);
    if (!l) members.set(k, (l = []));
    l.push(a);
  }
  // Workflows with no run now still show, as a card in their project.
  const liveTasks = new Set(inp.agents.filter((a) => show.has(a.id)).map((a) => a.task_id));
  const idle = inp.groupBy === "project" && !inp.keep ? (inp.workflows ?? []).filter((f) => !f.task_id || !liveTasks.has(f.task_id)) : [];
  for (const f of idle) if (!members.has(f.project_id)) members.set(f.project_id, []);
  const projName = new Map((inp.projects ?? []).map((p) => [p.id, p.name]));
  const titleOf = (k: string) => inp.names?.[prefix + k] ?? (inp.groupBy === "project" ? projName.get(k) ?? (k || "—") : k || "—");
  const regionKeys = inp.groupBy === "status"
    ? ["waiting", "error", "running", "idle", "done"].filter((k) => members.has(k))
    : arrange([...members.keys()], (k) => keyedGroup(prefix + k, titleOf(k), members.get(k)!, approvals), inp.sort, inp.order, pin, desired, false);

  const regions: Block[] = [];
  for (const rkey of regionKeys) {
    const list = members.get(rkey)!;
    const gk = prefix + rkey;
    const region: LGroup = {
      key: gk, level: "region", title: titleOf(rkey), status: statusOf(list, approvals),
      collapsed: !(inp.fold["g:" + gk] ?? true), x: 0, y: 0, w: 0, h: 0, agents: list, pinned: pin.includes(gk),
      approvals: list.reduce((s, a) => s + (approvals.get(a.id) ?? 0), 0), cost: list.reduce((s, a) => s + (a.cost_usd || 0), 0),
    };
    const R = empty();
    const byTask = new Map<string, Agent[]>();
    for (const a of list) { let l = byTask.get(a.task_id); if (!l) byTask.set(a.task_id, (l = [])); l.push(a); }
    region.trees = byTask.size;
    if (region.collapsed) {
      const [w, h] = SIZE.strip;
      R.nodes.push({ id: "sum:" + gk, kind: "strip", x: 0, y: 0, w, h, group: gk, sum: gk });
      R.groups.push(region);
      R.maxX = w; R.maxY = h;
      regions.push(R);
      continue;
    }
    const tids = arrange([...byTask.keys()], (tid) => keyedGroup("t:" + tid, taskById.get(tid)?.title ?? tid, byTask.get(tid)!, approvals),
      inp.sort, inp.order, pin, desired, true);
    const wfs = idle.filter((f) => f.project_id === rkey);
    const build = (closeAll: boolean) => {
      const blocks = tids.map((tid) => treeBlock(inp, tid, byTask.get(tid)!, gk, show, taskById.get(tid), closeAll, desired));
      for (const f of wfs) {
        const [w, h] = SIZE.wf, b = empty();
        b.nodes.push({ id: "wf:" + f.id, kind: "wf", x: 0, y: TREE_HEAD, w, h, group: gk, wf: f.id });
        b.minY = 0; b.maxX = w; b.maxY = TREE_HEAD + h;
        blocks.push(b);
      }
      if (!blocks.length) { const b = empty(); b.maxX = SIZE.summary[0]; b.maxY = 40; blocks.push(b); }
      const widest = Math.max(...blocks.map((b) => b.maxX - b.minX));
      return rows(blocks, sp.tree, Math.max(widest, (inp.view?.w ?? 1400) * 1.1));
    };
    let packed = build(false);
    // A project bigger than a screen shows its trees as summary cards
    // first (unless the person opened some, or chose "expand all").
    const v = inp.view;
    if (v && byTask.size > 1 && inp.base === "auto" && (packed.maxX > v.w * 1.15 || packed.maxY > v.h * 1.4)) {
      region.big = true;
      packed = build(true);
    }
    region.x = -PAD; region.y = -PAD - HEAD; region.w = packed.maxX + 2 * PAD; region.h = packed.maxY + 2 * PAD + HEAD;
    shift(packed, 0, 0, R);
    R.groups.push(region);
    R.minX = region.x; R.minY = region.y; R.maxX = region.x + region.w; R.maxY = region.y + region.h;
    regions.push(R);
  }

  const widest = Math.max(0, ...regions.map((r) => r.maxX - r.minX));
  const area = regions.reduce((s, r) => s + (r.maxX - r.minX + sp.region) * (r.maxY - r.minY + sp.region), 0);
  // Pack the regions to the viewport's shape, so "fit" fills the panel
  // instead of leaving a band empty (a wide row in a tall panel or so).
  const aspect = inp.view && inp.view.h > 0 ? Math.min(2.5, Math.max(0.8, inp.view.w / inp.view.h)) : 1.6;
  const all = skyline(regions, sp.region, Math.max(widest, Math.sqrt(area * aspect) * 1.2), inp.view);
  // A team split across regions (by machine, vendor or status): link each
  // segment's root to its parent in the other region, dashed.
  {
    const at = new Map(all.nodes.map((n) => [n.id, n]));
    const has = new Set(all.edges.map((e) => e.to));
    for (const n of all.nodes) {
      const a = n.agent;
      if (!a || has.has(n.id)) continue;
      const lead = taskById.get(a.task_id)?.lead;
      const pid = a.parent_id || (lead && lead !== a.id && a.role !== "lead" ? lead : "");
      const p = pid ? at.get(pid) : undefined;
      if (!p || p.group === n.group) continue;
      const net = (p.agent?.device || inp.hub || "") !== (a.device || inp.hub || "");
      const right = p.x + p.w <= n.x, left = n.x + n.w <= p.x;
      all.edges.push(right ? { id: "x:" + n.id, kind: "dispatch", from: p.id, to: n.id, h: true, x1: p.x + p.w, y1: p.y + p.h / 2, x2: n.x, y2: n.y + n.h / 2, net, cross: true }
        : left ? { id: "x:" + n.id, kind: "dispatch", from: p.id, to: n.id, h: true, x1: p.x, y1: p.y + p.h / 2, x2: n.x + n.w, y2: n.y + n.h / 2, net, cross: true }
        : { id: "x:" + n.id, kind: "dispatch", from: p.id, to: n.id, h: false, ...(p.y < n.y ? { x1: p.x + p.w / 2, y1: p.y + p.h, x2: n.x + n.w / 2, y2: n.y } : { x1: p.x + p.w / 2, y1: p.y, x2: n.x + n.w / 2, y2: n.y + n.h }), net, cross: true });
    }
  }
  if (prevIds) for (const n of all.nodes) if (!prevIds.has(n.id)) n.isNew = true;
  // The drawn extent: every card and region (heads included), not 0,0 to
  // the packer's far corner, so fitting centres what is really there.
  let bx0 = Infinity, by0 = Infinity, bx1 = -Infinity, by1 = -Infinity;
  for (const r of [...all.nodes, ...all.groups.filter((g) => g.level === "region")]) {
    bx0 = Math.min(bx0, r.x); by0 = Math.min(by0, r.y); bx1 = Math.max(bx1, r.x + r.w); by1 = Math.max(by1, r.y + r.h);
  }
  const bounds = all.nodes.length && isFinite(bx0) ? { x: bx0, y: by0, w: Math.max(1, bx1 - bx0), h: Math.max(1, by1 - by0) } : { x: 0, y: 0, w: 1, h: 1 };
  return {
    nodes: all.nodes, edges: all.edges, lines: all.lines, labels: all.labels, groups: all.groups, bounds,
    byId: new Map(all.nodes.map((n) => [n.id, n])), groupByKey: new Map(all.groups.map((g) => [g.key, g])), desired,
  };
}

/** One task's team: its tree, or its summary card when folded. */
function treeBlock(inp: LayoutInput, tid: string, list: Agent[], rk: string, show: Map<string, boolean>, task: Task | undefined,
  closeAll: boolean, desired: string[]): Block {
  const { approvals } = inp;
  const sp = GAPS[inp.spacing ?? "compact"];
  const lr = (inp.dir ?? "lr") === "lr";
  // A tree can show in several regions (a team across machines, grouped by
  // machine): its key names the region; folding and pinning go by the task.
  const base = "t:" + tid;
  const tk = inp.groupBy === "project" ? base : base + "@" + rk;
  const devOf = (a?: Agent) => (a ? a.device || inp.hub || "" : "");
  const B = empty();
  const anyLively = list.some((a) => lively(a, approvals));
  const dflt = inp.base === "open" ? true : inp.base === "closed" ? false : closeAll ? false : anyLively;
  const open = inp.fold["g:" + base] ?? dflt;
  const tree: LGroup = {
    key: tk, level: "tree", title: task?.title ?? tid, status: statusOf(list, approvals), collapsed: !open, x: 0, y: 0, w: 0, h: 0,
    agents: list, taskId: tid, pinned: (inp.pinTop ?? []).includes(base),
    approvals: list.reduce((s, a) => s + (approvals.get(a.id) ?? 0), 0), cost: list.reduce((s, a) => s + (a.cost_usd || 0), 0),
  };
  B.groups.push(tree);
  if (!open) {
    const [w, h] = SIZE.summary;
    B.nodes.push({ id: "sum:" + tk, kind: "summary", x: 0, y: 0, w, h, group: rk, sum: tk });
    tree.w = w; tree.h = h;
    B.maxX = w; B.maxY = h;
    return B;
  }

  // A loop's rounds chain one after another; past the last two, the
  // finished earlier ones fold into a "+N rounds" chip at the chain's head.
  const rounds = list.filter((a) => (a.iteration ?? 0) > 0).sort((a, b) => (a.iteration ?? 0) - (b.iteration ?? 0));
  const roundsOpen = inp.fold["l:" + base] ?? inp.base === "open";
  const folded = roundsOpen || rounds.length <= 3 ? [] : rounds.slice(0, -2).filter((a) => finished(a.status) && !lively(a, approvals));
  const foldedIds = new Set(folded.map((a) => a.id));
  if (folded.length) list = list.filter((a) => !foldedIds.has(a.id));

  const inGroup = new Set(list.map((a) => a.id));
  const lead = task?.lead && inGroup.has(task.lead) ? task.lead : list.find((a) => a.role === "lead")?.id;
  const parentOf = (a: Agent): string | undefined => {
    if (a.parent_id && inGroup.has(a.parent_id) && a.parent_id !== a.id) return a.parent_id;
    if (lead && a.id !== lead && a.role !== "lead") return lead;
    return undefined;
  };
  const kidsOf = new Map<string, Agent[]>();
  const roots: Agent[] = [];
  for (const a of list) {
    const p = parentOf(a);
    if (p) { let l = kidsOf.get(p); if (!l) kidsOf.set(p, (l = [])); l.push(a); } else roots.push(a);
  }
  roots.sort((a, b) => (a.id === lead ? -1 : b.id === lead ? 1 : (a.role === "lead" ? 0 : 1) - (b.role === "lead" ? 0 : 1)));
  const kindOf = (a: Agent, root: boolean): NodeKind => a.role === "subagent" ? "sub" : root && (a.role === "lead" || a.id === lead) ? "lead" : "worker";
  const seen = new Set<string>();
  const keyed = (a: Agent) => keyedAgent(a, approvals);
  const build = (a: Agent, root: boolean, depth: number): TNode => {
    seen.add(a.id);
    const kind = kindOf(a, root);
    const [w, h] = SIZE[kind];
    const n: LNode = { id: a.id, kind, x: 0, y: 0, w, h, group: rk, agent: a, parent: root ? undefined : parentOf(a), ghost: show.get(a.id), pinned: !!inp.offsets[a.id] };
    const node: TNode = { n, kids: [], ext: 0, depth };
    const kids = (kidsOf.get(a.id) ?? []).filter((k) => !seen.has(k.id));
    // Sub-agents fold: by default the finished ones go into the chip.
    const subs = kids.filter((k) => k.role === "subagent");
    const ov = inp.fold["a:" + a.id] ?? (inp.base === "open" ? true : inp.base === "closed" ? false : undefined);
    const shownSubs = new Set((ov === true ? subs : ov === false ? [] : subs.filter((s) => !finished(s.status) || lively(s, approvals))).map((s) => s.id));
    const sorted = arrange(kids.filter((k) => k.role !== "subagent" || shownSubs.has(k.id)), keyed, inp.sort, inp.order, [], desired, false);
    // Workers before sub-agents, each in the sort order.
    sorted.sort((x, y) => Number(x.role === "subagent") - Number(y.role === "subagent"));
    for (const k of sorted) node.kids.push(build(k, false, depth + 1));
    for (const k of subs) seen.add(k.id); // folded ones too: not roots
    const hidden = subs.length - shownSubs.size;
    if (hidden > 0) {
      const [cw, ch] = SIZE.chip;
      node.kids.push({ n: { id: "chip:" + a.id, kind: "chip", x: 0, y: 0, w: cw, h: ch, group: rk, parent: a.id, hidden }, kids: [], ext: 0, depth: depth + 1 });
    }
    return node;
  };
  const trees = roots.map((r) => build(r, true, 0));
  for (const a of list) if (!seen.has(a.id)) trees.push(build(a, true, 0)); // cycles
  if (folded.length) {
    const first = rounds.find((a) => !foldedIds.has(a.id));
    const i = trees.findIndex((t) => t.n.id === first?.id);
    if (i >= 0) {
      const deepen = (x: TNode) => { x.depth++; x.kids.forEach(deepen); };
      deepen(trees[i]);
      const [cw, ch] = SIZE.chip;
      trees[i] = { n: { id: "chip:rounds:" + tid, kind: "chip", x: 0, y: 0, w: cw, h: ch, group: rk, rounds: base, hidden: folded.length }, kids: [trees[i]], ext: 0, depth: 0 };
    }
  }

  // Layered tidy tree: each depth is a column (rows, top down) as wide as
  // its widest node; along the other axis a subtree takes the room of its
  // children or of itself, whichever is more, and centres on them.
  const main = (n: LNode) => (lr ? n.w : n.h), cross = (n: LNode) => (lr ? n.h : n.w);
  const gapOf = (n: LNode) => (n.kind === "sub" || n.kind === "chip" ? sp.sub : sp.cross);
  const depthSize: number[] = [];
  const walk = (x: TNode) => { depthSize[x.depth] = Math.max(depthSize[x.depth] ?? 0, main(x.n)); x.kids.forEach(walk); };
  trees.forEach(walk);
  const depthPos: number[] = [0];
  for (let d = 1; d < depthSize.length; d++) depthPos[d] = depthPos[d - 1] + depthSize[d - 1] + sp.main;
  const measure = (x: TNode): number => {
    if (!x.kids.length) return (x.ext = cross(x.n));
    let s = 0;
    x.kids.forEach((k, i) => { s += measure(k) + (i ? gapOf(k.n) : 0); });
    return (x.ext = Math.max(cross(x.n), s));
  };
  const place = (x: TNode, start: number, dx: number, dy: number) => {
    const off = x.n.agent ? inp.offsets[x.n.id] : undefined;
    if (off) { dx += off.x; dy += off.y; }
    const c = start + (x.ext - cross(x.n)) / 2, m = depthPos[x.depth] + (lr ? 0 : 0);
    if (lr) { x.n.x = m + dx; x.n.y = c + dy + TREE_HEAD; } else { x.n.x = c + dx; x.n.y = m + dy + TREE_HEAD; }
    B.nodes.push(x.n);
    if (!x.kids.length) return;
    let kw = 0;
    x.kids.forEach((k, i) => { kw += k.ext + (i ? gapOf(k.n) : 0); });
    let s = start + (x.ext - kw) / 2;
    for (const k of x.kids) { place(k, s, dx, dy); s += k.ext + gapOf(k.n); }
    const p = x.n;
    for (const k of x.kids) {
      const kind: LEdge["kind"] = k.n.kind === "worker" || k.n.kind === "lead" ? "dispatch" : "sub";
      const net = !!k.n.agent && devOf(p.agent) !== devOf(k.n.agent);
      B.edges.push(lr
        ? { id: "e:" + k.n.id, kind, from: p.id, to: k.n.id, h: true, x1: p.x + p.w, y1: p.y + p.h / 2, x2: k.n.x, y2: k.n.y + k.n.h / 2, net }
        : { id: "e:" + k.n.id, kind, from: p.id, to: k.n.id, h: false, x1: p.x + p.w / 2, y1: p.y + p.h, x2: k.n.x + k.n.w / 2, y2: k.n.y, net });
    }
    const workers = x.kids.filter((k) => k.n.kind === "worker").length;
    if (p.kind === "lead" && workers) B.labels.push(lr
      ? { id: "l:" + p.id, kind: "dispatch", x: p.x + p.w + 10, y: p.y + p.h / 2 - 30, n: workers }
      : { id: "l:" + p.id, kind: "dispatch", x: p.x + p.w / 2 + 12, y: p.y + p.h + 14, n: workers });
  };
  let at = 0;
  for (const x of trees) { measure(x); place(x, at, 0, 0); at += x.ext + sp.tree; }

  // The latest team message between two agents both on the canvas: along
  // their edge when one is the other's parent, else as an arc.
  if (inp.messages) {
    const nodeAt = new Map(B.nodes.map((n) => [n.id, n]));
    for (let i = inp.messages.length - 1; i >= 0; i--) {
      const m = inp.messages[i];
      if (m.task_id !== tid || m.from === m.to) continue;
      const a = nodeAt.get(m.from), b = nodeAt.get(m.to);
      if (!a || !b) continue;
      const down = B.edges.find((e) => e.from === m.from && e.to === m.to), up = B.edges.find((e) => e.from === m.to && e.to === m.from);
      const e = down ?? up;
      if (e) { e.flow = down ? 1 : -1; e.time = m.time; e.text = m.text; break; }
      const same = lr ? Math.abs(a.x - b.x) < 40 : Math.abs(a.y - b.y) < 40;
      const net = devOf(a.agent) !== devOf(b.agent);
      if (same && lr) {
        const [u, d] = a.y <= b.y ? [a, b] : [b, a];
        B.lines.push({ id: "m:" + tk, x1: u.x + u.w, y1: u.y + u.h / 2, x2: d.x + d.w, y2: d.y + d.h / 2, from: m.from, to: m.to, text: m.text, time: m.time, side: "right", net });
      } else if (same) {
        const [l, r] = a.x <= b.x ? [a, b] : [b, a];
        B.lines.push({ id: "m:" + tk, x1: l.x + l.w / 2, y1: l.y, x2: r.x + r.w / 2, y2: r.y, from: m.from, to: m.to, text: m.text, time: m.time, side: "up", net });
      } else {
        B.lines.push({ id: "m:" + tk, x1: a.x + a.w / 2, y1: a.y + a.h / 2, x2: b.x + b.w / 2, y2: b.y + b.h / 2, from: m.from, to: m.to, text: m.text, time: m.time, side: "none", net });
      }
      break;
    }
  }
  bbox(B);
  B.minY = Math.min(B.minY, 0);
  if (lr) B.maxX += 64; // room for the message arcs on the right
  tree.x = B.minX; tree.y = B.minY; tree.w = B.maxX - B.minX; tree.h = B.maxY - B.minY;
  return B;
}

const hit = (r: Rect, x: number, y: number, w: number, h: number) => x < r.x + r.w && x + w > r.x && y < r.y + r.h && y + h > r.y;

/** What intersects a world rectangle: the viewport plus a margin. */
export function cull(L: Layout, r: Rect) {
  return {
    nodes: L.nodes.filter((n) => hit(r, n.x, n.y, n.w, n.h)),
    edges: L.edges.filter((e) => hit(r, Math.min(e.x1, e.x2), Math.min(e.y1, e.y2), Math.abs(e.x2 - e.x1) + 1, Math.abs(e.y2 - e.y1) + 1)),
    lines: L.lines.filter((l) => hit(r, Math.min(l.x1, l.x2) - 80, Math.min(l.y1, l.y2) - 80, Math.abs(l.x2 - l.x1) + 160, Math.abs(l.y2 - l.y1) + 160)),
    labels: L.labels.filter((l) => hit(r, l.x, l.y, 160, 24)),
    groups: L.groups.filter((g) => !g.collapsed && hit(r, g.x, g.y, g.w, g.h)),
  };
}

/** Descendants of a node in the current layout (for dragging a subtree). */
export function subtree(L: Layout, id: string): string[] {
  const kids = new Map<string, string[]>();
  for (const n of L.nodes) if (n.parent) { let l = kids.get(n.parent); if (!l) kids.set(n.parent, (l = [])); l.push(n.id); }
  const out: string[] = [], stack = [id];
  while (stack.length) { const x = stack.pop()!; out.push(x); stack.push(...(kids.get(x) ?? [])); }
  return out;
}
