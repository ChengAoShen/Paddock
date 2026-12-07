// Session detail (CONCEPTS §5.3): the team tree, the conversation with
// thinking, tool calls and sub-agents folded into cards, the composer
// (images paste in), and the diff and checkpoints of the worktree.

import { Fragment } from "preact";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { Paddock, Shell, type Agent, type Item, type SessionDetail, type Workspace } from "../mygo";
import {
  useSession, useWorkspace, navigate, back, clock, ago, duration, tokens, isPhone, platform,
  errText, fileToImage, workspace, can, olderItems,
} from "../lib";
import { Logo, Icon, Diff, Empty, Mark } from "../ui";
import { Loading, StatePill, roleName } from "./board";
import { t } from "../i18n";
import { BypassPill, ApprovalItem, modes, setMode } from "../approvals";
import { Dropdown } from "../dropdown";
import { useBreakpoint, atLeast, useSpace, usePanelWidth, Grip, Drawer, contentMin, gap } from "../layout";
import { createPortal } from "preact/compat";
import { NodeMenuButton, SplitLink, RoleName } from "../treeops";
import { SplitButton, useSplitShortcut, SplitSelectionButton, useMessageMenu, longPress, SplitInline, useSplitState, SplitAtNote } from "../split";

const fileSize = (n: number) => n < 1024 ? n + " B" : n < 1 << 20 ? Math.round(n / 1024) + " KB" : (n / (1 << 20)).toFixed(1) + " MB";

// The website's demo serves the files beside its pages (paddockFiles).
export const fileSrc = (ref: string) => (globalThis as { paddockFiles?: (ref: string) => string }).paddockFiles?.(ref) ?? "/_files/" + encodeURIComponent(ref);

export function md(text: string) {
  return DOMPurify.sanitize(marked.parse(text, { async: false, gfm: true, breaks: false }) as string);
}

export function Session({ id }: { id?: string }) {
  const w = useWorkspace();
  const { detail, error, reload } = useSession(id);
  // The worktree's changes open beside the conversation on demand, so the
  // conversation keeps its width.
  const [side, setSideState] = useState(() => localStorage.getItem("paddock.sessside") === "1");
  const setSide = (v: boolean) => { localStorage.setItem("paddock.sessside", v ? "1" : "0"); setSideState(v); };
  const [phoneTab, setPhoneTab] = useState<"chat" | "changes">("chat");
  const bp = useBreakpoint();
  const space = useSpace();
  const [treeW0, setTreeW] = usePanelWidth("sesstree", 272, 220, 320);
  const [sideW0, setSideW] = usePanelWidth("sessside", 340, 300, 380);
  const [treeFly, setTreeFly] = useState(false);
  // LAYOUT.md §4, by the space there is: the tree narrows at S; the
  // changes become a drawer before the tree goes; then the tree goes too
  // (its button in the header opens it over the conversation).
  const treeW = bp === "W" ? treeW0 : Math.min(treeW0, 240);
  const sideW = bp === "W" ? sideW0 : Math.min(sideW0, 300);
  const fits = (tree: boolean, sd: boolean) => space - (tree ? treeW + gap : 0) - (sd ? sideW + gap : 0) - gap >= contentMin;
  const treeOn = atLeast(bp, "S") && fits(true, false);
  const sideDocked = side && fits(treeOn, true);
  useSplitShortcut(can(w, "full") ? id : undefined);

  if (!id) return <Empty title={t("No session")} />;
  if (detail === undefined && !error) return <Loading />;
  if (!detail) return <div class="scroll"><div class="page"><Empty title={t("Session not found")}>{error}</Empty></div></div>;

  if (isPhone()) {
    return <div class="session" style={{ display: "flex", flexDirection: "column" }}>
      <div class="backbar">
        <button class="btn ghost" style={{ color: "var(--accent)", padding: "0 4px", fontSize: 16 }} onClick={() => back("/sessions")}><Icon name="chevron.left" size={18} />{t("Back")}</button>
        <span class="spacer" />
        <div class="seg"><button class={phoneTab === "chat" ? "on" : ""} onClick={() => setPhoneTab("chat")}>{t("Chat")}</button><button class={phoneTab === "changes" ? "on" : ""} onClick={() => setPhoneTab("changes")}>{t("Changes")}</button></div>
      </div>
      <SessHead d={detail} />
      {phoneTab === "chat" ? <Conversation d={detail} w={w} reload={reload} /> : <div class="scroll"><Changes d={detail} /></div>}
    </div>;
  }

  const changes = <div class="scroll" style={{ margin: "0 -16px", padding: "0 2px" }}><Changes d={detail} /></div>;
  return <>
    {treeOn && <aside class="glass aside sesstree" style={{ width: treeW }} aria-label={t("Agent tree")}>
      <TeamTree d={detail} w={w} />
      {bp === "W" && <Grip width={treeW0} set={setTreeW} side="right" />}
    </aside>}
    <main class="glass sessmain" style={{ left: treeOn ? `calc(var(--nav-space) + ${treeW + gap}px)` : "var(--nav-space)", right: sideDocked ? `calc(var(--inset) * 2 + ${sideW}px)` : "var(--inset)" }}>
      <SessHead d={detail} side={side} onSide={() => setSide(!side)} onTree={treeOn ? undefined : () => setTreeFly(true)} />
      <Conversation d={detail} w={w} reload={reload} />
    </main>
    {sideDocked && <aside class="glass aside sessright" style={{ width: sideW }} aria-label={t("Changes")}>
      {changes}
      {bp === "W" && <Grip width={sideW0} set={setSideW} side="left" />}
    </aside>}
    {side && !sideDocked && <Drawer open close={() => setSide(false)} width={360} label={t("Changes")}>{changes}</Drawer>}
    {treeFly && !treeOn && <Drawer open close={() => setTreeFly(false)} width={300} label={t("Agent tree")} left><TeamTree d={detail} w={w} /></Drawer>}
  </>;
}

const roleNameOf = (all: Agent[], id: string) => { const a = all.find((x) => x.id === id); return a ? roleName(a) : id; };

/** At a fork point the conversation branches: move between the branches. */
function BranchSwitch({ d, w, item }: { d: SessionDetail; w?: Workspace; item: string }) {
  if (!w) return null;
  const origin = d.agent.origin_item === item ? d.agent.origin! : d.agent.id;
  const forks = w.agents.filter((a) => a.origin === origin && a.origin_item === item);
  if (!forks.length) return null;
  const list = [w.agents.find((a) => a.id === origin) ?? d.agent, ...forks];
  const i = Math.max(0, list.findIndex((a) => a.id === d.agent.id));
  const go = (j: number) => navigate("/session/" + list[(j + list.length) % list.length].id);
  return <div class="branchsw" role="group" aria-label={t("Branches")}>
    <span class="line" />
    <button class="iconbtn" onClick={() => go(i - 1)} aria-label={t("Previous branch")}><Icon name="chevron.left" size={12} /></button>
    <span class="small"><span class="cq-lbl">{t("Branch")} </span>{i + 1}/{list.length}</span>
    <button class="iconbtn" onClick={() => go(i + 1)} aria-label={t("Next branch")}><Icon name="chevron.right" size={12} /></button>
    <span class="tiny faint nowrap">{list.map((a) => (a.origin ? "⑂ " : "") + roleName(a) + " · " + a.program_name).join("  ·  ")}</span>
    <span class="line" />
  </div>;
}

function TeamTree({ d, w }: { d: SessionDetail; w?: Workspace }) {
  // This agent's tree: up to its root, then everything under it, forks
  // nested under the session they were forked from.
  const all = w?.agents.length ? w.agents : d.team.length ? d.team : [d.agent];
  const up = (a: Agent) => a.parent_id || a.origin || "";
  let root = all.find((a) => a.id === d.agent.id) ?? d.agent;
  for (let i = 0; i < 20 && up(root); i++) { const p = all.find((a) => a.id === up(root)); if (!p) break; root = p; }
  const rows: [Agent, number][] = [];
  const walk = (a: Agent, depth: number) => { rows.push([a, depth]); all.filter((k) => up(k) === a.id && k.id !== a.id).forEach((k) => walk(k, depth + 1)); };
  walk(root, 0);
  const dot = (a: Agent) => a.offline ? "var(--orange)" : ({ running: "var(--green)", starting: "var(--green)", waiting: "var(--orange)", error: "var(--red)" } as Record<string, string>)[a.status] ?? "var(--gray)";
  return <>
    <div class="sectlabel" style={{ padding: "0 6px 4px", fontSize: "var(--fs-xs)" }}>{t("This agent tree")}</div>
    <div class="col" style={{ gap: 6, overflow: "auto", minHeight: 0 }}>
      {rows.map(([a, depth]) => {
        const sub = a.role === "subagent";
        const label = (a.origin ? "⑂ " : "") + (sub ? a.name : `${roleName(a)} · ${a.program_name}`);
        const note = a.id === d.agent.id ? t("Current session") : a.origin ? t("Forked from {0}", roleNameOf(all, a.origin)) : sub ? `${t("Sub-agent")} · ${t(a.status === "done" ? "Done" : a.status === "running" ? "Running" : a.status)}` : a.activity || t(a.status);
        return <Fragment key={a.id}><a class={"treerow" + (a.id === d.agent.id ? " on" : "")} style={{ marginLeft: depth * 16 }} href={"#/session/" + a.id}
          onClick={(e) => { e.preventDefault(); navigate("/session/" + (sub && a.parent_id ? a.parent_id : a.id), true); }}>
          <Mark icon={a.icon} name={a.program_name} size={22} />
          <span class="col" style={{ gap: 0, lineHeight: 1.3, minWidth: 0 }}><b class="nowrap">{label}</b>{a.split_at ? <SplitAtNote a={a} w={w ?? undefined} /> : <span class="nowrap" style={{ color: "var(--text3)", fontSize: "var(--fs-xs)" }}>{note}</span>}</span>
          <NodeMenuButton a={a} w={w ?? undefined} />
          <span class="dot" style={{ marginLeft: "auto", background: dot(a) }} />
        </a><SplitLink a={a} w={w ?? undefined} indent={depth * 16 + 30} /></Fragment>;
      })}
      {d.plan.length > 0 && <>
        <div class="sectlabel" style={{ padding: "10px 6px 2px", fontSize: "var(--fs-xs)" }}>{t("Plan")}</div>
        {d.plan.map((p, i) => <div key={i} class="row small" style={{ alignItems: "flex-start", padding: "0 6px" }}>
          <span style={{ width: 14, flex: "none", color: p.status === "completed" ? "var(--green-fg)" : p.status === "in_progress" ? "var(--accent-ink)" : "var(--text3)" }}>
            <Icon name={p.status === "completed" ? "check" : p.status === "in_progress" ? "chevron.right" : "circle"} size={12} /></span>
          <span style={{ color: p.status === "completed" ? "var(--text3)" : undefined, textDecoration: p.status === "completed" ? "line-through" : undefined }}>{p.content}</span>
        </div>)}
      </>}
    </div>
    <div class="spacer" />
  </>;
}

// SessHead: the session's header inside its panel (§5.3 会话面板): the
// agent's name (double-click renames), its state and machine, the branch
// switcher where the conversation forks, 对话/终端, and the operations
// menu. Usage is muted text, its detail on hover.
function SessHead({ d, side, onSide, onTree }: { d: SessionDetail; side?: boolean; onSide?: () => void; onTree?: () => void }) {
  const a = d.agent;
  const w = useWorkspace();
  const fail = (e: unknown) => alert(errText(e));
  const machine = a.device && a.device !== w?.hub.name ? a.device : t("This machine");
  const term = a.view === "terminal";
  const showTerm = () => (can(w, "full") && !term ? Paddock.setView(a.id, "terminal") : Promise.resolve()).then(() => Shell.openTerminal(a.id)).catch(fail);
  return <div class="sesshead">
    {onTree && <button class="iconbtn lg" onClick={onTree} aria-label={t("Agent tree")} title={t("Agent tree")}><Icon name="board" size={16} /></button>}
    <Mark icon={a.icon} name={a.program_name} size={28} />
    <div class="sh-name">
      <div class="row" style={{ gap: 8, minWidth: 0 }}>
        <h1 class="nowrap"><RoleName a={a} w={w ?? undefined} /></h1>
        {w && <StatePill a={a} w={w} />}
      </div>
      <div class="sh-meta nowrap" title={`${tokens(a.tokens_in)} ${t("Input")} · ${tokens(a.tokens_out)} ${t("Output")} · $${a.cost_usd.toFixed(2)} · ${a.turns} ${t("turns")}`}>
        {a.program_name} · {machine}{a.branch ? <span class="cq-branch"> · {a.branch}</span> : ""}<span class="cq-tokens"> · {tokens(a.tokens_in + a.tokens_out)} tokens</span>{d.account && <span class="cq-acct nowrap" title={t("The account the gateway answers this session with")}> · {d.account}</span>}
      </div>
    </div>
    <div class="spacer" />
    {w && <HeadBranches d={d} w={w} />}
    {!isPhone() && platform.terminal && <div class="seg" role="tablist" aria-label={t("View")}>
      <button role="tab" aria-selected={!term} class={!term ? "on" : ""} onClick={() => term && can(w, "full") && Paddock.setView(a.id, "conversation").catch(fail)}>{t("Conversation")}</button>
      <button role="tab" aria-selected={term} class={term ? "on" : ""} onClick={showTerm}>{t("Terminal")}</button>
    </div>}
    {can(w, "full") && !isPhone() && <SplitButton sessionId={a.id} />}
    {onSide && <button class={"btn sm" + (side ? " on" : "")} aria-pressed={side} onClick={onSide} title={t("The worktree's changes and checkpoints")}>
      <Icon name="sidebar.right" size={15} /><span class="cq-lbl">{t("Changes")}{d.files.length ? " · " + d.files.length : ""}</span>{d.files.length ? <span class="cq-badge badge">{d.files.length}</span> : null}</button>}
    {can(w, "full") && <Ops d={d} w={w} />}
  </div>;
}

/** HeadBranches: "分支 1/3" in the header when this conversation has
 *  forks (or is one); the arrows move between them. */
function HeadBranches({ d, w }: { d: SessionDetail; w: Workspace }) {
  const origin = d.agent.origin || d.agent.id;
  const list = [w.agents.find((a) => a.id === origin) ?? d.agent, ...w.agents.filter((a) => a.origin === origin)];
  if (list.length < 2) return null;
  const i = Math.max(0, list.findIndex((a) => a.id === d.agent.id));
  const go = (j: number) => navigate("/session/" + list[(j + list.length) % list.length].id);
  return <div class="sh-branch" role="group" aria-label={t("Branches")} title={list.map((a) => roleName(a)).join(" · ")}>
    <button class="iconbtn" onClick={() => go(i - 1)} aria-label={t("Previous branch")}><Icon name="chevron.left" size={14} /></button>
    <span class="small">{t("Branch {0}/{1}", i + 1, list.length)}</span>
    <button class="iconbtn" onClick={() => go(i + 1)} aria-label={t("Next branch")}><Icon name="chevron.right" size={14} /></button>
  </div>;
}

function Conversation({ d, w, reload }: { d: SessionDetail; w?: Workspace; reload: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  // Split (CONCEPTS.md §5.1): a message's menu and a selection's 拆出 open
  // the split panel; what split off folds in after the message it left.
  const sid = d.agent.id, full = can(w, "full");
  const st = useSplitState(sid);
  const mm = useMessageMenu(sid);
  // What fell out of the in-memory window (the "older" notice stands for
  // it) loads on demand, a page at a time, above what is there.
  const [earlier, setEarlier] = useState<Item[]>([]);
  const [noMore, setNoMore] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const keep = useRef<number | null>(null);
  useEffect(() => { setEarlier([]); setNoMore(false); }, [sid]);
  const hasOlder = d.items[0]?.id === "older";
  const shown = hasOlder ? d.items.slice(1) : d.items;
  const loadOlder = async () => {
    const first = earlier[0] ?? shown[0];
    if (!first || loadingOlder) return;
    setLoadingOlder(true);
    try {
      const got = await olderItems(sid, first.id, 100);
      if (ref.current) keep.current = ref.current.scrollHeight - ref.current.scrollTop;
      if (!got?.length) setNoMore(true); else setEarlier((e) => [...got, ...e]);
    } catch { setNoMore(true); } finally { setLoadingOlder(false); }
  };
  // Prepending keeps the view where it was.
  useLayoutEffect(() => {
    const el = ref.current;
    if (el && keep.current != null) { el.scrollTop = el.scrollHeight - keep.current; keep.current = null; }
  }, [earlier]);
  const items = [...earlier, ...shown];
  const stick = useRef(true);
  useEffect(() => {
    const el = ref.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [d.items.length, d.items[d.items.length - 1]?.text]);
  return <>
    <div class="scroll" ref={ref} onScroll={(e) => {
      const el = e.currentTarget as HTMLDivElement;
      stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
    }}>
      <div class="items col760" data-split-scope>
        {d.items.length === 0 && <Empty title={t("No messages yet")}>{t("Send the first prompt below.")}</Empty>}
        {hasOlder && !noMore && <button class="btn sm ghost older-btn" disabled={loadingOlder} onClick={loadOlder}>
          {loadingOlder ? <span class="spin" /> : <Icon name="history" size={13} />}{t("Load earlier messages")}</button>}
        {items.map((it) => <Fragment key={it.id}>
          <div class="itemw" data-item={it.id} onContextMenu={full && splittable(it) ? (e) => mm.open(e as MouseEvent, it.id, it.time) : undefined}
            {...(full && isPhone() && splittable(it) ? longPress(sid, it.id) : {})}><ItemView it={it} w={w} /></div>
          <SplitInline sessionId={sid} itemId={it.id} st={st} />
          <BranchSwitch d={d} w={w} item={it.id} />
        </Fragment>)}
        {st && items.length > 0 && <SplitInline sessionId={sid} st={st} except={new Set(items.map((x) => x.id))} />}
        {d.busy && <div class="row muted small"><span class="spin" />{t("Working…")}</div>}
      </div>
    </div>
    {full && <SplitSelectionButton sessionId={sid} />}
    {mm.menu}
    {can(w, "full") ? <Composer d={d} w={w} onSent={reload} /> : <div class="composer readonly faint small">{can(w, "approve") ? t("This device can view and approve; messages need full permission.") : t("This device can only view; messages need full permission.")}</div>}
  </>;
}

/** Messages and steps of work can be split from; the "older" notice and
 *  checkpoints can't. */
const splittable = (it: Item) => it.id !== "older" && it.kind !== "checkpoint";

const sysLabel: Record<string, string> = {
  merge: "Paddock asked the agent to merge the lines' branches", rejoin: "Lines joined back: their digest",
  split: "Paddock: a split line's context", fork: "Paddock: this branch's context", handoff: "Paddock: the work handed over",
  rewind: "Paddock: the conversation was rewound",
};

function ItemView({ it, w }: { it: Item; w?: Workspace }) {
  switch (it.kind) {
    case "user": {
      // What Paddock itself told the agent (a split's context, a merge, a
      // rejoin's digest…) is not the person's message: a folded note
      const sys = /^\[Paddock (\w+)\]\s*/.exec(it.text ?? "");
      if (sys && !it.images?.length) {
        return <details class="fold thought sysmsg">
          <summary><Icon name="chevron.right" size={11} class="chev" /><Icon name={({ merge: "rejoin", rejoin: "rejoin", split: "split", fork: "fork" } as Record<string, string>)[sys[1]] ?? "suggest"} size={13} /><span class="muted">{t(sysLabel[sys[1]] ?? "Paddock told the agent")}</span></summary>
          <div class="body" style={{ whiteSpace: "pre-wrap" }}>{(it.text ?? "").slice(sys[0].length)}</div>
        </details>;
      }
      return <div class="bubble user">
        {it.text && <div style={{ whiteSpace: "pre-wrap" }}>{it.text}</div>}
        {it.images?.map((im, i) => <img key={i} src={im.url} alt="" />)}
        {it.files?.length ? <div class="fchips">{it.files.map((f, i) => <span key={i} class="fchip"><Icon name="doc" size={13} /><span class="nowrap">{f}</span></span>)}</div> : null}
      </div>;
    }
    case "agent":
      return <div class="agentmsg" onClick={copyCode} dangerouslySetInnerHTML={{ __html: codeBlocks(md(it.text ?? "")) }} />;
    case "thought":
      return <details class="fold thought">
        <summary><Icon name="chevron.right" size={11} class="chev" /><Icon name="brain" size={13} /><span class="muted">{t("Thinking")}{it.duration ? ` · ${duration(it.duration)}` : ""}</span></summary>
        <div class="body">{it.text}</div>
      </details>;
    case "tool": {
      const tc = it.tool!;
      const st = tc.status === "completed" ? "done" : tc.status === "failed" ? "error" : tc.status === "pending" ? "waiting" : "running";
      const target = tc.locations?.[0];
      return <details class="toolcard">
        <summary>
          <Icon name={toolIcon[tc.kind] ?? "wrench"} size={15} class="tk" />
          <span class="ta nowrap">{tc.title}</span>
          {target && <span class="tt mono nowrap" title={target}>{target}</span>}
          <span class="spacer" />
          {it.duration ? <span class="td">{duration(it.duration)}</span> : null}
          <span class={"tdot " + st} title={t(st === "done" ? "Done" : st === "error" ? "Error" : st === "waiting" ? "Waiting" : "Running")} />
          <Icon name="chevron.down" size={14} class="chev" />
        </summary>
        <div class="body col">
          {tc.input && <pre>{tc.input}</pre>}
          {tc.diff && <Diff text={tc.diff} max={40} />}
          {tc.output && <pre class="out">{tc.output}</pre>}
        </div>
      </details>;
    }
    case "subagent": {
      const sub = it.sub!;
      const done = sub.status === "done" || sub.status === "completed";
      const state = <span style={{ fontWeight: 600, color: done ? "var(--green-fg)" : sub.status === "error" ? "var(--red-fg)" : "var(--accent-ink)" }}>{t(done ? "Done" : sub.status === "error" ? "Error" : "Running")}{sub.duration ? " · " + duration(sub.duration) : ""}</span>;
      // A sub-agent inside this session (Claude Code's Task tool): its steps fold under it.
      if (!sub.session_id) return <details class="toolcard subcard">
        <summary>
          <Icon name="people" size={15} class="tk" />
          <span class="ta nowrap">{t("Sub-agent")} · {sub.name}</span>
          <span class="tt nowrap grow">{sub.task}</span>
          <span class="td">{t("{0} tool calls").replace("{0}", String(sub.tools))}</span>
          {state}
          <Icon name="chevron.down" size={14} class="chev" />
        </summary>
        <div class="body col">
          {sub.summary && <div class="subsum">{sub.summary}</div>}
          {(sub.steps ?? []).map((s) => s && <div class="substep row" key={s.id}>
            <Icon name={toolIcon[s.kind] ?? "wrench"} size={13} class="tk" />
            <span class="nowrap grow">{s.title}</span>
            {s.locations?.[0] && <span class="mono faint tiny nowrap">{s.locations[0]}</span>}
            <span class={"tdot " + (s.status === "completed" ? "done" : s.status === "failed" ? "error" : "running")} />
          </div>)}
        </div>
      </details>;
      return <div class="frost itemcard click" onClick={() => navigate("/session/" + sub.session_id)}>
        <div class="row">
          <b>{t("Sub-agent")} · {sub.name}</b>
          <span class="nowrap grow" style={{ color: "var(--text3)" }}>{sub.task}</span>
          <span style={{ fontWeight: 600, color: done ? "var(--green-fg)" : sub.status === "error" ? "var(--red-fg)" : "var(--accent-ink)" }}>{t(done ? "Done" : sub.status === "error" ? "Error" : "Running")} · {duration(sub.duration)}</span>
        </div>
        {sub.summary && <div style={{ color: "var(--text2)", marginTop: 4 }}>{sub.summary}</div>}
      </div>;
    }
    case "deliverable": {
      const dl = w?.deliverables.find((x) => x.id === it.deliverable);
      if (!dl) return null;
      return <div class="card inlinedlv click" onClick={() => navigate("/deliverables/" + dl.id)}>
        {dl.kind === "image" ? <img src={fileSrc("dlv:" + dl.id)} alt="" /> : <div style={{ width: 52, height: 52, display: "grid", placeItems: "center", background: "var(--bg2)", borderRadius: 8 }}><Icon name={kindIcon[dl.kind] ?? "doc"} size={22} /></div>}
        <div class="grow">
          <div class="faint tiny">{t("Deliverable")} · v{dl.version}</div>
          <b>{dl.title}</b>
          <div class="faint tiny mono">{dl.path}</div>
        </div>
        <Icon name="chevron.right" size={14} />
      </div>;
    }
    case "permission": {
      const p = w?.approvals.find((x) => x.id === it.approval);
      if (p && w) return <ApprovalItem p={p} w={w} />;
      return <div class="card tight permission">
        <div class="row"><Icon name="checkmark.shield" size={14} /><b class="small grow">{it.text}</b><span class="faint small">{t("Answered")}</span></div>
      </div>;
    }
    case "checkpoint":
      return <div class="notice-item row gap4"><Icon name="restore" size={12} />{it.text} · {clock(it.time)}</div>;
    case "error":
      return <div class="err-item">{it.text}</div>;
    default:
      return <div class="notice-item">{it.text}</div>;
  }
}

const toolIcon: Record<string, string> = { edit: "code", execute: "terminal", read: "doc", fetch: "globe", search: "search", think: "brain", delete: "trash", move: "arrow.right" };

/** codeBlocks gives each fenced block a header: its language and Copy. */
function codeBlocks(html: string) {
  return html.replace(/<pre><code(?: class="language-([\w+#-]+)")?>/g, (_m, lang) =>
    `<div class="codeblk"><div class="codehd"><span>${lang || "text"}</span><button type="button" class="copy">${t("Copy")}</button></div><pre><code${lang ? ` class="language-${lang}"` : ""}>`)
    .replace(/<\/code><\/pre>/g, "</code></pre></div>");
}

function copyCode(e: MouseEvent) {
  const b = (e.target as HTMLElement).closest(".copy");
  if (!b) return;
  const code = b.closest(".codeblk")?.querySelector("code")?.textContent ?? "";
  navigator.clipboard?.writeText(code).then(() => { b.textContent = t("Copied"); setTimeout(() => (b.textContent = t("Copy")), 1500); });
}

export const kindIcon: Record<string, string> = { image: "image", pdf: "doc", markdown: "doc", code: "code", diff: "code", html: "globe" };

interface Pasted { data: string; mime: string; url: string; }

// Composer: a large rounded glass card floating at the bottom. The input
// on top; below it attach, the agent+model pill and the permission-mode
// pill on the left, and a round send button on the right that becomes
// stop while the agent works.
function Composer({ d, w, onSent }: { d: SessionDetail; w?: Workspace; onSent: () => void }) {
  const [text, setText] = useState("");
  const [images, setImages] = useState<Pasted[]>([]);
  const [files, setFiles] = useState<{ name: string; data: string; size: number }[]>([]);
  const [over, setOver] = useState(false);
  const [sending, setSending] = useState(false);
  const [sel, setSel] = useState(0);
  const file = useRef<HTMLInputElement>(null);
  const photo = useRef<HTMLInputElement>(null);
  const ta = useRef<HTMLTextAreaElement>(null);
  const slash = text.startsWith("/") && !text.includes(" ") && !text.includes("\n");
  const cmds = useMemo(() => (slash ? d.commands.filter((c) => ("/" + c.name).startsWith(text)).slice(0, 8) : []), [slash, text, d.commands]);
  useEffect(() => {
    const el = ta.current;
    if (el) { el.style.height = "auto"; el.style.height = Math.min(200, el.scrollHeight) + "px"; }
  }, [text]);

  // Images go to the agent as images; any other file is saved in the
  // session's directory (.paddock/attachments) and handed to it there.
  const add = async (picked: File[]) => {
    const imgs = await Promise.all(picked.filter((f) => f.type.startsWith("image/")).map(fileToImage));
    setImages((cur) => [...cur, ...imgs].slice(0, 6));
    const big = picked.find((f) => !f.type.startsWith("image/") && f.size > 32 << 20);
    if (big) alert(t("{0} is larger than 32 MB.").replace("{0}", big.name));
    const docs = await Promise.all(picked.filter((f) => !f.type.startsWith("image/") && f.size <= 32 << 20)
      .map(async (f) => ({ name: f.name, size: f.size, data: (await fileToImage(f)).data })));
    setFiles((cur) => [...cur, ...docs].slice(0, 10));
  };
  const picked = (e: Event) => { const el = e.target as HTMLInputElement; add(Array.from(el.files ?? [])); el.value = ""; };
  const send = async () => {
    if (!text.trim() && !images.length && !files.length) return;
    setSending(true);
    try {
      await Paddock.prompt(d.agent.id, { text, images: images.map(({ data, mime }) => ({ data, mime })), files: files.map(({ name, data }) => ({ name, data })) });
      setText(""); setImages([]); setFiles([]);
      onSent();
      workspace.refresh();
    } catch (e) {
      alert(errText(e));
    } finally {
      setSending(false);
    }
  };
  const a = d.agent;
  const disabled = a.status === "stopped" || a.status === "exited";
  const working = a.status === "running" || d.busy;
  const empty = !text.trim() && !images.length && !files.length;
  const dropping = (e: DragEvent) => !disabled && Array.from(e.dataTransfer?.types ?? []).includes("Files");
  return <div class="composer">
    <div class={"cbox glass col760" + (over ? " dropover" : "")}
      onDragOver={(e) => { if (dropping(e)) { e.preventDefault(); setOver(true); } }}
      onDragLeave={(e) => { if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node)) setOver(false); }}
      onDrop={(e) => { if (dropping(e)) { e.preventDefault(); setOver(false); add(Array.from(e.dataTransfer?.files ?? [])); } }}>
      {cmds.length > 0 && <div class="card slashmenu">
        {cmds.map((c, i) => <div key={c.name} class={"opt" + (i === sel ? " on" : "")} onMouseDown={(e) => { e.preventDefault(); setText("/" + c.name + " "); }}>
          <b class="mono">/{c.name}</b><span class="muted nowrap">{c.description}</span></div>)}
      </div>}
      {images.length > 0 && <div class="thumbs">{images.map((im, i) =>
        <div key={i} class="thumb">
          <img src={im.url} alt="" />
          <button class="x" aria-label={t("Remove")} onClick={() => setImages(images.filter((_, j) => j !== i))}><Icon name="xmark" size={10} /></button>
        </div>)}</div>}
      {files.length > 0 && <div class="fchips">{files.map((f, i) =>
        <span key={i} class="fchip"><Icon name="doc" size={13} /><span class="nowrap">{f.name}</span><span class="faint">{fileSize(f.size)}</span>
          <button class="x" aria-label={t("Remove")} onClick={() => setFiles(files.filter((_, j) => j !== i))}><Icon name="xmark" size={10} /></button></span>)}</div>}
      <textarea ref={ta} rows={2} value={text} disabled={disabled} aria-label={t("Send a message")}
        placeholder={disabled ? t("This session has stopped. Resume it to continue.") : t("Send a message, paste or drop images and files, @ to mention another agent")}
        onInput={(e) => { setText((e.target as HTMLTextAreaElement).value); setSel(0); }}
        onPaste={(e) => {
          const files = Array.from(e.clipboardData?.files ?? []);
          if (files.length) { e.preventDefault(); add(files); }
        }}
        onKeyDown={(e) => {
          if (cmds.length && (e.key === "ArrowDown" || e.key === "ArrowUp")) { e.preventDefault(); setSel((sel + (e.key === "ArrowDown" ? 1 : cmds.length - 1)) % cmds.length); return; }
          if (cmds.length && e.key === "Tab") { e.preventDefault(); setText("/" + cmds[sel].name + " "); return; }
          if (e.key === "Enter" && !e.shiftKey && !e.isComposing && !isPhone()) { e.preventDefault(); send(); }
        }} />
      <div class="cbar">
        {/* A phone opens its photo library only for an image-only picker and
            its file browser for any other, so there it gets both buttons. */}
        <input ref={file} type="file" multiple hidden onChange={picked} />
        <input ref={photo} type="file" accept="image/*" multiple hidden onChange={picked} />
        {isPhone() && <button class="iconbtn" aria-label={t("Add photos")} title={t("Add photos")} onClick={() => photo.current?.click()}><Icon name="picture" size={16} /></button>}
        <button class="iconbtn" aria-label={t(isPhone() ? "Attach files" : "Attach images or files")} title={t(isPhone() ? "Attach files" : "Attach images or files")} onClick={() => file.current?.click()}><Icon name="paperclip" size={16} /></button>
        <ModelPill d={d} w={w} />
        <ModePill a={a} may={can(w, "approve")} />
        <BypassPill a={a} small />
        <span class="spacer" />
        {disabled ? <button class="btn sm" onClick={() => Paddock.control(a.id, "resume").catch((e) => alert(errText(e)))}>{t("Resume")}</button>
          : working && empty ? <button class="sendbtn stop" aria-label={t("Stop")} title={t("Stop")} onClick={() => Paddock.control(a.id, "cancel").catch((e) => alert(errText(e)))}><Icon name="stop" size={14} weight="fill" /></button>
          : <button class="sendbtn" aria-label={t("Send")} title={t("Send") + " (⏎)"} disabled={sending || empty} onClick={send}>{sending ? <span class="spin" /> : <Icon name="arrow.up" size={16} />}</button>}
      </div>
    </div>
  </div>;
}

/** ModePill: the permission mode as a pill; bypass asks for how long. */
function ModePill({ a, may }: { a: Agent; may: boolean }) {
  const cur = a.mode || "ask";
  const opts = [
    ...modes.filter(([k]) => k !== "bypass").map(([k, l, help]) => ({ value: k, label: t(l), hint: t(help) })),
    { value: "bypass:30", label: t("bypass · 30 minutes"), hint: t("Everything goes ahead without asking, except dangerous operations.") },
    { value: "bypass:120", label: t("bypass · 2 hours"), hint: t("Everything goes ahead without asking, except dangerous operations.") },
    { value: "bypass:0", label: t("bypass · until I revoke it"), hint: t("Everything goes ahead without asking, except dangerous operations.") },
  ];
  const value = cur === "bypass" ? (opts.find((o) => o.value === "bypass:" + (a.mode_until ? "30" : "0"))?.value ?? "bypass:0") : cur;
  return <Dropdown icon={cur === "plan" ? "eye" : cur === "edits" ? "code" : cur === "bypass" ? "bolt" : "checkmark.shield"} class={"pillpick mode" + (cur === "bypass" ? " gold" : "")} size="sm" disabled={!may} value={value} title={t("Permission mode")}
    options={opts} onChange={(v) => { const [m, min] = String(v).split(":"); setMode(a.id, m, Number(min || 0)); }} />;
}

/** ModelPill: the agent and model; opens the models grouped by vendor,
 *  with search, each vendor's remaining quota, and whether a model comes
 *  from a subscription or a pool. Choosing one continues the conversation
 *  there (the same agent with the full history, or another agent). */
function ModelPill({ d, w }: { d: SessionDetail; w?: Workspace }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const a = d.agent;
  const may = can(w, "full");
  const models = w?.models ?? [];
  const iconOf = (id: string) => models.find((m) => m.id === id)?.icon;
  const vendors = new Map<string, { icon: string; items: { id: string; name: string; pool: boolean; own: boolean }[] }>();
  const push = (key: string, icon: string, it: { id: string; name: string; pool: boolean; own: boolean }) => {
    if (!vendors.has(key)) vendors.set(key, { icon, items: [] });
    const v = vendors.get(key)!;
    if (!v.items.some((x) => x.id === it.id)) v.items.push(it);
  };
  for (const m of d.models) push(m.value.startsWith("group/") ? "group" : iconOf(m.value) || a.icon, m.value.startsWith("group/") ? "group" : iconOf(m.value) || a.icon, { id: m.value, name: m.name || m.value, pool: m.value.startsWith("group/"), own: true });
  for (const m of models) push(m.group ? "group" : m.icon || "other", m.group ? "group" : m.icon || "other", { id: m.id, name: m.id, pool: !!m.group, own: false });
  const quota = (icon: string) => {
    const acc = (w?.accounts ?? []).filter((x) => x.icon === icon && x.windows.length);
    if (!acc.length) return "";
    const left = Math.max(...acc.map((x) => 100 - Math.max(...x.windows.map((wd) => wd.used_percent))));
    return t("{0}% left", Math.max(0, Math.round(left)));
  };
  const vendorName = (icon: string) => icon === "group" ? t("Pools") : (w?.programs ?? []).find((p) => p.icon === icon)?.name ?? (w?.accounts ?? []).find((x) => x.icon === icon)?.provider ?? icon;
  const progFor = (icon: string) => (w?.programs ?? []).find((p) => p.installed && p.icon === icon);
  const pick = async (m: { id: string; own: boolean }, icon: string) => {
    setOpen(false);
    const prog = m.own ? a.program : progFor(icon)?.id ?? a.program;
    setBusy(true);
    try {
      const id = await Paddock.handoff(a.id, { agent: prog, model: m.id, how: prog === a.program ? "full" : "summary" });
      workspace.refresh();
      if (id) navigate("/session/" + id);
    } catch (e) { alert(errText(e)); } finally { setBusy(false); }
  };
  const ql = q.trim().toLowerCase();
  const groups = [...vendors.entries()].map(([k, v]) => [k, { ...v, items: v.items.filter((x) => !ql || (x.name + " " + vendorName(v.icon)).toLowerCase().includes(ql)) }] as const)
    .filter(([, v]) => v.items.length)
    .sort(([x], [y]) => (x === (iconOf(a.model ?? "") || a.icon) ? -1 : y === (iconOf(a.model ?? "") || a.icon) ? 1 : x === "group" ? 1 : y === "group" ? -1 : 0));
  return <>
    <button ref={btn} class={"pillpick model" + (open ? " open" : "")} disabled={!may || busy} onClick={() => setOpen(!open)} aria-haspopup="listbox" aria-expanded={open}
      title={t("Agent and model")}>
      {busy ? <span class="spin" /> : <Logo icon={iconOf(a.model ?? "") || a.icon} name={a.program_name} size={14} />}
      <span class="nowrap pm-text"><span class="pm-prog">{a.program_name} · </span>{a.model || t("agent's own model")}</span>
      <Icon name="chevron.down" size={12} />
    </button>
    {open && <Popover anchor={btn.current} close={() => setOpen(false)}>
      <div class="ddsearch"><Icon name="search" size={13} /><input autoFocus value={q} placeholder={t("Search models")} onInput={(e) => setQ(e.currentTarget.value)} /></div>
      <div class="ddlist">
        {groups.length === 0 && <div class="ddempty">{t("No matches")}</div>}
        {groups.map(([k, v]) => <Fragment key={k}>
          <div class="ddgroup"><span>{vendorName(v.icon)}</span><span class="faint">{v.icon === "group" ? "" : quota(v.icon)}</span></div>
          {v.items.map((m) => <div key={m.id} role="option" aria-selected={m.id === a.model} class={"ddopt" + (m.id === a.model ? " on" : "")} onClick={() => pick(m, v.icon)}>
            <span class="ddcheck">{m.id === a.model && <Icon name="check" size={13} />}</span>
            {v.icon !== "group" ? <Logo icon={v.icon} size={14} /> : <Icon name="people" size={14} />}
            <span class="ddname">{m.name}</span>
            <span class={"srcmark" + (m.pool ? " pool" : "")}>{m.pool ? t("Pool") : t("Subscription")}</span>
          </div>)}
        </Fragment>)}
      </div>
    </Popover>}
  </>;
}

/** Popover: a glass menu under (or above) an anchor, closed by a click
 *  outside or Escape. */
function Popover({ anchor, close, children }: { anchor: HTMLElement | null; close: () => void; children: preact.ComponentChildren }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top?: number; bottom?: number; maxHeight: number } | null>(null);
  useEffect(() => {
    if (!anchor) return;
    const r = anchor.getBoundingClientRect();
    const w = 320, below = innerHeight - r.bottom - 12, above = r.top - 12;
    const left = Math.max(8, Math.min(r.left, innerWidth - w - 8));
    setPos(below > 320 || below > above ? { left, top: r.bottom + 6, maxHeight: below } : { left, bottom: innerHeight - r.top + 6, maxHeight: above });
    const down = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node) && !anchor.contains(e.target as Node)) close(); };
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") close(); };
    addEventListener("mousedown", down); addEventListener("keydown", key);
    return () => { removeEventListener("mousedown", down); removeEventListener("keydown", key); };
  }, []);
  return createPortal(<div ref={ref} class="ddmenu glass modelmenu" role="listbox" style={pos ? { left: pos.left, top: pos.top, bottom: pos.bottom, maxHeight: Math.min(480, pos.maxHeight), width: 320 } : { visibility: "hidden" }}>{children}</div>, document.body);
}

function Changes({ d }: { d: SessionDetail }) {
  const [diffOf, setDiffOf] = useState<number | null>(null);
  const [diff, setDiff] = useState("");
  const [busy, setBusy] = useState(false);
  const added = d.files.reduce((s, f) => s + f.added, 0), removed = d.files.reduce((s, f) => s + f.removed, 0);
  const show = async (n: number) => {
    if (diffOf === n) { setDiffOf(null); return; }
    setDiffOf(n); setDiff("");
    try { setDiff(await Paddock.diff(d.agent.id, n)); } catch (e) { setDiff("# " + errText(e)); }
  };
  const restore = async (n: number) => {
    if (!confirm(t("Put {0}'s worktree back to checkpoint {1}? Later changes are kept in the checkpoint history.", d.agent.name, n))) return;
    setBusy(true);
    try { await Paddock.restore(d.agent.id, n); } catch (e) { alert(errText(e)); } finally { setBusy(false); }
  };
  return <div style={{ padding: "10px 14px 20px" }}>
    <div class="row" style={{ margin: "4px 0 8px" }}>
      <h3 class="grow">{t("Changed files")}</h3>
      {d.files.length > 0 && <span class="tiny"><span style={{ color: "var(--green)" }}>+{added}</span> <span style={{ color: "var(--red)" }}>−{removed}</span></span>}
    </div>
    {d.files.length === 0 ? <div class="faint small">{t("No changes in this worktree yet.")}</div>
      : <div class="card list">{d.files.map((f) => <div key={f.path} class="item" style={{ minHeight: 30 }}>
        <span class="mono nowrap grow" style={{ fontSize: 11.5 }} title={f.path}>{f.path}</span>
        <span class="tiny" style={{ color: "var(--green)" }}>+{f.added}</span><span class="tiny" style={{ color: "var(--red)" }}>−{f.removed}</span>
      </div>)}</div>}

    <div class="row" style={{ margin: "18px 0 8px" }}><h3 class="grow">{t("Checkpoints")}</h3>{busy && <span class="spin" />}</div>
    {d.checkpoints.length === 0 ? <div class="faint small">{t("The worktree is checkpointed before every turn.")}</div>
      : <div class="col gap4">{[...d.checkpoints].reverse().map((c) => <div key={c.n}>
        <div class="card tight">
          <div class="row"><b class="small">#{c.n}</b><span class="small nowrap grow">{c.message}</span><span class="faint tiny">{ago(c.time)}</span></div>
          <div class="row" style={{ marginTop: 6, gap: 6 }}>
            {c.commit && <span class="faint tiny mono">{c.commit.slice(0, 7)}</span>}
            <span class="spacer" />
            <button class="btn sm" onClick={() => show(c.n)}>{diffOf === c.n ? t("Hide diff") : t("Diff to now")}</button>
            <button class="btn sm" onClick={() => restore(c.n)}><Icon name="restore" size={12} />{t("Restore")}</button>
          </div>
        </div>
        {diffOf === c.n && <div style={{ marginTop: 6 }}>{diff ? <Diff text={diff} max={200} /> : <span class="spin" />}</div>}
      </div>)}</div>}
  </div>;
}

/** Ops: the conversation operations of the team layer — fork, hand off,
 *  undo the last turn, merge a worker's branch into the lead's. */
function Ops({ d, w }: { d: SessionDetail; w?: Workspace }) {
  const [open, setOpen] = useState<"" | "menu" | "fork" | "handoff" | "model">("");
  const [busy, setBusy] = useState(false);
  const progs = (w?.programs ?? []).filter((p) => p.installed);
  const lead = d.task.lead;
  const act = async (fn: () => Promise<string | void>) => {
    setBusy(true);
    try {
      const id = await fn();
      setOpen("");
      workspace.refresh();
      if (typeof id === "string" && id) navigate("/session/" + id);
    } catch (e) { alert(errText(e)); } finally { setBusy(false); }
  };
  const item = (label: string, icon: string, fn: () => void, sub?: string) =>
    <div class="row" style={{ padding: "6px 8px", borderRadius: 6 }} onClick={fn} onMouseEnter={(e) => (e.currentTarget.style.background = "var(--hover)")} onMouseLeave={(e) => (e.currentTarget.style.background = "")}>
      <Icon name={icon} size={14} /><div class="grow"><div class="small">{label}</div>{sub && <div class="faint tiny">{sub}</div>}</div>
    </div>;
  return <div style={{ position: "relative" }}>
    <button class="iconbtn lg" disabled={busy} aria-label={t("More")} title={t("More")} onClick={() => setOpen(open ? "" : "menu")}>{busy ? <span class="spin" /> : <Icon name="more" size={18} />}</button>
    {open && <>
      <div style={{ position: "fixed", inset: 0, zIndex: 30 }} onClick={() => setOpen("")} />
      <div class="card" style={{ position: "absolute", right: 0, top: "calc(100% + 6px)", width: 270, padding: 4, zIndex: 31, boxShadow: "0 8px 30px rgba(0,0,0,.12)" }}>
        {open === "model" ? <>
          <div class="label" style={{ padding: "6px 8px" }}>{t("Continue with model")}</div>
          {(d.models.length ? d.models.map((m) => ({ id: m.value, name: m.name || m.value })) : (w?.models ?? []).slice(0, 12).map((m) => ({ id: m.id, name: m.id }))).map((m) =>
            <div key={m.id} class="row" style={{ padding: "6px 8px", borderRadius: 6 }} onClick={() => act(() => Paddock.handoff(d.agent.id, { agent: d.agent.program, model: m.id, how: "full" }))}>
              <Logo icon={w?.models?.find((x) => x.id === m.id)?.icon} size={14} /><span class="small grow nowrap">{m.name}</span>{m.id === d.agent.model && <Icon name="check" size={12} />}
            </div>)}
        </> : open === "menu" ? <>
          {item(t("Fork"), "arrow.triangle.branch", () => act(() => Paddock.fork(d.agent.id, {})), t("A new session from here, in its own worktree"))}
          {item(t("Fork with another agent…"), "people", () => setOpen("fork"))}
          {item(t("Hand off to…"), "arrow.up", () => setOpen("handoff"), t("Another agent continues; this one stops"))}
          {item(t("Undo last turn"), "arrow.uturn.backward", () => confirm(t("Undo the last turn? Files go back to before it; the undone branch is kept.")) && act(() => Paddock.rewind(d.agent.id)))}
          {lead && lead !== d.agent.id && item(t("Merge into lead"), "restore", () => act(() => Paddock.merge(d.task.id, [d.agent.id, lead])), t("The lead compares branches and merges"))}
          {platform.terminal && !isPhone() && item(t("Terminal"), "terminal", () => { setOpen(""); (can(w, "full") && d.agent.view !== "terminal" ? Paddock.setView(d.agent.id, "terminal") : Promise.resolve()).then(() => Shell.openTerminal(d.agent.id)).catch((e) => alert(errText(e))); }, t("Open the agent's own TUI in the terminal"))}
          {platform.terminal && !isPhone() && item(t("Open a shell"), "terminal", () => { setOpen(""); Shell.openShell(d.agent.id).catch((e) => alert(errText(e))); }, t("In the session's directory"))}
          {d.team.length > 1 && item(t("Stop the whole team"), "stop", () => confirm(t("Stop every agent of this task?")) && act(() => Paddock.stopTask(d.task.id)))}
        </> : <>
          <div class="label" style={{ padding: "6px 8px" }}>{open === "fork" ? t("Fork with") : t("Hand off to")}</div>
          {progs.map((p) => <div key={p.id} class="row" style={{ padding: "6px 8px", borderRadius: 6 }}
            onClick={() => act(() => open === "fork" ? Paddock.fork(d.agent.id, { agent: p.id, model: p.model }) : Paddock.handoff(d.agent.id, { agent: p.id, model: p.model, how: "full" }))}>
            <Logo icon={p.icon} name={p.name} size={15} /><span class="small grow">{p.name}</span><span class="faint tiny">{p.model}</span>
          </div>)}
        </>}
      </div>
    </>}
  </div>;
}
