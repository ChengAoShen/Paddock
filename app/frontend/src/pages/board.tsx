// The board (design/mockups/Main.dc.html): every project's agent trees on
// one canvas (or a timeline, or columns) in a glass section, filtered by
// the route query (pages/canvas.tsx); the quotas on a glass strip,
// approvals and team messages in the glass aside.

import { useState } from "preact/hooks";
import { Paddock, type Agent, type Task, type Workspace } from "../mygo";
import {
  useWorkspace, navigate, teamOf, statusOrder, clock, isPhone, errText, workspace, can, resetText, windowName,
  shortPaths,
} from "../lib";
import { Logo, Status, Icon, tightest, Empty, Notices, Mark, vendorColor } from "../ui";
import { t as tr } from "../i18n";
import { ApprovalQueue, PhoneApprovals } from "../approvals";
import { useBreakpoint, atLeast, useSpace, usePanelWidth, Grip, Drawer, usePublishDrawer, contentMin, gap } from "../layout";
import { Canvas, PhoneTasks, useBoardFilters, filterKeep, usePrefs, approvalsOf, BoardBar } from "./canvas";
import { Timeline } from "./board_timeline";
import { sortAgents } from "./canvas_layout";

export function Loading() {
  return <div class="empty" style={{ paddingTop: 140 }}><span class="spin" /></div>;
}

export const templateName: Record<string, string> = {
  "lead-workers": "Lead + workers", "author-reviewer": "Author + reviewer", variants: "Variants", solo: "Solo",
  pipeline: "Pipeline", council: "Council",
};

const sortTasks = (w: Workspace) => [...w.tasks].sort((a, b) =>
  (statusOrder[a.status] ?? 9) - (statusOrder[b.status] ?? 9) || b.updated.localeCompare(a.updated));

/** A pill for an agent's state, in the mockup's words. */
export function StatePill({ a, w }: { a: Agent; w: Workspace }) {
  const waiting = w.approvals.filter((p) => p.session_id === a.id).length;
  if (a.offline) return <span class="pill warn">{tr("Offline")}</span>;
  if (waiting || a.status === "waiting") return <span class="pill waiting">{tr("Waiting for approval")}</span>;
  if (a.role === "lead" && a.status === "running" && teamOf(w, w.tasks.find((t) => t.id === a.task_id)!).some((x) => x.role !== "lead" && x.role !== "subagent" && x.status === "running"))
    return <span class="pill planning">{tr("Coordinating")}</span>;
  const cls = { running: "running", starting: "running", error: "error", done: "", idle: "", queued: "", stopped: "" }[a.status] ?? "";
  return <span class={"pill " + cls}>{tr(stateWord[a.status] ?? a.status)}</span>;
}
const stateWord: Record<string, string> = { running: "Running", starting: "Starting", error: "Error", done: "Done", idle: "Idle", queued: "Queued", stopped: "Stopped", waiting: "Waiting for approval" };

// A name that is only the role's word ("lead", "Lead" from agentd's team
// layer) reads as the role, in the pages' language.
export const roleName = (a: Agent) => (!a.name || (a.role === "lead" && a.name.toLowerCase() === "lead") ? (a.role === "lead" ? tr("Lead") : a.name || a.id) : a.name);

export function Board({ view }: { view: string; task?: string }) {
  const w = useWorkspace();
  const filters = useBoardFilters();
  const prefs = usePrefs();
  const bp = useBreakpoint();
  const space = useSpace();
  const [asideW, setAsideW] = usePanelWidth("boardaside", 340, 300, 380);
  const aw = bp === "W" ? asideW : Math.min(asideW, 300);
  // The right panel docks at W and S while the canvas keeps its minimum;
  // otherwise it is a drawer (LAYOUT.md §1).
  const docked = atLeast(bp, "S") && space - aw - gap * 2 >= contentMin;
  const [drawer, setDrawer] = useState(false);
  usePublishDrawer(!docked && !!w && !isPhone(), tr("Approvals and team messages"), w?.approvals.length ?? 0, () => setDrawer(true));
  if (!w) return <Loading />;
  if (isPhone()) return <PhoneBoard w={w} />;
  const keep = filterKeep(filters, w);
  // Timeline lanes and kanban cards follow the canvas's sort.
  const agents = sortAgents(keep ? w.agents.filter(keep) : w.agents, prefs.sort, approvalsOf(w));
  const tasks = sortTasks(w).filter((t) => !filters.project.length || filters.project.includes(t.project_id));
  // The composer talks to the busiest team in view.
  const cur = tasks.find((t) => agents.some((a) => a.task_id === t.id)) ?? tasks[0];
  return <>
    <main class="stage boardstage" style={{ right: docked ? `calc(var(--inset) * 2 + ${aw}px)` : "var(--inset)" }}>
      <section class="glass graphsec" aria-label={tr("Agent graph")}>
        {w.notices?.length ? <div style={{ padding: "12px 14px 0" }}><Notices list={w.notices} /></div> : null}
        <BoardBar view={view === "columns" || view === "timeline" ? view : "graph"} />
        {!w.tasks.length ? <div class="bd-below"><Empty title={tr("No tasks yet")}>{tr("Start one with New task (⌘N): a lead agent and its team, each in its own worktree.")}</Empty></div>
          : view === "columns" ? <div class="scroll bd-below" style={{ padding: "64px 16px 16px" }}>{agents.length ? <Columns w={w} agents={agents} /> : <Empty title={tr("No agents match the filters.")} />}</div>
          : view === "timeline" ? <div class="bd-below tl2-wrap">{agents.length ? <Timeline w={w} agents={agents} /> : <Empty title={tr("No agents match the filters.")} />}</div>
          : <Canvas w={w} filters={filters} />}
      </section>
      <QuotaStrip w={w} />
    </main>
    {docked ? <BoardAside w={w} task={cur} width={aw} grip={bp === "W" ? <Grip width={asideW} set={setAsideW} side="left" /> : null} />
      : <Drawer open={drawer} close={() => setDrawer(false)} width={360} label={tr("Approvals and team messages")}><BoardAsideBody w={w} task={cur} /></Drawer>}
  </>;
}

const nameOf = (w: Workspace, id: string) => {
  if (id === "you") return tr("You");
  if (id === "*") return tr("Everyone");
  const a = w.agents.find((x) => x.id === id);
  return a ? roleName(a) : id;
};

// ── Columns ────────────────────────────────────────────────

/** Each card a tree (its lead) or a lone agent, in columns by status. */
function Columns({ w, agents: inView }: { w: Workspace; agents: Agent[] }) {
  const cols: [string, string, (a: Agent) => boolean][] = [
    ["waiting", tr("Needs you"), (a) => a.status === "waiting" || a.status === "error"],
    ["running", tr("Working"), (a) => a.status === "running" || a.status === "starting"],
    ["queued", tr("Queued & idle"), (a) => a.status === "queued" || a.status === "idle"],
    ["done", tr("Done"), (a) => a.status === "done" || a.status === "stopped"],
  ];
  const agents = inView.filter((a) => a.role !== "subagent");
  const pname = (taskID: string) => { const t = w.tasks.find((x) => x.id === taskID); return w.projects.find((p) => p.id === t?.project_id)?.name; };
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
              <div class="faint tiny nowrap" style={{ marginTop: 3 }}>{[pname(a.task_id), t?.title].filter(Boolean).join(" · ")}</div>
              {a.activity && <div class="small muted" title={a.activity} style={{ marginTop: 6, lineHeight: 1.35, overflowWrap: "anywhere" }}>{shortPaths(a.activity)}</div>}
              {subs.length > 0 && <div class="faint tiny" style={{ marginTop: 6 }}>{(subs.length === 1 ? tr("1 sub-agent") : tr("{0} sub-agents", subs.length))}</div>}
            </div>;
          })}
        </div>
      </div>;
    })}
  </div>;
}

// ── Quota strip ────────────────────────────────────────────

function QuotaStrip({ w }: { w: Workspace }) {
  const accts = w.accounts.filter((a) => a.windows.length > 0).slice(0, 6);
  if (!accts.length) return null;
  return <section class="glass quotastrip" aria-label={tr("Subscription quotas")} onClick={() => navigate("/quotas")}>
    <span style={{ fontSize: "var(--fs-sm)", fontWeight: 600, whiteSpace: "nowrap" }}>{tr("Quota")}</span>
    {accts.map((a) => {
      const q = tightest(a.windows)!;
      const pct = q.kind === "balance" ? 0 : Math.round(q.used_percent);
      return <div class="q" key={a.id} title={a.label}>
        <div class="row" style={{ fontSize: "var(--fs-xs)", gap: 4 }}><Logo icon={a.icon} name={a.provider} size={11} /><span class="nowrap" style={{ fontWeight: 600 }}>{a.label}</span>
          <span style={{ marginLeft: "auto", color: "var(--text3)" }}>{q.kind === "balance" ? `${q.currency === "CNY" ? "¥" : "$"}${(q.balance ?? 0).toFixed(0)}` : pct + "%"}</span></div>
        <div class="prog thin"><i style={{ width: pct + "%", background: pct >= 95 ? "var(--red)" : pct >= 80 ? "var(--orange)" : vendorColor(a.icon) }} /></div>
        <div class="nowrap" style={{ fontSize: "var(--fs-2xs)", color: "var(--text3)" }}>{tr(windowName[q.kind] ?? q.kind)}{q.reset_at ? " · " + resetText(q.reset_at) : ""}</div>
      </div>;
    })}
  </section>;
}

// ── The aside: approvals and team messages ──────────────────

function BoardAside({ w, task, width, grip }: { w: Workspace; task?: Task; width: number; grip?: preact.ComponentChildren }) {
  return <aside class="glass aside boardaside" style={{ width }} aria-label={tr("Approvals and team messages")}>
    <BoardAsideBody w={w} task={task} />
    {grip}
  </aside>;
}

function BoardAsideBody({ w, task }: { w: Workspace; task?: Task }) {
  // Two tabs: the approval queue (all projects; questions too) and the
  // team's messages. Approvals first whenever something is waiting.
  const [tab, setTab] = useState<"" | "approvals" | "messages">("");
  const n = w.approvals.length;
  const cur = tab || (n ? "approvals" : "messages");
  return <>
    <div role="tablist" class="seg asidetabs">
      <button role="tab" title={tr("↑↓ select · ⏎ allow · ⌘⏎ always allow · ⌫ deny")} aria-selected={cur === "approvals"} class={cur === "approvals" ? "on" : ""} onClick={() => setTab("approvals")}>{tr("Approvals")}{n > 0 && <span class="badge">{n}</span>}</button>
      <button role="tab" aria-selected={cur === "messages"} class={cur === "messages" ? "on" : ""} onClick={() => setTab("messages")}>{tr("Team messages")}</button>
    </div>
    {cur === "approvals" ? <>
      <div class="scroll" style={{ margin: "0 -6px", padding: "2px 6px 6px" }}><ApprovalQueue w={w} keys /></div>
      <a class="tiny" style={{ flex: "none" }} href="#/settings?section=rules" onClick={(e) => { e.preventDefault(); navigate("/settings?section=rules"); }}>{tr("Approval rules")} ›</a>
    </> : <>
      <div class="row"><span class="spacer" /><span class="tiny faint">{tr("Live")}</span></div>
      <Feed w={w} />
      <Composer w={w} task={task} />
    </>}
  </>;
}

export function ApprovalList({ w }: { w: Workspace; compact?: boolean }) {
  return <ApprovalQueue w={w} />;
}

export async function answer(id: string, decision: string) {
  try {
    await Paddock.answer(id, decision);
    workspace.refresh();
  } catch (e) {
    alert(errText(e));
  }
}

function Feed({ w }: { w: Workspace }) {
  const list = w.messages.slice(-12);
  if (!list.length) return <div class="faint small">{tr("The lead and its workers talk on the team bus; their messages show here.")}</div>;
  const ag = (id: string) => w.agents.find((a) => a.id === id);
  return <div class="feed">
    {list.map((m) => <div class="row" key={m.id} style={{ alignItems: "flex-start", gap: 10 }}>
      <Mark icon={ag(m.from)?.icon} name={nameOf(w, m.from)} size={24} />
      <div class="col" style={{ gap: 3 }}>
        <div style={{ fontSize: "var(--fs-xs)", color: "var(--text3)" }}><b style={{ color: "var(--text)" }}>{nameOf(w, m.from)}</b> → {nameOf(w, m.to)} · {clock(m.time)}</div>
        <div class="frost bubble">{m.text}</div>
      </div>
    </div>)}
  </div>;
}

function Composer({ w, task }: { w: Workspace; task?: Task }) {
  const [text, setText] = useState("");
  if (!can(w, "full") || !task?.lead) return <div class="spacer" />;
  const send = async () => {
    const m = text.match(/^@(\S+)\s+([\s\S]+)/);
    let to = "", body = text.trim();
    if (m) {
      const a = teamOf(w, task).find((x) => x.name.toLowerCase() === m[1].toLowerCase() || roleName(x).toLowerCase() === m[1].toLowerCase());
      if (a) { to = a.id; body = m[2].trim(); }
    }
    if (!body) return;
    try { await Paddock.sendTeam(task.id, to, body); setText(""); workspace.refresh(); } catch (e) { alert(errText(e)); }
  };
  return <>
    <div class="spacer" />
    <label class="field">
      <input aria-label={tr("Message the team")} placeholder={tr("@any agent to message it; paste images")} value={text}
        onInput={(e) => setText((e.target as HTMLInputElement).value)} onKeyDown={(e) => e.key === "Enter" && send()} />
      <Icon name="picture" size={16} />
    </label>
  </>;
}

// ── Phone: trees by project, folded, the graph one tap away ──

function PhoneBoard({ w }: { w: Workspace }) {
  const tasks = sortTasks(w);
  return <div class="scroll">
    <div class="ptitle">{tr("Team board")}</div>
    <div class="page col" style={{ gap: 12 }}>
      <PhoneApprovals w={w} />
      <Notices list={w.notices} />
      {tasks.length === 0 && <Empty title={tr("No tasks yet")} />}
      <PhoneTasks w={w} tasks={tasks} />
    </div>
  </div>;
}
