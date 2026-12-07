// The canvas's cards: agents in four levels of detail (CONCEPTS §3
// "文字分级": far — logo and status; mid — and name, status; normal — and
// model, one line of activity; near — and the last message, pending
// count, cost), the folded trees and regions, workflow cards, the region
// and tree heads, and a node's hover actions.

import type { ComponentChildren } from "preact";
import { useEffect, useRef } from "preact/hooks";
import { type Agent, type Device, type Workspace, type TeamMessage } from "../mygo";
import { tokens, money, agoText, shortPaths } from "../lib";
import { Icon, Mark, vendorColor } from "../ui";
import { t as tr } from "../i18n";
import { StatePill, roleName } from "./board";
import { WorkflowBadge, WorkflowMenu, workflowOf } from "../workflows";
import { RoleName } from "../treeops";
import type { LNode, LGroup, GroupBy } from "./canvas_layout";

export type Lod = "far" | "mid" | "normal" | "near";
// Thresholds follow from the clamped type sizes in canvas.css: below 25%
// even one row at the 11px minimum crowds a card; below 70% the second and
// third rows do.
export const lodOf = (k: number): Lod => (k < 0.25 ? "far" : k < 0.7 ? "mid" : k <= 1.5 ? "normal" : "near");

const stateWord: Record<string, string> = { running: "Running", starting: "Starting", error: "Error", done: "Done", idle: "Idle", queued: "Queued", stopped: "Stopped", waiting: "Waiting for approval" };

/** At most 12 CJK characters or 20 Latin letters (CONCEPTS §3 文字规则). */
export function clipName(s: string): string {
  let w = 0, i = 0;
  for (const ch of s) {
    w += /[⺀-鿿가-힯豈-﫿＀-￯]/.test(ch) ? 1 : 0.6;
    if (w > 12.01) return [...s].slice(0, i).join("").trimEnd() + "…";
    i++;
  }
  return s;
}

export function modelLine(a: Agent, w: Workspace, noDevice = false) {
  const via = a.direct ? tr("direct") : w.defaults?.[a.program]?.direct ? tr("direct") : "";
  return [a.model || tr("agent's own model"), via, !noDevice && a.device && a.device !== w.hub.name ? a.device : ""].filter(Boolean).join(" · ");
}

export const nameOf = (w: Workspace, id: string) => {
  if (id === "you") return tr("You");
  if (id === "*") return tr("Everyone");
  const a = w.agents.find((x) => x.id === id);
  return a ? roleName(a) : id;
};

// ── Agents ───────────────────────────────────────────────

export interface Ctx {
  w: Workspace;
  approvals: Map<string, number>;
  lastMsg: Map<string, TeamMessage>;
  subCount: Map<string, number>;
  canFull: boolean;
  renaming: string;
  onRename: (id: string, name: string | null) => void;
  onRevoke: (id: string) => void;
  onFold: (key: string, open: boolean) => void;
  onAct: (act: "open" | "fork" | "terminal" | "stop" | "resume" | "rename" | "only" | "pin", id: string) => void;
  pinTop: string[];
  /** The machine an agent runs on: its colour slot, online state, the
   *  device when the Hub knows it; multi: the agents span machines. */
  machine: (a: Agent) => Machine;
  multi: boolean;
}

export interface Machine { name: string; slot: number; online: boolean; dev?: Device }

/** Where an agent runs, inside its card's model row: the machine's
 *  colour and name (CONCEPTS §3 多机器的可视化). */
function MachineChip({ m }: { m: Machine }) {
  return <span class="cv-mchip nowrap" style={{ "--mc": `var(--m${m.slot})` } as Record<string, string>} title={m.name}>
    <i class="cv-mdot" />{clipName(m.name)}
  </span>;
}

function StatusTag({ a, ctx, n }: { a: Agent; ctx: Ctx; n: number }) {
  if (!ctx.machine(a).online) return <span class="pill">{tr("Offline")}</span>;
  return n > 0 ? <span class="pill waiting">{tr("Awaiting approval · {0}", n)}</span> : <StatePill a={a} w={ctx.w} />;
}

function Name({ a, ctx, sub }: { a: Agent; ctx: Ctx; sub?: boolean }) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => { if (ctx.renaming === a.id) ref.current?.select(); }, [ctx.renaming]);
  const name = sub ? a.name : roleName(a);
  if (ctx.renaming === a.id) {
    return <input ref={ref} class="cv-rename" defaultValue={a.name} aria-label={tr("Rename")} maxLength={40}
      onKeyDown={(e) => { if (e.key === "Enter") ctx.onRename(a.id, (e.target as HTMLInputElement).value); if (e.key === "Escape") ctx.onRename(a.id, null); e.stopPropagation(); }}
      onBlur={(e) => ctx.onRename(a.id, (e.target as HTMLInputElement).value)} />;
  }
  return <span class="cv-name nowrap" data-rename={a.id}>{sub ? clipName(name) : <RoleName a={a} w={ctx.w} />}</span>;
}

function Layer({ lv, n, a, ctx, out }: { lv: Lod; n: LNode; a: Agent; ctx: Ctx; out?: boolean }) {
  const pend = ctx.approvals.get(a.id) ?? 0;
  const off = !ctx.machine(a).online;
  const st = pend ? "waiting" : a.status;
  const cls = "ly ly-" + lv + (out ? " out" : "");
  const sub = n.kind === "sub";
  if (lv === "far") {
    return <div class={cls}>{sub ? <span class={"dot cv-bigdot " + (off ? "" : st)} /> : <span class="cv-markdot"><Mark icon={a.icon} name={a.program_name} size={24} /><i class={"dot " + (off ? "" : st)} /></span>}
      {ctx.multi && !sub && <i class="cv-mdot cv-farm" style={{ "--mc": `var(--m${ctx.machine(a).slot})` } as Record<string, string>} title={ctx.machine(a).name} />}</div>;
  }
  if (lv === "mid") {
    if (sub) return <div class={cls}><div class="r1"><span class={"dot " + st} /><Name a={a} ctx={ctx} sub /></div></div>;
    // One row: who and its state; the pill would not fit at this zoom, the
    // dot (and the card's glow or orange outline) says it.
    return <div class={cls}>
      <div class="r1"><span class="cv-markdot" title={off ? tr("Offline, reconnecting") : tr(stateWord[st] ?? st)}><Mark icon={a.icon} name={a.program_name} size={22} /><i class={"dot " + (off ? "" : st)} /></span><Name a={a} ctx={ctx} /></div>
    </div>;
  }
  const near = lv === "near";
  const m = near ? ctx.lastMsg.get(a.id) : undefined;
  const meta = near ? [pend ? tr("{0} pending", pend) : "", money(a.cost_usd), tokens(a.tokens_in + a.tokens_out) + " tokens", agoText(a.updated)].filter(Boolean) : [];
  if (sub) {
    return <div class={cls}>
      <div class="r1"><span class={"dot " + st} /><Name a={a} ctx={ctx} sub /><span class="spacer" />{near && <StatusTag a={a} ctx={ctx} n={pend} />}</div>
      <div class="r3 nowrap">{off ? tr("Offline, reconnecting") : pend && !near ? tr("Awaiting approval · {0}", pend) : a.activity ? shortPaths(a.activity) : tr(stateWord[a.status] ?? a.status)}</div>
      {near && <div class="meta nowrap">{meta.join(" · ")}</div>}
      {a.mode === "bypass" && <Bypass a={a} ctx={ctx} />}
    </div>;
  }
  return <div class={cls}>
    <div class="r1">
      <Mark icon={a.icon} name={a.program_name} size={26} />
      <span class="cv-title nowrap"><Name a={a} ctx={ctx} /></span>
      <span class="spacer" /><StatusTag a={a} ctx={ctx} n={pend} />
    </div>
    <div class="r2"><span class="nowrap grow">{modelLine(a, ctx.w, true)}</span>{ctx.multi && <MachineChip m={ctx.machine(a)} />}{a.mode === "bypass" && <Bypass a={a} ctx={ctx} />}</div>
    <div class="r3 nowrap">{off ? <span class="cv-offline">{tr("Offline, reconnecting")}</span> : a.activity ? shortPaths(a.activity) : tr(stateWord[a.status] ?? a.status)}</div>
    {near && <div class="bubble2">{m ? <><b>{nameOf(ctx.w, m.from)} → {nameOf(ctx.w, m.to)}</b>{"："}{m.text}</> : <span class="faint">{tr("No messages yet")}</span>}</div>}
    {near && <div class="meta nowrap">{pend > 0 && <span class="warnc">{meta.shift()}</span>}{pend > 0 && meta.length ? " · " : ""}{meta.join(" · ")}</div>}
  </div>;
}

/** An agent's card: the level of detail for the zoom, cross-fading from
 *  the last one; hover actions at the top right. */
export function AgentCard({ n, ctx, lod, prev, selected, menu, setMenu }: { n: LNode; ctx: Ctx; lod: Lod; prev?: Lod; selected: boolean; menu: boolean; setMenu: (open: boolean) => void }) {
  const a = n.agent!;
  const pend = ctx.approvals.get(a.id) ?? 0;
  const running = a.status === "running" || a.status === "starting";
  const style = { "--glow": vendorColor(a.icon) } as Record<string, string>;
  const subs = ctx.subCount.get(a.id) ?? 0;
  const m = ctx.machine(a);
  const off = !m.online;
  return <div class={"frost node cv-card " + n.kind + (running && !off ? " run" : "") + ((pend || a.status === "waiting") && !off ? " wait" : "") + (a.status === "error" ? " err" : "") + (off ? " off" : "") + (selected ? " sel" : "")} style={style}>
    {prev && prev !== lod && <Layer lv={prev} n={n} a={a} ctx={ctx} out />}
    <Layer key={lod} lv={lod} n={n} a={a} ctx={ctx} />
    <div class={"glass cv-acts" + (menu ? " open" : "")}>
      <button onClick={() => ctx.onAct("open", a.id)} title={tr("Open session")} aria-label={tr("Open session")}><Icon name="open" size={14} /></button>
      {n.kind !== "sub" && <button onClick={() => ctx.onAct("fork", a.id)} title={tr("Fork")} aria-label={tr("Fork")}><Icon name="fork" size={14} /></button>}
      <button onClick={() => setMenu(!menu)} title={tr("More")} aria-label={tr("More")} aria-expanded={menu}><Icon name="more" size={14} /></button>
      {menu && <div class="glass cv-menu" role="menu">
        <MenuItem onClick={() => ctx.onAct("rename", a.id)}>{tr("Rename")}</MenuItem>
        {n.kind !== "sub" && <MenuItem onClick={() => ctx.onAct("terminal", a.id)}>{tr("Open in terminal")}</MenuItem>}
        {subs > 0 && <MenuItem onClick={() => ctx.onFold("a:" + a.id, true)}>{tr("Show sub-agents")}</MenuItem>}
        {ctx.canFull && (running || a.status === "waiting" ? <MenuItem onClick={() => ctx.onAct("stop", a.id)}>{tr("Stop")}</MenuItem>
          : a.status !== "done" ? <MenuItem onClick={() => ctx.onAct("resume", a.id)}>{tr("Resume")}</MenuItem> : null)}
        <MenuItem onClick={() => ctx.onAct("only", a.id)}>{tr("Only this project")}</MenuItem>
      </div>}
    </div>
  </div>;
}
const MenuItem = ({ onClick, children }: { onClick: () => void; children: ComponentChildren }) =>
  <button role="menuitem" class="cv-mi" onClick={onClick}>{children}</button>;

/** The gold bypass mark, with a one-click revoke (CONCEPTS §5.5). */
export function Bypass({ a, ctx }: { a: Agent; ctx: Pick<Ctx, "canFull" | "onRevoke"> }) {
  const left = a.mode_until ? Math.max(0, Math.round((Date.parse(a.mode_until) - Date.now()) / 60e3)) : 0;
  return <span class="pill cv-bypass" title={left ? tr("Bypass: everything is allowed for {0} more min, except dangerous operations", left) : tr("Bypass: everything is allowed, except dangerous operations")}>
    bypass
    {ctx.canFull && <button onClick={() => ctx.onRevoke(a.id)} aria-label={tr("Revoke bypass")} title={tr("Revoke bypass")}><Icon name="xmark" size={9} /></button>}
  </span>;
}

// ── Folded things, chips, workflow cards ─────────────────

function counts(g: LGroup, approvals: Map<string, number>) {
  let run = 0, wait = 0, err = 0;
  for (const a of g.agents) {
    if ((approvals.get(a.id) ?? 0) > 0 || a.status === "waiting") wait++;
    else if (a.status === "error") err++;
    else if (a.status === "running" || a.status === "starting") run++;
  }
  return { run, wait, err };
}
function Counts({ g, approvals }: { g: LGroup; approvals: Map<string, number> }) {
  const c = counts(g, approvals);
  return <span class="cv-counts">
    {c.run > 0 && <span title={tr("Running")}><i class="dot running" />{c.run}</span>}
    {c.wait > 0 && <span title={tr("Waiting for approval")}><i class="dot waiting" />{c.wait}</span>}
    {c.err > 0 && <span title={tr("Error")}><i class="dot error" />{c.err}</span>}
  </span>;
}

/** A folded tree: status, agents, pending approvals, cost. */
export function SummaryCard({ g, ctx, lod, prev }: { g: LGroup; ctx: Ctx; lod: Lod; prev?: Lod }) {
  const wf = g.taskId ? workflowOf(ctx.w, g.taskId) : undefined;
  const recent = g.agents.reduce((m, a) => (a.updated > m ? a.updated : m), "");
  const body = (lv: Lod, out?: boolean) => {
    const cls = "ly ly-" + lv + (out ? " out" : "");
    // Far and mid are one row (CONCEPTS.md: semantic zoom); mid adds the counts.
    if (lv === "far" || lv === "mid") return <div class={cls}><div class="r1"><span class={"dot " + g.status} /><b class="cv-name nowrap">{g.title}</b>
      {lv === "mid" && <><span class="spacer" /><Counts g={g} approvals={ctx.approvals} /></>}</div></div>;
    return <div class={cls}>
      <div class="r1"><span class={"dot " + g.status} /><b class="cv-title nowrap">{g.title}</b><span class="spacer" />{wf && <WorkflowBadge info={wf} />}</div>
      <div class="r2">{g.approvals > 0 ? <span class="pill waiting">{tr("Awaiting approval · {0}", g.approvals)}</span>
        : <span class={"pill " + ({ running: "running", waiting: "waiting", error: "error" }[g.status] ?? "")}>{tr(stateWord[g.status] ?? g.status)}</span>}</div>
      <div class="meta nowrap">{[tr("{0} agents", g.agents.length), money(g.cost), agoText(recent)].filter(Boolean).join(" · ")}</div>
    </div>;
  };
  return <button class={"frost node cv-card summary" + (g.status === "waiting" ? " wait" : "")} onClick={() => ctx.onFold("g:" + baseKey(g.key), true)} title={tr("Expand the tree")}>
    {prev && prev !== lod && body(prev, true)}{body(lod)}
  </button>;
}

/** A folded region: one title strip. */
export function Strip({ g, ctx, region }: { g: LGroup; ctx: Ctx; region: GroupBy }) {
  return <button class="glass cv-strip" onClick={() => ctx.onFold("g:" + g.key, true)} title={tr("Expand the region")} aria-expanded="false">
    <Icon name="chevron.right" size={12} />
    <Icon name={regionIcon[region]} size={14} />
    <b class="nowrap">{g.title}</b>
    <span class="faint">{tr("{0} agents", g.agents.length)}</span>
    <Counts g={g} approvals={ctx.approvals} />
    <span class="spacer" />
    {g.cost > 0 && <span class="faint num">{money(g.cost)}</span>}
  </button>;
}
const regionIcon: Record<GroupBy, string> = { project: "folder", device: "cpu", vendor: "sparkle", status: "list.bullet" };

export function Chip({ n, ctx }: { n: LNode; ctx: Ctx }) {
  if (n.rounds) return <button class="glass cv-chip" onClick={() => ctx.onFold("l:" + n.rounds, true)} title={tr("Show earlier rounds")}>
    <Icon name="plus" size={10} />{tr("{0} earlier rounds", n.hidden ?? 0)}</button>;
  return <button class="glass cv-chip" onClick={() => ctx.onFold("a:" + n.parent, true)} title={tr("Show sub-agents")}>
    <Icon name="plus" size={10} />{(n.hidden === 1 ? tr("1 sub-agent") : tr("{0} sub-agents", n.hidden ?? 0))}</button>;
}

/** A schedule or trigger with no run now. */
export function WfCard({ n, ctx, lod }: { n: LNode; ctx: Ctx; lod: Lod }) {
  const f = ctx.w.workflows?.find((x) => x.id === n.wf);
  if (!f) return null;
  if (lod === "far") return <div class="frost node cv-card wfcard" title={f.title}><div class="ly ly-far"><Icon name="schedule" size={24} /></div></div>;
  return <div class="frost node cv-card wfcard">
    <div class="ly ly-normal">
      <div class="r1"><Icon name="schedule" size={16} /><b class="cv-title nowrap">{f.title}</b></div>
      {lod !== "mid" && <div class="r2"><WorkflowMenu info={f} /></div>}
    </div>
  </div>;
}

/** A tree's key without its region (folding and pinning go by the task). */
export const baseKey = (k: string) => k.split("@")[0];

// ── Heads ────────────────────────────────────────────────

export function GroupHead({ g, ctx, region, hit }: { g: LGroup; ctx: Ctx; region: GroupBy; hit: boolean }) {
  const tree = g.level === "tree";
  const pinned = ctx.pinTop.includes(baseKey(g.key));
  const wf = tree && g.taskId ? workflowOf(ctx.w, g.taskId) : undefined;
  return <div class={(tree ? "cv-tree" : "cv-group") + (hit ? " cv-hit" : "")} style={{ transform: `translate(${g.x}px, ${g.y}px)`, width: g.w, height: tree ? 34 : g.h }}
    data-gx={tree ? undefined : g.x} data-gy={tree ? undefined : g.y} data-gw={tree ? undefined : g.w} data-gh={tree ? undefined : g.h}>
    <div class={"glass cv-ghead" + (tree ? " tree" : "")}>
      {!tree && <button class="cv-icon" onClick={() => ctx.onFold("g:" + g.key, false)} title={tr("Collapse the region")} aria-label={tr("Collapse the region")} aria-expanded="true"><Icon name="chevron.down" size={12} /></button>}
      {!tree ? <Icon name={regionIcon[region]} size={14} /> : <span class={"dot " + g.status} />}
      <b class="nowrap" title={g.title}>{g.title}</b>
      {wf && <span class="hide-mid"><WorkflowBadge info={wf} /></span>}
      {!tree && region === "device" && g.agents[0] && <MachineInfo m={ctx.machine(g.agents[0])} />}
      {!tree && <span class="faint hide-far">{tr("{0} agents", g.agents.length)}</span>}
      <span class="hide-mid"><Counts g={g} approvals={ctx.approvals} /></span>
      {tree && g.approvals > 0 && <span class="pill waiting hide-mid">{tr("Awaiting approval · {0}", g.approvals)}</span>}
      {!tree && g.cost > 0 && <span class="faint num hide-mid">{money(g.cost)}</span>}
      <span class="cv-hacts">
        <button class={"cv-icon" + (pinned ? " on" : "")} onClick={() => ctx.onAct("pin", baseKey(g.key))} title={pinned ? tr("Unpin") : tr("Pin to top")} aria-pressed={pinned}><Icon name="pin" size={13} weight={pinned ? "fill" : undefined} /></button>
        {tree && <button class="cv-icon" onClick={() => ctx.onFold("g:" + baseKey(g.key), false)} title={tr("Collapse the tree")} aria-label={tr("Collapse the tree")}><Icon name="minus" size={12} /></button>}
      </span>
    </div>
  </div>;
}

/** A machine region's head: system, online state, load. */
function MachineInfo({ m }: { m: Machine }) {
  const d = m.dev;
  const pct = (v: number) => Math.round(v * 100) + "%";
  return <>
    <i class="cv-mdot" style={{ "--mc": `var(--m${m.slot})` } as Record<string, string>} />
    {d?.os && <span class="faint hide-far">{d.os}</span>}
    <span class={"cv-mstate hide-far" + (m.online ? " on" : "")}><i class={"dot " + (m.online ? "running" : "")} />{m.online ? tr("Online") : tr("Offline, reconnecting")}</span>
    {m.online && d && (d.load > 0 || (d.mem ?? 0) > 0) && <span class="faint num hide-far">{[d.load > 0 ? "CPU " + pct(d.load) : "", d.mem ? tr("Memory {0}", pct(d.mem)) : ""].filter(Boolean).join(" · ")}</span>}
  </>;
}

/** The machine line under the hover card: where it runs, online, latency. */
export function MachineLine({ m }: { m: Machine }) {
  const d = m.dev;
  return <div class="glass cv-mline">
    <div class="cv-mrow"><i class="cv-mdot" style={{ "--mc": `var(--m${m.slot})` } as Record<string, string>} /><b class="nowrap">{m.name}</b>
      <span class="spacer" />{m.online && d?.latency_ms ? <span class="faint num nowrap">{tr("{0} ms", d.latency_ms)}</span> : null}</div>
    <div class="cv-mrow"><span class={"cv-mstate" + (m.online ? " on" : "")}><i class={"dot " + (m.online ? "running" : "")} />{m.online ? tr("Online") : tr("Offline, reconnecting")}</span>
      {d?.os && <span class="faint nowrap cv-mos">{d.os}</span>}</div>
  </div>;
}

