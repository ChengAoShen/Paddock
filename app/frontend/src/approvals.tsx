// The approval queue (CONCEPTS.md §5.5): many agents asking at once, so
// cards are grouped by task and agent and sorted by time; each can be
// allowed once, always (with a scope), or denied with a reason the agent
// reads; a group can be answered together; the keyboard does it all
// (↑↓ select, ⏎ allow, ⌘⏎ always allow, ⌫ deny). Mode requests (an agent
// asking for bypass for a while, and why) are cards of their own.
// Dangerous operations always ask: no "always allow" for them.
//
// Agents' questions (multiple choice or free text) are cards in the same
// queue. It lives in the board's right panel, for all projects at once,
// and at the top of the phone's board (where cards swipe: right allows,
// left denies).

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { RoleName, WithHoverCard } from "./treeops";
import { LimitCard } from "./workflows";
import { Paddock, type Agent, type Approval, type AnswerInput, type Rule, type Workspace } from "./mygo";
import { workspace, errText, can, ago } from "./lib";
import { Diff, Mark, Empty, Icon } from "./ui";
import { t } from "./i18n";
import { Dropdown } from "./dropdown";

// ── Answers ────────────────────────────────────────────────

/** Approvals being answered, so their cards leave at once. */
const leaving = new Set<string>();

async function run(ids: string[], f: () => Promise<unknown>) {
  ids.forEach((id) => leaving.add(id));
  workspace.refresh();
  try {
    await f();
  } catch (e) {
    alert(errText(e));
  } finally {
    ids.forEach((id) => leaving.delete(id));
    workspace.refresh();
  }
}

export const answerWith = (inp: AnswerInput) => run([inp.id], () => Paddock.answerWith(inp));
export const answerBatch = (ids: string[], decision: string) => run(ids, () => Paddock.answerBatch(ids, decision));

/** The default scope of "always allow": the kind of command, else the tool. */
const defaultScope = (p: Approval) => p.command && p.tool === "Bash" ? "pattern" : p.tool ? "tool" : "session";

/** Pattern of a command for "this kind of command" (as the Go side does). */
export function commandPattern(cmd: string) {
  const f = cmd.trim().split(/\s+/).filter(Boolean);
  if (f.length === 0) return "";
  if (f.length === 1) return f[0];
  if (f[1].startsWith("-") || /[/."']/.test(f[1])) return f[0] + " *";
  return f[0] + " " + f[1] + " *";
}

// ── Modes ──────────────────────────────────────────────────

export const modes: [string, string, string][] = [
  ["ask", "Ask every step", "The agent asks before each command and edit."],
  ["edits", "Auto-allow edits", "Edits in its worktree go ahead; commands still ask."],
  ["plan", "Read-only plan", "It reads and plans; nothing is changed."],
  ["bypass", "bypass", "Everything goes ahead without asking, except dangerous operations."],
];
export const modeName = (m?: string) => t(modes.find((x) => x[0] === m)?.[1] ?? "Ask every step");

/** Minutes left of a time-boxed mode, or "" when it has no end. */
export function modeLeft(a: Agent, now = Date.now()) {
  if (!a.mode_until) return "";
  const min = Math.max(0, Math.ceil((Date.parse(a.mode_until) - now) / 60000));
  return min >= 60 ? t("{0} h {1} min left", Math.floor(min / 60), min % 60) : t("{0} min left", min);
}

export async function setMode(id: string, mode: string, minutes = 0) {
  try {
    await Paddock.setMode(id, mode, minutes);
    workspace.refresh();
  } catch (e) {
    alert(errText(e));
  }
}

/** BypassPill: the gold sign of a session in bypass, with its revoke. */
export function BypassPill({ a, small }: { a: Agent; small?: boolean }) {
  if (a.mode !== "bypass") return null;
  const left = modeLeft(a);
  return <span class={"pill gold bypass" + (small ? " sm" : "")} title={t("Everything goes ahead without asking, except dangerous operations.")}>
    bypass{left && !small ? " · " + left : ""}
    <button class="x" aria-label={t("Revoke bypass")} title={t("Revoke bypass")} onClick={(e) => { e.stopPropagation(); setMode(a.id, "ask"); }}>×</button>
  </span>;
}

/** ModeCapsule: the session's permission mode, switchable live. */
export function ModeCapsule({ a, may }: { a: Agent; may: boolean }) {
  const [ask, setAsk] = useState(false);
  const cur = a.mode || "ask";
  return <div class="modecap" role="radiogroup" aria-label={t("Permission mode")}>
    {modes.map(([k, label, help]) => <button key={k} role="radio" aria-checked={cur === k} class={(cur === k ? "on" : "") + (k === "bypass" ? " gold" : "")} title={t(help)} disabled={!may}
      onClick={() => k === "bypass" ? setAsk(!ask) : setMode(a.id, k)}>{t(label)}{k === "bypass" && cur === k && a.mode_until ? " · " + modeLeft(a) : ""}</button>)}
    {ask && <div class="pop frost" onMouseLeave={() => setAsk(false)}>
      <div class="small" style={{ fontWeight: 600 }}>{t("bypass for how long?")}</div>
      {[[30, "30 minutes"], [120, "2 hours"], [0, "Until I revoke it"]].map(([m, l]) =>
        <button key={m} class="btn sm" onClick={() => { setAsk(false); setMode(a.id, "bypass", m as number); }}>{t(l as string)}</button>)}
    </div>}
  </div>;
}

// ── The queue ──────────────────────────────────────────────

type Group = { key: string; agent?: Agent; task?: string; taskId?: string; items: Approval[] };

function groupsOf(w: Workspace, list: Approval[]): Group[] {
  const by = new Map<string, Group>();
  const sorted = [...list].sort((a, b) => a.created.localeCompare(b.created));
  for (const p of sorted) {
    const a = w.agents.find((x) => x.id === p.session_id);
    const taskId = p.task_id || a?.task_id || "";
    const key = taskId + "/" + p.session_id;
    let g = by.get(key);
    if (!g) by.set(key, g = { key, agent: a, taskId, task: w.tasks.find((x) => x.id === taskId)?.title, items: [] });
    g.items.push(p);
  }
  // Groups in the order their oldest request came; tasks together.
  const groups = [...by.values()];
  const firstOfTask = new Map<string, string>();
  for (const g of groups) if (!firstOfTask.has(g.taskId ?? "")) firstOfTask.set(g.taskId ?? "", g.items[0].created);
  return groups.sort((x, y) => (firstOfTask.get(x.taskId ?? "")! .localeCompare(firstOfTask.get(y.taskId ?? "")!)) || x.items[0].created.localeCompare(y.items[0].created));
}

export function ApprovalQueue({ w, keys, phone, filter }: { w: Workspace; keys?: boolean; phone?: boolean; filter?: (p: Approval) => boolean }) {
  const list = w.approvals.filter((p) => !leaving.has(p.id) && (!filter || filter(p)));
  const groups = useMemo(() => groupsOf(w, list), [w, list.map((p) => p.id).join()]);
  const flat = groups.flatMap((g) => g.items);
  const [sel, setSel] = useState<string>("");
  const may = can(w, "approve");
  const cur = flat.find((p) => p.id === sel) ?? flat[0];
  useEffect(() => {
    if (!keys || !may) return;
    const on = (e: KeyboardEvent) => {
      const el = document.activeElement as HTMLElement | null;
      if (el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.isContentEditable)) return;
      if (!cur) return;
      const i = flat.indexOf(cur);
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const n = flat[Math.max(0, Math.min(flat.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)))];
        setSel(n.id);
        document.getElementById("ap-" + n.id)?.scrollIntoView({ block: "nearest", behavior: "smooth" });
      } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        if (!cur.danger && cur.kind !== "mode" && cur.kind !== "question") { next(i); answerWith({ id: cur.id, decision: "allow_always", scope: defaultScope(cur), pattern: cur.command ? commandPattern(cur.command) : "" }); }
      } else if (e.key === "Enter") {
        if (cur.kind === "question") return;
        e.preventDefault(); next(i); answerWith({ id: cur.id, decision: "allow_once" });
      } else if ((e.key === "Backspace" || e.key === "Delete") && cur.kind !== "question") {
        e.preventDefault(); next(i); answerWith({ id: cur.id, decision: "reject_once" });
      }
    };
    const next = (i: number) => setSel(flat[i + 1]?.id ?? flat[i - 1]?.id ?? "");
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [keys, may, cur?.id, flat.length]);
  if (!list.length) return <Empty title={t("Nothing to approve")}>{t("Agents ask here before running commands, editing outside their worktree or using the network.")}</Empty>;
  return <div class={"queue" + (phone ? " phone" : "")}>
    {!may && <div class="notice small">{t("This device can view only. Ask the Hub's owner for approve permission (Devices).")}</div>}
    {groups.map((g, gi) => <section key={g.key} class="qgroup" aria-label={(g.task ?? "") + " · " + (g.agent?.name ?? "")}>
      {(gi === 0 || groups[gi - 1].taskId !== g.taskId) && g.task && <div class="qtask nowrap">{g.task}</div>}
      <GroupHead g={g} may={may} />
      {g.items.map((p) => phone
        ? <Swipe key={p.id} p={p} may={may}><Card p={p} a={g.agent} may={may} sel={false} /></Swipe>
        : <Card key={p.id} p={p} a={g.agent} may={may} sel={keys === true && cur?.id === p.id} onSelect={() => setSel(p.id)} />)}
    </section>)}
  </div>;
}

function GroupHead({ g, may }: { g: Group; may: boolean }) {
  const a = g.agent;
  const plain = g.items.filter((p) => !p.danger && p.kind !== "mode" && p.kind !== "question" && p.kind !== "continue" && p.kind !== "workflow_limit");
  const reads = plain.filter((p) => p.read_only);
  return <div class="qhead">
    {a && <Mark icon={a.icon} name={a.program_name} size={20} />}
    {a ? <WithHoverCard a={a}><b class="nowrap"><RoleName a={a} editable={false} /></b></WithHoverCard> : <b class="nowrap">{g.items[0].agent}</b>}
    <span class="nowrap faint">{a?.program_name}</span>
    <span class="count">{g.items.length}</span>
    <span class="spacer" />
    {may && g.items.length > 1 && <div class="qbatch">
      {plain.length > 0 && <button class="btn xs" title={t("Dangerous operations and mode requests still ask")} onClick={() => answerBatch(plain.map((p) => p.id), "allow_once")}>{t("Allow all from this agent")}</button>}
      {reads.length > 0 && reads.length < plain.length && <button class="btn xs" onClick={() => answerBatch(reads.map((p) => p.id), "allow_once")}>{t("Allow all read-only")}</button>}
      <button class="btn xs" onClick={() => answerBatch(g.items.map((p) => p.id), "reject_once")}>{t("Deny all")}</button>
    </div>}
  </div>;
}

const stdIds = new Set(["allow", "always", "reject", "allow_once", "allow_always", "reject_once", "reject_always"]);
const stdKinds = new Set(["allow_once", "allow_always", "reject_once", "reject_always"]);

/** ApprovalItem is one queue card on its own, e.g. inline in a conversation. */
export function ApprovalItem({ p, w }: { p: Approval; w: Workspace }) {
  return <Card p={p} a={w.agents.find((x) => x.id === p.session_id)} may={can(w, "approve")} sel={false} />;
}

function Card({ p, a, may, sel, onSelect }: { p: Approval; a?: Agent; may: boolean; sel: boolean; onSelect?: () => void }) {
  const [open, setOpen] = useState(false);
  const [menu, setMenu] = useState<"" | "always" | "deny">("");
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => { if (sel) ref.current?.focus({ preventScroll: true }); }, [sel]);
  // The agent's own choices, beyond what the buttons already answer: an
  // option is covered when its id is a standard one or it is the only one
  // of a standard kind (agents name the same allow/reject differently).
  const perKind = new Map<string, number>();
  p.options.forEach((o) => perKind.set(o.kind, (perKind.get(o.kind) ?? 0) + 1));
  const own = p.options.filter((o) => !stdIds.has(o.id) && !(stdKinds.has(o.kind) && perKind.get(o.kind) === 1));
  const verb = p.kind === "mode" ? t("asks to switch mode") : p.command ? (p.read_only ? t("wants to read") : t("wants to run")) : p.diff || p.files?.length ? t("wants to edit") : t("asks");
  const long = (p.command?.length ?? 0) > 90 || (p.command ?? "").includes("\n");
  if (p.kind === "question") return <QuestionCard p={p} may={may} sel={sel} onSelect={onSelect} />;
  if (p.kind === "workflow_limit") return <div id={"ap-" + p.id} tabIndex={-1} class={sel ? "sel" : ""} onClick={onSelect}><LimitCard ap={p} /></div>;
  if (p.kind === "continue") return <div id={"ap-" + p.id} tabIndex={-1} class={"apcard frost moderq" + (sel ? " sel" : "")} onClick={onSelect}>
    <div class="row small" style={{ gap: 6 }}><span class="pill warn">{t("Paused")}</span><b class="grow nowrap">{p.title || t("Continue?")}</b><span class="tiny faint">{ago(p.created)}</span></div>
    {p.reason && <blockquote class="reason">{p.reason}</blockquote>}
    {may && <div class="row wrap" style={{ gap: 8, justifyContent: "flex-end" }}>{[...(p.options.length ? p.options : [{ id: "allow", name: t("Continue"), kind: "allow_once" }, { id: "reject", name: t("Stop"), kind: "reject_once" }])].sort((a, b) => (a.kind.startsWith("reject") ? 0 : 1) - (b.kind.startsWith("reject") ? 0 : 1)).map((o) =>
      <button key={o.id} class={"btn" + (o.kind.startsWith("allow") ? " primary" : "")} style={o.kind.startsWith("reject") ? { marginRight: "auto" } : undefined} onClick={() => answerWith({ id: p.id, decision: o.id })}>{o.name}</button>)}</div>}
  </div>;
  if (p.kind === "mode") return <div id={"ap-" + p.id} ref={ref} tabIndex={-1} class={"apcard frost moderq" + (sel ? " sel" : "")} onClick={onSelect}>
    <div class="row small" style={{ gap: 6 }}><span class="pill gold" title={t("Dangerous operations still ask. It returns to the agent's default when the time is up, or when you revoke it.")}>{p.mode}</span><b>{t("Asks for {0} for {1} min", p.mode ?? "", p.minutes ?? 0)}</b><span class="spacer" /><span class="tiny faint">{ago(p.created)}</span></div>
    {p.reason && <blockquote class="reason">{p.reason}</blockquote>}
    {may && <div class="row" style={{ gap: 8 }}>
      <button class="btn" onClick={() => setMenu(menu === "deny" ? "" : "deny")}>{t("Deny")}</button>
      <span class="spacer" />
      <button class="btn primary" onClick={() => answerWith({ id: p.id, decision: "allow_once" })}>{p.minutes ? t("Allow for {0} min", p.minutes) : t("Allow")}</button>
    </div>}
    {menu === "deny" && <DenyBox p={p} close={() => setMenu("")} />}
  </div>;
  return <div id={"ap-" + p.id} ref={ref} tabIndex={-1} class={"apcard frost" + (sel ? " sel" : "") + (p.danger ? " danger" : "")} onClick={onSelect}>
    <div class="row small" style={{ gap: 6, minWidth: 0 }}>
      <span class="grow nowrap">{verb}{!p.command ? <> · <b>{p.title}</b></> : null}</span>
      {p.danger && <span class="pill error" title={t("Dangerous operations always ask")}>{t("Dangerous")}</span>}
      {p.read_only && <span class="pill">{t("Read-only")}</span>}
      <span class="tiny faint nowrap">{ago(p.created)}</span>
    </div>
    {p.command && <code class={"cmd" + (long && !open ? " clip" : "")} onClick={() => long && setOpen(!open)}>{p.command}</code>}
    {p.diff && <div class="qdiff">
      <Diff text={p.diff} max={open ? undefined : 6} />
      <button class="link tiny" onClick={(e) => { e.stopPropagation(); setOpen(!open); }}>{open ? t("Show less") : t("Show the whole diff")}</button>
    </div>}
    {p.files && !p.diff && p.files.length > 0 && <div class="faint small">{p.files.map((f) => f.path).join(", ")}</div>}
    {(p.dir || p.tool) && <div class="tiny faint nowrap">{[p.tool, p.dir].filter(Boolean).join(" · ")}</div>}
    {may && <div class="row qacts" style={{ gap: 8 }}>
      <button class={"btn" + (menu === "deny" ? " on" : "")} onClick={() => setMenu(menu === "deny" ? "" : "deny")} title={t("Deny") + " (⌫) · " + t("Why, or what to do instead (optional; the agent reads it)")}>{t("Deny")}</button>
      <span class="spacer" />
      <div class="split">
        <button class="btn primary" onClick={() => answerWith({ id: p.id, decision: "allow_once" })} title="⏎">{t("Allow once")}</button>
        {!p.danger && <button class={"btn primary caret" + (menu === "always" ? " on" : "")} aria-label={t("Always allow")} title={t("Always allow") + " (⌘⏎)"} onClick={() => setMenu(menu === "always" ? "" : "always")}><Icon name="chevron.down" size={12} /></button>}
      </div>
    </div>}
    {may && own.length > 0 && <div class="row wrap" style={{ gap: 6 }}>
      <span class="tiny faint">{t("The agent offers:")}</span>
      {own.map((o) => <button key={o.id} class="btn xs" onClick={() => answerWith({ id: p.id, decision: o.id })}>{o.name}</button>)}
    </div>}
    {menu === "always" && <ScopeBox p={p} a={a} close={() => setMenu("")} />}
    {menu === "deny" && <DenyBox p={p} close={() => setMenu("")} />}
  </div>;
}

/** A question card: the agent asks; choose, or write, and send. */
function QuestionCard({ p, may, sel, onSelect }: { p: Approval; may: boolean; sel: boolean; onSelect?: () => void }) {
  const qs = p.questions ?? [];
  const [ans, setAns] = useState<Record<string, string[]>>({});
  const [text, setText] = useState<Record<string, string>>({});
  const pick = (id: string, label: string, multi?: boolean) => {
    const cur = ans[id] ?? [];
    setAns({ ...ans, [id]: multi ? (cur.includes(label) ? cur.filter((x) => x !== label) : [...cur, label]) : [label] });
  };
  const final = () => Object.fromEntries(qs.map((q) => [q.id, [...(ans[q.id] ?? []), ...(text[q.id]?.trim() ? [text[q.id].trim()] : [])]]).filter(([, v]) => (v as string[]).length));
  const ready = qs.every((q) => (ans[q.id]?.length ?? 0) > 0 || !!text[q.id]?.trim());
  return <div id={"ap-" + p.id} tabIndex={-1} class={"apcard frost question" + (sel ? " sel" : "")} onClick={onSelect}>
    <div class="row small" style={{ gap: 6 }}><span class="pill accent">{t("Question")}</span><b class="grow nowrap">{p.title}</b><span class="tiny faint">{ago(p.created)}</span></div>
    {qs.map((q) => <fieldset key={q.id} class="qq" disabled={!may}>
      <legend>{q.header && <span class="chip">{q.header}</span>} {q.text}{q.multi && <span class="tiny faint"> · {t("choose any")}</span>}</legend>
      <div class="qopts">{(q.options ?? []).map((o) => {
        const on = (ans[q.id] ?? []).includes(o.label);
        return <button key={o.label} type="button" role={q.multi ? "checkbox" : "radio"} aria-checked={on} class={"qopt" + (on ? " on" : "")} onClick={(e) => { e.stopPropagation(); pick(q.id, o.label, q.multi); }} title={o.description}>
          <span class={"tick" + (q.multi ? " sq" : "")} />{o.label}{o.description && <span class="tiny faint"> · {o.description}</span>}</button>;
      })}</div>
      {(q.free || !q.options?.length) && <input class="input" placeholder={q.options?.length ? t("Or write your own answer") : t("Your answer")} value={text[q.id] ?? ""} onInput={(e) => setText({ ...text, [q.id]: e.currentTarget.value })} onClick={(e) => e.stopPropagation()} />}
    </fieldset>)}
    {may && <div class="row" style={{ gap: 8 }}>
      <button class="btn" onClick={() => answerWith({ id: p.id, decision: "reject_once" })}>{t("Skip")}</button>
      <span class="spacer" />
      <button class="btn primary" disabled={!ready} onClick={() => answerWith({ id: p.id, decision: "allow_once", answers: final() as Record<string, string[]> })}>{t("Send answers")}</button>
    </div>}
  </div>;
}

function ScopeBox({ p, a, close }: { p: Approval; a?: Agent; close: () => void }) {
  const [scope, setScope] = useState(defaultScope(p));
  const [pattern, setPattern] = useState(p.command ? commandPattern(p.command) : "");
  const opts: [string, string, string][] = [
    ...(p.command ? [["command", "This command", p.command] as [string, string, string], ["pattern", "Commands like it", ""] as [string, string, string]] : []),
    ...(p.tool ? [["tool", "This tool", p.tool] as [string, string, string]] : []),
    ...(p.dir ? [["dir", "This directory", p.dir] as [string, string, string]] : []),
    ["session", "This session", a ? a.name + " · " + a.program_name : ""],
  ];
  return <div class="scopebox" onClick={(e) => e.stopPropagation()}>
    <div class="tiny faint">{t("Always allow, without asking again, for:")}</div>
    {opts.map(([k, l, detail]) => <label key={k} class="scope">
      <input type="radio" name={"scope-" + p.id} checked={scope === k} onChange={() => setScope(k)} />
      <span class="grow" style={{ minWidth: 0 }}><span>{t(l)}</span>
        {k === "pattern" ? <input class="input mono" value={pattern} onInput={(e) => { setPattern(e.currentTarget.value); setScope("pattern"); }} aria-label={t("Pattern")} />
          : detail && <span class="tiny faint nowrap" style={{ display: "block" }}>{detail}</span>}
      </span>
    </label>)}
    <div class="row" style={{ gap: 6 }}>
      <span class="spacer" />
      <button class="btn sm" onClick={close}>{t("Cancel")}</button>
      <button class="btn sm primary" onClick={() => { close(); answerWith({ id: p.id, decision: "allow_always", scope, pattern: scope === "pattern" ? pattern : "" }); }}>{t("Always allow")}</button>
    </div>
  </div>;
}

function DenyBox({ p, close }: { p: Approval; close: () => void }) {
  const [why, setWhy] = useState("");
  return <div class="scopebox" onClick={(e) => e.stopPropagation()}>
    <textarea class="input" rows={2} placeholder={t("Why, or what to do instead (optional; the agent reads it)")} value={why} onInput={(e) => setWhy(e.currentTarget.value)}
      onKeyDown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { close(); answerWith({ id: p.id, decision: "reject_once", reason: why.trim() }); } }} autoFocus />
    <div class="row" style={{ gap: 6 }}>
      <span class="spacer" />
      <button class="btn sm" onClick={close}>{t("Cancel")}</button>
      <button class="btn sm danger" onClick={() => { close(); answerWith({ id: p.id, decision: "reject_once", reason: why.trim() }); }}>{why.trim() ? t("Deny and tell the agent") : t("Deny")}</button>
    </div>
  </div>;
}

function Swipe({ p, may, children }: { p: Approval; may: boolean; children: preact.ComponentChildren }) {
  const [dx, setDx] = useState(0);
  const start = useRef<{ x: number; y: number } | null>(null);
  const end = () => {
    if (dx > 110) answerWith({ id: p.id, decision: "allow_once" });
    else if (dx < -110) answerWith({ id: p.id, decision: "reject_once" });
    start.current = null; setDx(0);
  };
  return <div class="swipe">
    {dx !== 0 && <div class={"under " + (dx > 0 ? "allow" : "deny")}>{dx > 0 ? t("Allow") : t("Deny")}</div>}
    <div style={{ transform: `translateX(${dx}px)`, transition: start.current === null ? "transform .2s" : "none" }}
      onTouchStart={(e) => { if (may) start.current = { x: e.touches[0].clientX, y: e.touches[0].clientY }; }}
      onTouchMove={(e) => {
        if (!start.current) return;
        const x = e.touches[0].clientX - start.current.x, y = e.touches[0].clientY - start.current.y;
        if (Math.abs(y) > Math.abs(x) && dx === 0) { start.current = null; return; }
        setDx(x);
      }}
      onTouchEnd={end} onTouchCancel={() => { start.current = null; setDx(0); }}>{children}</div>
  </div>;
}

/** The phone board's approvals area: the same queue, cards that swipe. */
export function PhoneApprovals({ w }: { w: Workspace }) {
  const [all, setAll] = useState(false);
  const n = w.approvals.length;
  if (!n) return null;
  return <section class="phoneq" aria-label={t("Approvals")}>
    <div class="row" style={{ padding: "0 4px" }}><b>{t("Approvals")}</b><span class="count">{n}</span><span class="spacer" />
      <span class="tiny faint">{t("Swipe right to allow, left to deny")}</span></div>
    <div style={all ? undefined : { maxHeight: 520, overflow: "hidden", WebkitMaskImage: n > 3 ? "linear-gradient(#000 85%, transparent)" : undefined }}><ApprovalQueue w={w} phone /></div>
    {n > 3 && <button class="btn" onClick={() => setAll(!all)}>{all ? t("Show less") : t("Show all {0}", n)}</button>}
  </section>;
}

// ── Rules (Settings) ───────────────────────────────────────

const ruleFields: [keyof Rule, string][] = [["agent", "Agent"], ["project", "Project"], ["device", "Machine"], ["tool", "Tool"], ["pattern", "Command pattern"], ["dir", "Directory"]];

export function RulesSection({ w }: { w: Workspace }) {
  const [rules, setRules] = useState<Rule[] | null>(null);
  const [err, setErr] = useState("");
  const [edit, setEdit] = useState<Rule | null>(null);
  const [by, setBy] = useState("");
  const load = () => Paddock.rules().then((r) => { setRules(r ?? []); setErr(""); }).catch((e) => setErr(errText(e)));
  useEffect(() => { load(); }, [w.approvals.length]);
  if (err) return <div class="faint small">{/not supported/.test(err) ? t("This Hub's agentd doesn't keep approval rules yet; \"always allow\" goes to the agent itself.") : err}</div>;
  if (!rules) return <div class="faint small">{t("Loading…")}</div>;
  const scope = (r: Rule) => ruleFields.filter(([k]) => r[k]).map(([k, l]) => <span key={k} class="chip"><span class="faint">{t(l)}</span> {k === "agent" ? w.programs?.find((p) => p.id === r.agent)?.name ?? r.agent : String(r[k])}</span>);
  const shown = rules.filter((r) => !by || r[by as keyof Rule]);
  return <div class="col" style={{ gap: 10 }}>
    <div class="row" style={{ gap: 8 }}>
      <Dropdown size="sm" label={t("Show")} value={by} onChange={(v) => setBy(v as string)}
        options={[["", "All"], ["agent", "By agent"], ["project", "By project"], ["device", "By machine"], ["pattern", "By pattern"]].map(([k, l]) => ({ value: k, label: t(l) }))} />
      <span class="spacer" />
      <span class="tiny faint" title={t("Dangerous operations (deleting outside the worktree, force push, secrets) always ask, whatever the rules.")}>{t("Dangerous operations always ask")}</span>
      <button class="btn sm" onClick={() => setEdit({ id: "", decision: "allow", uses: 0, created: "" } as Rule)}>＋ {t("Add a rule")}</button>
    </div>
    {edit && <RuleForm r={edit} w={w} done={() => { setEdit(null); load(); }} />}
    {shown.length === 0 ? <div class="faint small">{t("No rules. \"Always allow\" on an approval adds one.")}</div> :
      <div class="rules">{shown.map((r) => <div key={r.id} class="rule">
        <span class={"pill " + (r.decision === "allow" ? "ok" : "error")}>{r.decision === "allow" ? t("Allow") : t("Deny")}</span>
        <div class="grow col" style={{ gap: 4, minWidth: 0 }}>
          <div class="row wrap" style={{ gap: 4 }}>{scope(r).length ? scope(r) : <span class="chip">{t("Everything")}</span>}{r.session && <span class="chip">{t("One session")}</span>}</div>
          {r.note && <div class="tiny faint">{r.note}</div>}
        </div>
        <span class="tiny faint nowrap">{t("used {0}×", r.uses)}</span>
        <button class="btn xs" onClick={() => setEdit(r)}>{t("Edit")}</button>
        <button class="btn xs" onClick={() => Paddock.deleteRule(r.id).then(load).catch((e) => alert(errText(e)))}>{t("Delete")}</button>
      </div>)}</div>}
  </div>;
}

function RuleForm({ r, w, done }: { r: Rule; w: Workspace; done: () => void }) {
  const [v, setV] = useState<Rule>({ ...r });
  const set = (k: keyof Rule, x: string) => setV({ ...v, [k]: x });
  return <div class="card col" style={{ gap: 8, padding: 12 }}>
    <div class="seg" style={{ alignSelf: "flex-start" }}>
      <button class={v.decision === "allow" ? "on" : ""} onClick={() => set("decision", "allow")}>{t("Allow")}</button>
      <button class={v.decision === "deny" ? "on" : ""} onClick={() => set("decision", "deny")}>{t("Deny")}</button>
    </div>
    <div class="rulegrid">
      {ruleFields.map(([k, l]) => <label key={k} class="field"><span>{t(l)}</span>
        {k === "agent" ? <Dropdown value={v.agent ?? ""} onChange={(x) => set("agent", x as string)}
          options={[{ value: "", label: t("Any") }, ...(w.programs ?? []).map((p) => ({ value: p.id, label: p.name, icon: <Mark icon={p.icon} name={p.name} size={16} /> }))]} />
          : k === "device" ? <Dropdown value={v.device ?? ""} onChange={(x) => set("device", x as string)}
            options={[{ value: "", label: t("Any") }, ...w.devices.filter((d) => d.kind !== "phone").map((d) => ({ value: d.name, label: d.name }))]} />
            : <input class={"input" + (k === "pattern" || k === "dir" ? " mono" : "")} value={String(v[k] ?? "")} placeholder={t("Any")} onInput={(e) => set(k, e.currentTarget.value)} />}
      </label>)}
      <label class="field" style={{ gridColumn: "1 / -1" }}><span>{t("Note")}</span><input class="input" value={v.note ?? ""} onInput={(e) => set("note", e.currentTarget.value)} /></label>
    </div>
    <div class="row" style={{ gap: 6 }}><span class="spacer" />
      <button class="btn sm" onClick={done}>{t("Cancel")}</button>
      <button class="btn sm primary" onClick={() => Paddock.saveRule(v).then(done).catch((e) => alert(errText(e)))}>{t("Save")}</button>
    </div>
  </div>;
}
