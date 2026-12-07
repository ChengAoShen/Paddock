// The team board (CONCEPTS §5.2): every task's team as a graph, a
// timeline or columns; approvals and team messages in the inspector; the
// quotas along the bottom.

import { useEffect, useState } from "preact/hooks";
import { Paddock, Shell, events, type Agent, type Approval, type Task, type Workspace } from "../mygo";
import {
  useWorkspace, navigate, teamOf, statusOrder, ago, clock, isPhone, nativeChrome, inShell, errText, workspace, can,
} from "../lib";
import { Logo, Status, Icon, Bar, tightest, Empty, Notices, Diff } from "../ui";

export function Board({ view, task }: { view: string; task: string }) {
  const w = useWorkspace();
  const [inspector, setInspector] = useState(!isPhone());
  useEffect(() => (inShell ? events.inspector.on((v) => setInspector(v)) : undefined), []);

  if (!w) return <Loading />;
  const tasks = [...w.tasks]
    .filter((t) => !task || t.id === task)
    .sort((a, b) => (statusOrder[a.status] ?? 9) - (statusOrder[b.status] ?? 9) || b.updated.localeCompare(a.updated));
  const active = tasks.filter((t) => t.status !== "done");
  const done = tasks.filter((t) => t.status === "done");

  return <div class="board">
    <div class="canvas">
      {nativeChrome() && <div class="edge alt" style={{ right: inspector ? 320 : 0 }} />}
      <div class="scroll">
        <div class="page wide">
          {isPhone() && <div class="row" style={{ margin: "0 0 10px" }}>
            <ViewSwitch view={view} />
          </div>}
          {!nativeChrome() && !isPhone() && <div class="row" style={{ marginBottom: 12 }}>
            <h1 class="grow">Team board</h1><ViewSwitch view={view} />
            <button class="btn primary" onClick={() => navigate("/new")}><Icon name="plus" size={13} />New task</button>
          </div>}
          <Notices list={w.notices} />
          {tasks.length === 0 && <Empty title="No tasks yet">Start one with New task (⌘N): a lead agent and its team, each in its own worktree.</Empty>}
          {view === "columns" ? <Columns w={w} tasks={tasks} />
            : view === "timeline" ? <>{active.map((t) => <TaskTimeline key={t.id} w={w} t={t} />)}{done.length > 0 && <Done w={w} tasks={done} />}</>
            : <>{active.map((t) => <TaskGraph key={t.id} w={w} t={t} />)}{done.length > 0 && <Done w={w} tasks={done} />}</>}
        </div>
      </div>
      <QuotaStrip w={w} />
    </div>
    {inspector && !isPhone() && <Inspector w={w} />}
  </div>;
}

function ViewSwitch({ view }: { view: string }) {
  const opts: [string, string][] = [["graph", "Graph"], ["timeline", "Timeline"], ["columns", "Columns"]];
  return <div class="seg">{opts.map(([v, l]) => <button key={v} class={v === view ? "on" : ""} onClick={() => navigate("/board?view=" + v, true)}>{l}</button>)}</div>;
}

export function Loading() {
  return <div class="empty" style={{ paddingTop: 140 }}><span class="spin" /></div>;
}

function TaskHead({ w, t }: { w: Workspace; t: Task }) {
  const proj = w.projects.find((p) => p.id === t.project_id);
  const team = teamOf(w, t);
  const cost = team.reduce((s, a) => s + a.cost_usd, 0);
  return <div class="taskhead">
    <Status status={t.status} />
    <h2 class="nowrap" style={{ cursor: "default" }} onClick={() => t.lead && navigate("/session/" + t.lead)}>{t.title}</h2>
    <span class="chip">{proj?.name ?? t.project_id}</span>
    {t.branch && <span class="chip mono" style={{ fontSize: 10.5 }}><Icon name="arrow.triangle.branch" size={11} />{t.branch}</span>}
    <span class="spacer" />
    <span class="faint small nowrap" style={{ flex: "none" }} title={templateName[t.template ?? ""] ?? t.template}>{team.length} agent{team.length === 1 ? "" : "s"} · ${cost.toFixed(2)} · {ago(t.updated)}</span>
    {t.progress > 0 && t.status !== "done" && <div style={{ width: 80 }}><Bar pct={t.progress * 100} /></div>}
  </div>;
}

export const templateName: Record<string, string> = {
  "lead-workers": "Lead + workers", "author-reviewer": "Author + reviewer", variants: "Variants", solo: "Solo",
  pipeline: "Pipeline", council: "Council",
};

// ── Graph ──────────────────────────────────────────────────

const NODE_W = 228, SUB_W = 176, NODE_H = 96, SUB_H = 54, COL_GAP = 64, ROW_GAP = 14;

interface Placed { a: Agent; x: number; y: number; w: number; h: number; }

function layout(team: Agent[]): { nodes: Placed[]; width: number; height: number } {
  const ids = new Set(team.map((a) => a.id));
  const roots = team.filter((a) => !a.parent_id || !ids.has(a.parent_id));
  const kids = (id: string) => team.filter((a) => a.parent_id === id);
  const cols: Agent[][] = [roots];
  for (let d = 0; d < 4; d++) {
    const next = cols[d].flatMap((a) => kids(a.id));
    if (!next.length) break;
    cols.push(next);
  }
  const size = (a: Agent) => (a.role === "subagent" ? [SUB_W, SUB_H] : [NODE_W, NODE_H]);
  const colH = cols.map((c) => c.reduce((s, a) => s + size(a)[1], 0) + ROW_GAP * (c.length - 1));
  const height = Math.max(...colH);
  const nodes: Placed[] = [];
  let x = 0;
  cols.forEach((c, i) => {
    let y = (height - colH[i]) / 2;
    const cw = Math.max(...c.map((a) => size(a)[0]));
    for (const a of c) {
      const [nw, nh] = size(a);
      nodes.push({ a, x, y, w: nw, h: nh });
      y += nh + ROW_GAP;
    }
    x += cw + COL_GAP;
  });
  return { nodes, width: x - COL_GAP, height };
}

function TaskGraph({ w, t }: { w: Workspace; t: Task }) {
  const team = teamOf(w, t);
  const { nodes, width, height } = layout(team);
  const at = new Map(nodes.map((n) => [n.a.id, n]));
  const link = (p: Placed, c: Placed) => {
    const x1 = p.x + p.w, y1 = p.y + p.h / 2, x2 = c.x, y2 = c.y + c.h / 2, mx = (x1 + x2) / 2;
    return `M${x1},${y1} C${mx},${y1} ${mx},${y2} ${x2},${y2}`;
  };
  const msgs = w.messages.filter((m) => m.task_id === t.id && at.has(m.from) && at.has(m.to));
  const last = msgs[msgs.length - 1];
  return <section style={{ marginBottom: 22 }}>
    <TaskHead w={w} t={t} />
    <div class="graph" style={{ width: width, height: height + 8, maxWidth: "100%", overflowX: "auto" }}>
      <svg class="links" width={width} height={height}>
        {nodes.filter((n) => n.a.parent_id && at.has(n.a.parent_id)).map((n) =>
          <path key={n.a.id} class={n.a.role === "subagent" ? "sub" : ""} d={link(at.get(n.a.parent_id!)!, n)} />)}
        {last && (() => {
          const f = at.get(last.from)!, to = at.get(last.to)!;
          if (f.x === to.x) return null;
          const [p, c] = f.x < to.x ? [f, to] : [to, f];
          return <path class="msg" d={link(p, c)} transform="translate(0,6)" />;
        })()}
      </svg>
      {nodes.map((n) => <Node key={n.a.id} n={n} w={w} />)}
    </div>
    {last && <div class="row small" style={{ marginTop: 8, color: "var(--text2)", maxWidth: width + 200 }} title={last.text}>
      <span style={{ color: "var(--accent)", opacity: 0.6 }}>✉</span>
      <b style={{ color: "var(--text)", fontWeight: 550 }}>{nameOf(w, last.from)}</b><span class="faint">→</span><b style={{ color: "var(--text)", fontWeight: 550 }}>{nameOf(w, last.to)}</b>
      <span class="nowrap grow">{last.text}</span><span class="faint tiny" style={{ flex: "none" }}>{ago(last.time)}</span>
    </div>}
  </section>;
}

const nameOf = (w: Workspace, id: string) => (id === "you" ? "You" : id === "*" ? "Everyone" : w.agents.find((a) => a.id === id)?.name ?? id);

function Node({ n, w }: { n: Placed; w: Workspace }) {
  const a = n.a;
  const waiting = w.approvals.filter((p) => p.session_id === a.id).length;
  const sub = a.role === "subagent";
  return <div class={"card click node " + (sub ? "sub " : a.role === "lead" ? "lead " : "") + a.status}
    style={{ left: n.x, top: n.y, height: n.h }} onClick={() => navigate("/session/" + (sub && a.parent_id ? a.parent_id : a.id))}>
    <div class="row">
      <Logo icon={a.icon} name={a.program_name} size={sub ? 14 : 16} />
      <span class="nowrap grow" style={{ fontWeight: 600, fontSize: sub ? 12 : 13 }}>{a.name}</span>
      {!sub && <span class="faint tiny">{a.role}</span>}
    </div>
    {!sub && <div class="row" style={{ marginTop: 4 }}>
      {a.model_icon && <Logo icon={a.model_icon} size={11} />}
      <span class="faint tiny nowrap grow">{a.model ?? a.program_name}{a.device !== "Studio Mac" && a.device ? " · " + a.device : ""}</span>
      <Status status={a.status} label={waiting ? `Waiting · ${waiting}` : undefined} />
    </div>}
    {sub ? <div class="row" style={{ marginTop: 3 }}><span class="faint tiny nowrap grow">{a.activity}</span><Status status={a.status} label="" /></div>
      : <div class="act">{a.activity}</div>}
  </div>;
}

function Done({ w, tasks }: { w: Workspace; tasks: Task[] }) {
  return <section style={{ marginTop: 10 }}>
    <div class="label" style={{ margin: "6px 0 8px" }}>Done</div>
    <div class="card list">
      {tasks.map((t) => <div key={t.id} class="item click" onClick={() => t.lead && navigate("/session/" + t.lead)}>
        <Status status="done" />
        <span class="grow nowrap">{t.title}</span>
        <span class="row gap4">{teamOf(w, t).map((a) => <Logo key={a.id} icon={a.icon} name={a.program_name} size={14} />)}</span>
        <span class="faint small" style={{ width: 40, textAlign: "right" }}>{ago(t.updated)}</span>
      </div>)}
    </div>
  </section>;
}

// ── Timeline ───────────────────────────────────────────────

function TaskTimeline({ w, t }: { w: Workspace; t: Task }) {
  const team = teamOf(w, t);
  const now = Date.now();
  const starts = team.flatMap((a) => (a.timeline ?? []).map((s) => Date.parse(s.start))).concat(team.map((a) => Date.parse(a.started)));
  const t0 = Math.min(...starts, now - 10 * 60e3);
  const span = Math.max(now - t0, 60e3);
  const pct = (ms: number) => ((ms - t0) / span) * 100;
  const ticks = 5;
  return <section style={{ marginBottom: 22 }}>
    <TaskHead w={w} t={t} />
    <div class="card" style={{ padding: "4px 12px 8px" }}>
      <div class="axis" style={{ padding: "4px 0" }}>
        <span />
        <div style={{ position: "relative", height: 14 }}>
          {Array.from({ length: ticks + 1 }, (_, i) => {
            const ms = t0 + (span * i) / ticks;
            return <span key={i} style={{ position: "absolute", left: (i / ticks) * 100 + "%", transform: i === ticks ? "translateX(-100%)" : i ? "translateX(-50%)" : "" }}>
              {i === ticks ? "now" : clock(new Date(ms).toISOString())}</span>;
          })}
        </div>
      </div>
      <div class="timeline">
        {team.map((a) => <div class="lane" key={a.id}>
          <div class="row" style={{ paddingLeft: a.role === "subagent" ? 16 : 0 }} onClick={() => navigate("/session/" + (a.role === "subagent" && a.parent_id ? a.parent_id : a.id))}>
            <Logo icon={a.icon} name={a.program_name} size={14} />
            <span class="nowrap grow" style={{ fontWeight: a.role === "lead" ? 600 : 500 }}>{a.name}</span>
            <Status status={a.status} label="" />
          </div>
          <div class="track">
            {(a.timeline ?? []).map((s, i) => {
              const l = pct(Date.parse(s.start)), r = pct(s.end ? Date.parse(s.end) : now);
              return <div key={i} class={"span " + s.kind} title={`${s.label ?? s.kind} · ${s.kind}`}
                style={{ left: l + "%", width: Math.max(0.6, r - l) + "%" }}>{s.label}</div>;
            })}
            <div class="now" style={{ left: "100%" }} />
          </div>
        </div>)}
      </div>
      <div class="row wrap" style={{ gap: 12, marginTop: 8 }}>
        {[["think", "Thinking"], ["tool", "Tools"], ["edit", "Editing"], ["message", "Team message"], ["wait", "Waiting for you"]].map(([k, l]) =>
          <span key={k} class="row gap4 tiny muted"><span class={"span " + k} style={{ position: "static", width: 14, height: 8, borderRadius: 2, display: "inline-block" }} />{l}</span>)}
      </div>
    </div>
  </section>;
}

// ── Columns ────────────────────────────────────────────────

function Columns({ w, tasks }: { w: Workspace; tasks: Task[] }) {
  const cols: [string, string, (a: Agent) => boolean][] = [
    ["waiting", "Needs you", (a) => a.status === "waiting" || a.status === "error"],
    ["running", "Working", (a) => a.status === "running" || a.status === "starting"],
    ["queued", "Queued & idle", (a) => a.status === "queued" || a.status === "idle"],
    ["done", "Done", (a) => a.status === "done" || a.status === "stopped"],
  ];
  const ids = new Set(tasks.map((t) => t.id));
  const agents = w.agents.filter((a) => ids.has(a.task_id) && a.role !== "subagent");
  return <div class="columns" style={{ marginTop: 8 }}>
    {cols.map(([st, label, fn]) => {
      const list = agents.filter(fn);
      return <div class="column" key={st}>
        <div class="head"><Status status={st} label={label} /><span class="faint small">{list.length}</span></div>
        <div class="col">
          {list.map((a) => {
            const t = w.tasks.find((x) => x.id === a.task_id);
            const subs = w.agents.filter((s) => s.parent_id === a.id && s.role === "subagent");
            return <div key={a.id} class="card tight click" onClick={() => navigate("/session/" + a.id)}>
              <div class="row"><Logo icon={a.icon} name={a.program_name} size={15} /><b class="nowrap grow" style={{ fontSize: 12.5 }}>{a.name}</b><span class="faint tiny">{a.role}</span></div>
              <div class="faint tiny nowrap" style={{ marginTop: 3 }}>{t?.title}</div>
              {a.activity && <div class="small muted" style={{ marginTop: 6, lineHeight: 1.35 }}>{a.activity}</div>}
              {subs.length > 0 && <div class="faint tiny" style={{ marginTop: 6 }}>{subs.length} sub-agent{subs.length > 1 ? "s" : ""}</div>}
            </div>;
          })}
        </div>
      </div>;
    })}
  </div>;
}

// ── Quotas strip ───────────────────────────────────────────

function QuotaStrip({ w }: { w: Workspace }) {
  const accts = w.accounts.filter((a) => a.windows.length > 0);
  if (!accts.length) return null;
  return <div class="quotabar">
    {accts.map((a) => {
      const q = tightest(a.windows)!;
      const resting = !!a.rest_until && Date.parse(a.rest_until) > Date.now();
      return <div class="q" key={a.id} title={`${a.label} · ${q.kind}`} onClick={() => navigate("/quotas")}>
        <Logo icon={a.icon} name={a.provider} size={14} />
        <span class="small nowrap" style={{ maxWidth: 110 }}>{a.label}</span>
        {q.kind === "balance" ? <span class="small muted">{q.currency === "CNY" ? "¥" : "$"}{(q.balance ?? 0).toFixed(0)}</span>
          : <><Bar pct={q.used_percent} /><span class="tiny muted" style={{ width: 28 }}>{Math.round(q.used_percent)}%</span></>}
        {resting && <span class="tiny" style={{ color: "var(--orange-text)" }}>resting</span>}
      </div>;
    })}
  </div>;
}

// ── Inspector ──────────────────────────────────────────────

function Inspector({ w }: { w: Workspace }) {
  const [tab, setTab] = useState<"approvals" | "messages">("approvals");
  return <aside class="inspector">
    <div class="scroll">
      <div class="tabs">
        <div class="seg" style={{ width: "100%" }}>
          <button class={tab === "approvals" ? "on" : ""} style={{ flex: 1 }} onClick={() => setTab("approvals")}>Approvals{w.approvals.length ? ` · ${w.approvals.length}` : ""}</button>
          <button class={tab === "messages" ? "on" : ""} style={{ flex: 1 }} onClick={() => setTab("messages")}>Team messages</button>
        </div>
      </div>
      <div class="sect">
        {tab === "approvals" ? <ApprovalList w={w} /> : <Messages w={w} />}
      </div>
    </div>
  </aside>;
}

export function ApprovalList({ w, compact }: { w: Workspace; compact?: boolean }) {
  if (!w.approvals.length) return <Empty title="Nothing to approve">Agents ask here before running commands, editing outside their worktree or using the network.</Empty>;
  return <div>{w.approvals.map((p) => <ApprovalCard key={p.id} p={p} w={w} compact={compact} />)}</div>;
}

export async function answer(id: string, decision: string) {
  try {
    await Paddock.answer(id, decision);
    workspace.refresh();
  } catch (e) {
    alert(errText(e));
  }
}

export function ApprovalCard({ p, w, compact }: { p: Approval; w: Workspace; compact?: boolean }) {
  const a = w.agents.find((x) => x.id === p.session_id);
  const t = w.tasks.find((x) => x.id === (p.task_id ?? a?.task_id));
  const allowAlways = p.options.find((o) => o.kind === "allow_always");
  return <div class="card approval">
    <div class="row">
      <Logo icon={p.icon} name={p.agent} size={16} />
      <b class="nowrap grow" style={{ fontSize: 12.5 }}>{p.agent}</b>
      <span class="faint tiny">{ago(p.created)}</span>
    </div>
    <div style={{ marginTop: 6, fontWeight: 550 }}>{p.title}</div>
    {t && <div class="faint tiny" style={{ marginTop: 2 }}>{t.title}</div>}
    {p.command && <pre>{p.command}</pre>}
    {p.diff && !compact && <div style={{ marginTop: 8 }}><Diff text={p.diff} max={14} /></div>}
    {p.files && !p.diff && <div class="faint small" style={{ marginTop: 6 }}>{p.files.map((f) => f.path).join(", ")}</div>}
    {can(w, "approve") && <div class="row" style={{ marginTop: 10, gap: 6 }}>
      <button class="btn sm" onClick={() => answer(p.id, "reject_once")}>Deny</button>
      <span class="spacer" />
      {nativeChrome() && <button class="btn sm ghost" title="Review in a sheet" onClick={() => Shell.showApproval(p.id)}>Review</button>}
      {allowAlways && <button class="btn sm" onClick={() => answer(p.id, "allow_always")}>Always</button>}
      <button class="btn sm primary" onClick={() => answer(p.id, "allow_once")}>Allow</button>
    </div>}
  </div>;
}

function Messages({ w }: { w: Workspace }) {
  const [text, setText] = useState("");
  const [task, setTask] = useState("");
  const live = w.tasks.filter((t) => t.status !== "done" && t.lead);
  const target = task || live[0]?.id || "";
  const send = async () => {
    if (!text.trim() || !target) return;
    try { await Paddock.sendTeam(target, "", text); setText(""); workspace.refresh(); } catch (e) { alert(errText(e)); }
  };
  const composer = can(w, "full") && live.length > 0 && <div class="col gap4" style={{ marginBottom: 10 }}>
    <select class="input" style={{ height: 26, fontSize: 12 }} value={target} onChange={(e) => setTask((e.target as HTMLSelectElement).value)}>
      {live.map((t) => <option key={t.id} value={t.id}>To the lead of: {t.title}</option>)}
    </select>
    <div class="row gap4">
      <input class="input" style={{ height: 28 }} placeholder="Message the team…" value={text} onInput={(e) => setText((e.target as HTMLInputElement).value)} onKeyDown={(e) => e.key === "Enter" && send()} />
      <button class="btn sm primary" disabled={!text.trim()} onClick={send}><Icon name="arrow.up" size={12} /></button>
    </div>
  </div>;
  if (!w.messages.length) return <>{composer}<Empty title="No team messages">The lead and its workers talk on the team bus; their messages show here.</Empty></>;
  const name = (id: string) => (id === "you" ? "You" : id === "*" ? "Everyone" : w.agents.find((a) => a.id === id)?.name ?? id);
  const icon = (id: string) => w.agents.find((a) => a.id === id)?.icon;
  return <div>
    {composer}
    {[...w.messages].reverse().map((m) => <div class="msg" key={m.id}>
      <div class="row small">
        <Logo icon={icon(m.from)} name={name(m.from)} size={13} />
        <b>{name(m.from)}</b><span class="faint">→</span><span>{name(m.to)}</span>
        <span class="spacer" /><span class="faint tiny">{clock(m.time)}</span>
      </div>
      <div class="small" style={{ marginTop: 3, color: "var(--text2)" }}>{m.text}</div>
    </div>)}
  </div>;
}
