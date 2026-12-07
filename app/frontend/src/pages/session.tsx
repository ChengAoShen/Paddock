// Session detail (CONCEPTS §5.3): the team tree, the conversation with
// thinking, tool calls and sub-agents folded into cards, the composer
// (images paste in), and the diff and checkpoints of the worktree.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { Paddock, Shell, type Agent, type Item, type SessionDetail, type Workspace } from "../mygo";
import {
  useSession, useWorkspace, navigate, back, clock, ago, duration, tokens, isPhone, nativeChrome, platform,
  errText, fileToImage, workspace, can,
} from "../lib";
import { Logo, Status, Icon, Diff, Empty } from "../ui";
import { Loading, answer } from "./board";

export const fileSrc = (ref: string) => "/_files/" + encodeURIComponent(ref);

export function md(text: string) {
  return DOMPurify.sanitize(marked.parse(text, { async: false, gfm: true, breaks: false }) as string);
}

export function Session({ id }: { id?: string }) {
  const w = useWorkspace();
  const { detail, error, reload } = useSession(id);
  const [right, setRight] = useState(true);
  const [phoneTab, setPhoneTab] = useState<"chat" | "changes">("chat");

  if (!id) return <Empty title="No session" />;
  if (detail === undefined && !error) return <Loading />;
  if (!detail) return <div class="scroll"><div class="page"><Empty title="Session not found">{error}</Empty></div></div>;

  if (isPhone()) {
    return <div class="session" style={{ display: "flex", flexDirection: "column" }}>
      <div class="backbar">
        <button class="btn ghost" style={{ color: "var(--accent)", padding: "0 4px", fontSize: 16 }} onClick={() => back("/sessions")}><Icon name="chevron.left" size={18} />Back</button>
        <span class="spacer" />
        <div class="seg"><button class={phoneTab === "chat" ? "on" : ""} onClick={() => setPhoneTab("chat")}>Chat</button><button class={phoneTab === "changes" ? "on" : ""} onClick={() => setPhoneTab("changes")}>Changes</button></div>
      </div>
      <SessBar d={detail} />
      {phoneTab === "chat" ? <Conversation d={detail} w={w} reload={reload} /> : <div class="scroll"><Changes d={detail} /></div>}
    </div>;
  }

  return <div class={"session" + (right ? "" : " noinspector")}>
    <aside>
      <div class="scroll"><TeamTree d={detail} w={w} /></div>
    </aside>
    <div class="convo">
      <SessBar d={detail} onToggle={() => setRight(!right)} right={right} />
      <Conversation d={detail} w={w} reload={reload} />
    </div>
    {right && <aside class="right"><div class="scroll"><Changes d={detail} /></div></aside>}
  </div>;
}

function TeamTree({ d, w }: { d: SessionDetail; w?: Workspace }) {
  const team = d.team.length ? d.team : [d.agent];
  const ids = new Set(team.map((a) => a.id));
  const roots = team.filter((a) => !a.parent_id || !ids.has(a.parent_id));
  const proj = w?.projects.find((p) => p.id === d.task.project_id);
  const row = (a: Agent) => <div key={a.id}>
    <div class={"node2" + (a.id === d.agent.id ? " on" : "")} onClick={() => navigate("/session/" + a.id, true)}>
      <Logo icon={a.icon} name={a.program_name} size={15} />
      <span class="nowrap grow">{a.name}</span>
      <span class={"dot " + a.status} title={a.status} />
    </div>
    {team.some((k) => k.parent_id === a.id) && <div class="kids">{team.filter((k) => k.parent_id === a.id).map(row)}</div>}
  </div>;
  return <div style={{ padding: "8px 10px" }}>
    <div style={{ padding: "6px 8px 10px" }}>
      <div class="label">Task</div>
      <div style={{ fontWeight: 600, marginTop: 2 }}>{d.task.title}</div>
      <div class="faint small" style={{ marginTop: 2 }}>{proj?.name}{d.task.branch ? " · " + d.task.branch : ""}</div>
      <div style={{ marginTop: 6 }}><Status status={d.task.status} /></div>
    </div>
    <div class="label" style={{ padding: "4px 8px" }}>Team</div>
    <div class="tree">{roots.map(row)}</div>
    {d.plan.length > 0 && <>
      <div class="label" style={{ padding: "14px 8px 4px" }}>Plan</div>
      <div class="col gap4" style={{ padding: "0 8px" }}>
        {d.plan.map((p, i) => <div key={i} class="row small" style={{ alignItems: "flex-start" }}>
          <span style={{ width: 14, flex: "none", color: p.status === "completed" ? "var(--green)" : p.status === "in_progress" ? "var(--accent)" : "var(--text3)" }}>
            {p.status === "completed" ? "✓" : p.status === "in_progress" ? "▸" : "○"}</span>
          <span style={{ color: p.status === "completed" ? "var(--text2)" : undefined, textDecoration: p.status === "completed" ? "line-through" : undefined }}>{p.content}</span>
        </div>)}
      </div>
    </>}
  </div>;
}

function SessBar({ d, onToggle, right }: { d: SessionDetail; onToggle?: () => void; right?: boolean }) {
  const a = d.agent;
  const w = useWorkspace();
  return <div class="sessbar" style={nativeChrome() ? { marginTop: "var(--toolbar)" } : undefined}>
    <Logo icon={a.icon} name={a.program_name} size={20} />
    <div class="grow" style={{ minWidth: 0 }}>
      <div class="row"><b class="nowrap" style={{ flex: "none" }}>{a.name}</b><span class="faint small nowrap">{a.program_name}{a.model ? " · " + a.model : ""}</span></div>
      <div class="faint tiny nowrap">{a.device}{a.branch ? " · " + a.branch : ""} · {a.turns} turns · {tokens(a.tokens_in + a.tokens_out)} tokens · ${a.cost_usd.toFixed(2)}</div>
    </div>
    <Status status={a.status} />
    {!isPhone() && platform.terminal && <button class="btn sm" title="Open the agent's own TUI in the terminal" onClick={() => Shell.openTerminal(a.id)}><Icon name="terminal" size={13} /></button>}
    {(a.status === "running" || d.busy) && <button class="btn sm" onClick={() => Paddock.control(a.id, "cancel").catch((e) => alert(errText(e)))}><Icon name="stop" size={12} />Stop</button>}
    {(a.status === "stopped" || a.status === "error") && <button class="btn sm" onClick={() => Paddock.control(a.id, "resume").catch((e) => alert(errText(e)))}>Resume</button>}
    {can(w, "full") && <Ops d={d} w={w} />}
    {onToggle && <button class={"btn sm ghost"} title={right ? "Hide changes" : "Show changes"} onClick={onToggle}><Icon name="sidebar.right" size={14} /></button>}
  </div>;
}

function Conversation({ d, w, reload }: { d: SessionDetail; w?: Workspace; reload: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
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
      <div class="items">
        {d.items.length === 0 && <Empty title="No messages yet">Send the first prompt below.</Empty>}
        {d.items.map((it) => <ItemView key={it.id} it={it} w={w} />)}
        {d.busy && <div class="row muted small"><span class="spin" />Working…</div>}
      </div>
    </div>
    {can(w, "full") ? <Composer d={d} onSent={reload} /> : <div class="composer faint small" style={{ textAlign: "center" }}>This device can {can(w, "approve") ? "view and approve" : "only view"}; messages need full permission.</div>}
  </>;
}

function ItemView({ it, w }: { it: Item; w?: Workspace }) {
  switch (it.kind) {
    case "user":
      return <div class="bubble user">
        {it.text && <div style={{ whiteSpace: "pre-wrap" }}>{it.text}</div>}
        {it.images?.map((im, i) => <img key={i} src={im.url} alt="" />)}
      </div>;
    case "agent":
      return <div class="agentmsg" dangerouslySetInnerHTML={{ __html: md(it.text ?? "") }} />;
    case "thought":
      return <details class="fold thought">
        <summary><Icon name="chevron.right" size={11} class="chev" /><Icon name="brain" size={13} /><span class="muted">Thinking{it.duration ? ` · ${duration(it.duration)}` : ""}</span></summary>
        <div class="body">{it.text}</div>
      </details>;
    case "tool": {
      const t = it.tool!;
      const st = t.status === "completed" ? "done" : t.status === "failed" ? "error" : t.status === "pending" ? "waiting" : "running";
      return <details class="fold">
        <summary>
          <Icon name="chevron.right" size={11} class="chev" />
          <span class="toolk">{t.kind || "tool"}</span>
          <span class="nowrap grow">{t.title}</span>
          {t.locations?.[0] && <span class="faint tiny mono nowrap" style={{ maxWidth: 220 }}>{t.locations[0]}</span>}
          <Status status={st} label={t.status === "completed" ? "" : undefined} />
        </summary>
        <div class="body col">
          {t.input && <pre>{t.input}</pre>}
          {t.diff && <Diff text={t.diff} max={40} />}
          {t.output && <pre style={{ color: "var(--text2)" }}>{t.output}</pre>}
        </div>
      </details>;
    }
    case "subagent": {
      const s = it.sub!;
      return <div class="card tight click" onClick={() => navigate("/session/" + s.session_id)}>
        <div class="row">
          <Icon name="circle.hexagongrid" size={14} />
          <b class="small">{s.name}</b>
          <span class="faint small nowrap grow">{s.task}</span>
          <Status status={s.status} />
        </div>
        <div class="faint tiny" style={{ marginTop: 4 }}>sub-agent · {s.tools} tool calls · {duration(s.duration)}</div>
        {s.summary && <div class="small muted" style={{ marginTop: 6 }}>{s.summary}</div>}
      </div>;
    }
    case "deliverable": {
      const dl = w?.deliverables.find((x) => x.id === it.deliverable);
      if (!dl) return null;
      return <div class="card inlinedlv click" onClick={() => navigate("/deliverables/" + dl.id)}>
        {dl.kind === "image" ? <img src={fileSrc("dlv:" + dl.id)} alt="" /> : <div style={{ width: 52, height: 52, display: "grid", placeItems: "center", background: "var(--bg2)", borderRadius: 8 }}><Icon name={kindIcon[dl.kind] ?? "doc"} size={22} /></div>}
        <div class="grow">
          <div class="faint tiny">Deliverable · v{dl.version}</div>
          <b>{dl.title}</b>
          <div class="faint tiny mono">{dl.path}</div>
        </div>
        <Icon name="chevron.right" size={14} />
      </div>;
    }
    case "permission": {
      const p = w?.approvals.find((x) => x.id === it.approval);
      return <div class="card tight permission">
        <div class="row"><Icon name="checkmark.shield" size={14} /><b class="small grow">{it.text}</b>
          {p ? <Status status="waiting" label="Needs you" /> : <span class="faint small">Answered</span>}</div>
        {p?.command && <pre class="mono" style={{ margin: "8px 0 0", padding: "6px 8px", background: "var(--code-bg)", borderRadius: 6, whiteSpace: "pre-wrap" }}>{p.command}</pre>}
        {p && <div class="row" style={{ marginTop: 8 }}>
          <button class="btn sm" onClick={() => answer(p.id, "reject_once")}>Deny</button><span class="spacer" />
          {p.options.some((o) => o.kind === "allow_always") && <button class="btn sm" onClick={() => answer(p.id, "allow_always")}>Always allow</button>}
          <button class="btn sm primary" onClick={() => answer(p.id, "allow_once")}>Allow</button>
        </div>}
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

export const kindIcon: Record<string, string> = { image: "image", pdf: "doc", markdown: "doc", code: "code", diff: "code", html: "globe" };

interface Pasted { data: string; mime: string; url: string; }

function Composer({ d, onSent }: { d: SessionDetail; onSent: () => void }) {
  const [text, setText] = useState("");
  const [images, setImages] = useState<Pasted[]>([]);
  const [sending, setSending] = useState(false);
  const [sel, setSel] = useState(0);
  const file = useRef<HTMLInputElement>(null);
  const ta = useRef<HTMLTextAreaElement>(null);
  const slash = text.startsWith("/") && !text.includes(" ") && !text.includes("\n");
  const cmds = useMemo(() => (slash ? d.commands.filter((c) => ("/" + c.name).startsWith(text)).slice(0, 8) : []), [slash, text, d.commands]);

  const add = async (files: File[]) => {
    const imgs = await Promise.all(files.filter((f) => f.type.startsWith("image/")).map(fileToImage));
    setImages((cur) => [...cur, ...imgs].slice(0, 6));
  };
  const send = async () => {
    if (!text.trim() && !images.length) return;
    setSending(true);
    try {
      await Paddock.prompt(d.agent.id, { text, images: images.map(({ data, mime }) => ({ data, mime })) });
      setText(""); setImages([]);
      onSent();
      workspace.refresh();
    } catch (e) {
      alert(errText(e));
    } finally {
      setSending(false);
    }
  };
  const disabled = d.agent.status === "stopped" || d.agent.status === "exited";
  return <div class="composer">
    <div class="box" style={{ position: "relative" }}>
      {cmds.length > 0 && <div class="card slashmenu">
        {cmds.map((c, i) => <div key={c.name} class={"opt" + (i === sel ? " on" : "")} onMouseDown={(e) => { e.preventDefault(); setText("/" + c.name + " "); }}>
          <b class="mono">/{c.name}</b><span class="muted nowrap">{c.description}</span></div>)}
      </div>}
      {images.length > 0 && <div class="thumbs">{images.map((im, i) =>
        <div key={i} style={{ position: "relative" }}>
          <img src={im.url} alt="" />
          <button class="btn sm ghost" style={{ position: "absolute", top: -6, right: -6, width: 18, height: 18, padding: 0, borderRadius: 9, background: "var(--card)", border: "1px solid var(--border)" }}
            onClick={() => setImages(images.filter((_, j) => j !== i))}><Icon name="xmark" size={10} /></button>
        </div>)}</div>}
      <textarea ref={ta} rows={2} value={text} disabled={disabled}
        placeholder={disabled ? "This session has stopped. Resume it to continue." : `Message ${d.agent.name}… (paste images, / for commands)`}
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
      <div class="row">
        <input ref={file} type="file" accept="image/*" multiple hidden onChange={(e) => { add(Array.from((e.target as HTMLInputElement).files ?? [])); (e.target as HTMLInputElement).value = ""; }} />
        <button class="btn sm ghost" title="Attach images" onClick={() => file.current?.click()}><Icon name="paperclip" size={14} /></button>
        {d.models.length > 0 && <span class="faint tiny">{d.agent.model}</span>}
        <span class="spacer" />
        {!isPhone() && <span class="faint tiny">⏎ send · ⇧⏎ new line</span>}
        <button class="btn sm primary" disabled={sending || disabled || (!text.trim() && !images.length)} onClick={send}>
          {sending ? <span class="spin" /> : <Icon name="arrow.up" size={13} />}Send</button>
      </div>
    </div>
  </div>;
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
    if (!confirm(`Put ${d.agent.name}'s worktree back to checkpoint ${n}? Later changes are kept in the checkpoint history.`)) return;
    setBusy(true);
    try { await Paddock.restore(d.agent.id, n); } catch (e) { alert(errText(e)); } finally { setBusy(false); }
  };
  return <div style={{ padding: "10px 14px 20px" }}>
    <div class="row" style={{ margin: "4px 0 8px" }}>
      <h3 class="grow">Changed files</h3>
      {d.files.length > 0 && <span class="tiny"><span style={{ color: "var(--green)" }}>+{added}</span> <span style={{ color: "var(--red)" }}>−{removed}</span></span>}
    </div>
    {d.files.length === 0 ? <div class="faint small">No changes in this worktree yet.</div>
      : <div class="card list">{d.files.map((f) => <div key={f.path} class="item" style={{ minHeight: 30 }}>
        <span class="mono nowrap grow" style={{ fontSize: 11.5 }} title={f.path}>{f.path}</span>
        <span class="tiny" style={{ color: "var(--green)" }}>+{f.added}</span><span class="tiny" style={{ color: "var(--red)" }}>−{f.removed}</span>
      </div>)}</div>}

    <div class="row" style={{ margin: "18px 0 8px" }}><h3 class="grow">Checkpoints</h3>{busy && <span class="spin" />}</div>
    {d.checkpoints.length === 0 ? <div class="faint small">The worktree is checkpointed before every turn.</div>
      : <div class="col gap4">{[...d.checkpoints].reverse().map((c) => <div key={c.n}>
        <div class="card tight">
          <div class="row"><b class="small">#{c.n}</b><span class="small nowrap grow">{c.message}</span><span class="faint tiny">{ago(c.time)}</span></div>
          <div class="row" style={{ marginTop: 6, gap: 6 }}>
            {c.commit && <span class="faint tiny mono">{c.commit.slice(0, 7)}</span>}
            <span class="spacer" />
            <button class="btn sm" onClick={() => show(c.n)}>{diffOf === c.n ? "Hide diff" : "Diff to now"}</button>
            <button class="btn sm" onClick={() => restore(c.n)}><Icon name="restore" size={12} />Restore</button>
          </div>
        </div>
        {diffOf === c.n && <div style={{ marginTop: 6 }}>{diff ? <Diff text={diff} max={200} /> : <span class="spin" />}</div>}
      </div>)}</div>}
  </div>;
}

/** Ops: the conversation operations of the team layer — fork, hand off,
 *  undo the last turn, merge a worker's branch into the lead's. */
function Ops({ d, w }: { d: SessionDetail; w?: Workspace }) {
  const [open, setOpen] = useState<"" | "menu" | "fork" | "handoff">("");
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
    <button class="btn sm" disabled={busy} onClick={() => setOpen(open ? "" : "menu")}>{busy ? <span class="spin" /> : <Icon name="arrow.triangle.branch" size={13} />}Branch</button>
    {open && <>
      <div style={{ position: "fixed", inset: 0, zIndex: 30 }} onClick={() => setOpen("")} />
      <div class="card" style={{ position: "absolute", right: 0, top: "calc(100% + 6px)", width: 270, padding: 4, zIndex: 31, boxShadow: "0 8px 30px rgba(0,0,0,.12)" }}>
        {open === "menu" ? <>
          {item("Fork", "arrow.triangle.branch", () => act(() => Paddock.fork(d.agent.id, {})), "A new session from here, in its own worktree")}
          {item("Fork with another agent…", "people", () => setOpen("fork"))}
          {item("Hand off to…", "arrow.up", () => setOpen("handoff"), "Another agent continues; this one stops")}
          {item("Undo last turn", "arrow.uturn.backward", () => confirm("Undo the last turn? Files go back to before it; the undone branch is kept.") && act(() => Paddock.rewind(d.agent.id)))}
          {lead && lead !== d.agent.id && item("Merge into lead", "restore", () => act(() => Paddock.merge(d.task.id, [d.agent.id, lead])), "The lead compares branches and merges")}
          {d.team.length > 1 && item("Stop the whole team", "stop", () => confirm("Stop every agent of this task?") && act(() => Paddock.stopTask(d.task.id)))}
        </> : <>
          <div class="label" style={{ padding: "6px 8px" }}>{open === "fork" ? "Fork with" : "Hand off to"}</div>
          {progs.map((p) => <div key={p.id} class="row" style={{ padding: "6px 8px", borderRadius: 6 }}
            onClick={() => act(() => open === "fork" ? Paddock.fork(d.agent.id, { agent: p.id, model: p.model }) : Paddock.handoff(d.agent.id, { agent: p.id, model: p.model, how: "full" }))}>
            <Logo icon={p.icon} name={p.name} size={15} /><span class="small grow">{p.name}</span><span class="faint tiny">{p.model}</span>
          </div>)}
        </>}
      </div>
    </>}
  </div>;
}
