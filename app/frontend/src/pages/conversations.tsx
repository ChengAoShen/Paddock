// Conversations (CONCEPTS.md §5.4): every conversation of every project
// and agent in one list — filter by project, agent, device, time and
// status, search the messages' text — each opening as its own session.
// Also where external conversations (the agents' own local histories) are
// imported, and where archived ones are found again.

import { useEffect, useMemo, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { Paddock, events, type ConvFilter, type ConversationRow, type ImportCandidate, type Workspace } from "../mygo";
import { useWorkspace, navigate, ago, agoText, inShell, isPhone, errText, bytes } from "../lib";
import { Mark, Icon, Empty, Status, Seg } from "../ui";
import { NodeMenuButton, Modal, Glyph, RoleName, WithHoverCard } from "../treeops";
import { Loading } from "./board";
import { VList } from "../vlist";
import { Dropdown, type Option } from "../dropdown";
import { t as tr } from "../i18n";
import "../convs.css";

type Since = "" | "1d" | "7d" | "30d";
type Arch = "" | "only" | "all";

const sinceISO = (s: Since) => s ? new Date(Date.now() - ({ "1d": 1, "7d": 7, "30d": 30 }[s]) * 86400e3).toISOString() : undefined;

const statuses = ["running", "waiting", "error", "idle", "done", "stopped", "queued"];
const statusName: Record<string, string> = { running: "Running", waiting: "Waiting", error: "Error", idle: "Idle", done: "Done", stopped: "Stopped", queued: "Queued" };

const stateKey = "paddock.convs";
function loadState() {
  try { return JSON.parse(sessionStorage.getItem(stateKey) ?? "{}"); } catch { return {}; }
}

/** useConversations lists conversations for a filter and query, again on
 *  every workspace change. */
function useConversations(f: ConvFilter, q: string) {
  const [rows, setRows] = useState<ConversationRow[] | undefined>(undefined);
  const [err, setErr] = useState("");
  const key = JSON.stringify([f, q]);
  useEffect(() => {
    if (!inShell) { setRows([]); return; }
    let live = true, seq = 0;
    const load = () => {
      const n = ++seq;
      Paddock.listConversations(f, q).then((r) => { if (live && n === seq) { setRows(r ?? []); setErr(""); } })
        .catch((e) => { if (live && n === seq) setErr(errText(e)); });
    };
    const timer = setTimeout(load, q ? 180 : 0);
    const off = events.workspaceChanged.on(() => load());
    return () => { live = false; clearTimeout(timer); off(); };
  }, [key]);
  return { rows, err };
}

/** Sessions is the Conversations page: the desktop list or the phone tab. */
export function Sessions() {
  const w = useWorkspace();
  const saved = useMemo(loadState, []);
  const [q, setQ] = useState<string>(saved.q ?? "");
  const [project, setProject] = useState<string>(saved.project ?? "");
  const [program, setProgram] = useState<string>(saved.program ?? "");
  const [device, setDevice] = useState<string>(saved.device ?? "");
  const [status, setStatus] = useState<string>(saved.status ?? "");
  const [since, setSince] = useState<Since>(saved.since ?? "");
  const [arch, setArch] = useState<Arch>(saved.arch ?? "");
  const [importing, setImporting] = useState(false);
  const [imported, setImported] = useState<string[]>([]);
  const [fullText, setFullText] = useState(true);
  useEffect(() => { sessionStorage.setItem(stateKey, JSON.stringify({ q, project, program, device, status, since, arch })); }, [q, project, program, device, status, since, arch]);
  useEffect(() => { if (inShell) Paddock.searchesMessages().then(setFullText).catch(() => {}); }, [w?.source]);

  // Since is rounded to the minute so the filter (and the list) holds still.
  const sinceAt = useMemo(() => sinceISO(since), [since, Math.floor(Date.now() / 60e3)]);
  const f: ConvFilter = { project: project || undefined, program: program || undefined, device: device || undefined, status: status || undefined, since: sinceAt, archived: arch || undefined };
  const { rows, err } = useConversations(f, q.trim());
  if (!w) return <Loading />;

  const programs = uniq([...w.agents.map((a) => [a.program, a.program_name] as [string, string]), ...(rows ?? []).map((r) => [r.program, r.program_name] as [string, string])]);
  const devices = uniq([...w.agents.map((a) => [a.device, a.device] as [string, string]), ...w.devices.filter((d) => d.kind !== "phone" && !d.perm).map((d) => [d.name, d.name] as [string, string])]).filter(([d]) => d);
  const filtered = !!(project || program || device || status || since || q.trim());
  const clear = () => { setQ(""); setProject(""); setProgram(""); setDevice(""); setStatus(""); setSince(""); };

  // Data-driven filters are glass Dropdowns (CONCEPTS.md §3); project,
  // agent and device take several values, sent comma-separated.
  const list = (v: string) => v.split(",").filter(Boolean);
  const multi = (value: string, set: (v: string) => void, label: string, all: string, options: Option[]) =>
    <Dropdown size="sm" multi label={label} placeholder={all} value={list(value)} options={options} onChange={(v) => set((v as string[]).join(","))} />;
  const one = (value: string, set: (v: string) => void, label: string, all: string, options: Option[]) =>
    <Dropdown size="sm" label={label} placeholder={all} value={value} options={[{ value: "", label: all }, ...options]} onChange={(v) => set(v as string)} />;
  const icons = new Map([...w.agents, ...(rows ?? [])].map((a) => [a.program, a.icon] as [string, string]));
  const filters = <>
    {multi(project, setProject, tr("Project"), tr("All"), w.projects.map((p) => ({ value: p.id, label: p.name, icon: <Icon name="folder" size={13} /> })))}
    {multi(program, setProgram, tr("Agent"), tr("All"), programs.map(([v, l]) => ({ value: v, label: l, icon: <Mark icon={icons.get(v)} name={l} size={16} /> })))}
    {multi(device, setDevice, tr("Device"), tr("All"), devices.map(([v, l]) => ({ value: v, label: l })))}
    {one(since, (v) => setSince(v as Since), tr("Time"), tr("Any time"), [{ value: "1d", label: tr("Last 24 hours") }, { value: "7d", label: tr("Last 7 days") }, { value: "30d", label: tr("Last 30 days") }])}
    {one(status, setStatus, tr("Status"), tr("All"), statuses.map((s) => ({ value: s, label: tr(statusName[s]) })))}
  </>;
  const search = <div class="field hx-search">
    <Icon name="magnifyingglass" size={14} />
    <input class="grow" type="search" placeholder={fullText ? tr("Search the text of every conversation") : tr("Search titles and agents")} value={q}
      onInput={(e) => setQ((e.target as HTMLInputElement).value)} onKeyDown={(e) => { if (e.key === "Escape") setQ(""); }} />
    {q && <button class="btn ghost sm" aria-label={tr("Clear")} onClick={() => setQ("")}><Icon name="xmark" size={11} /></button>}
  </div>;
  const archSeg = <Seg value={arch} onChange={setArch} options={[["", tr("Active")], ["only", tr("Archived")], ["all", tr("All")]]} />;
  const importBtn = <button class="btn" onClick={() => setImporting(true)}><Glyph name="import" size={14} />{tr("Import external conversations")}</button>;

  const notice = imported.length > 0 && <div class="notice hx-notice">
    <Icon name="check" size={13} />
    <span class="grow">{tr(imported.length === 1 ? "Imported {0} conversation." : "Imported {0} conversations.", imported.length)}</span>
    <button class="btn sm" onClick={() => navigate("/session/" + imported[0])}>{tr("Open")}</button>
    <button class="btn ghost sm" aria-label={tr("Close")} onClick={() => setImported([])}><Icon name="xmark" size={11} /></button>
  </div>;
  const body = err ? <div class="notice">{err}</div>
    : rows === undefined ? <div class="faint small hx-wait">{tr("Loading…")}</div>
    : rows.length === 0 ? (filtered || arch
      ? <Empty title={tr("No conversations match")}><button class="btn sm" style={{ marginTop: 8 }} onClick={() => { clear(); setArch(""); }}>{tr("Clear filters")}</button></Empty>
      : <Empty title={tr("No conversations yet")}>{tr("Start agents in a project, or import the conversations you had in Claude Code, Codex and other agents.")}</Empty>)
    : isPhone() ? <PhoneList rows={rows} w={w} q={q.trim()} /> : <DesktopList rows={rows} w={w} q={q.trim()} />;
  const modal = importing && <ImportDialog w={w} onClose={() => setImporting(false)} onDone={(ids) => { setImporting(false); setImported(ids); }} />;

  if (isPhone()) return <div class="scroll">
    <div class="ptitle">{tr("Conversations")}</div>
    <div class="page hx-phone">
      {search}
      <div class="hx-chips">{archSeg}{filters}</div>
      {notice}
      {body}
      <button class="btn hx-phoneimport" onClick={() => setImporting(true)}><Glyph name="import" size={14} />{tr("Import external conversations")}</button>
    </div>
    {modal}
  </div>;

  return <div class="scroll">
    <div class="page wide hx-page">
      <div class="pagehead">
        <div class="grow"><h1 title={tr("Every conversation of every project and agent. Each is a record of its own: open one to see it alone, or split, move and export it.")}>{tr("Conversations")}</h1></div>
        {importBtn}
      </div>
      <div class="hx-bar">
        {search}
        {archSeg}
      </div>
      <div class="row wrap hx-filters">
        {filters}
        {filtered && <button class="btn ghost sm" onClick={clear}>{tr("Clear filters")}</button>}
        <span class="spacer" />
        {rows && <span class="faint small">{tr(rows.length === 1 ? "{0} conversation" : "{0} conversations", rows.length)}</span>}
      </div>
      {notice}
      {body}
    </div>
    {modal}
  </div>;
}

function uniq(list: [string, string][]): [string, string][] {
  const m = new Map<string, string>();
  for (const [k, v] of list) if (k && !m.has(k)) m.set(k, v || k);
  return [...m].sort((a, b) => a[1].localeCompare(b[1]));
}

/** bucket groups by when a conversation last moved. */
function bucket(iso: string) {
  const d = new Date(iso), now = new Date();
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(now) - day(d)) / 86400e3);
  return diff <= 0 ? "Today" : diff === 1 ? "Yesterday" : diff < 7 ? "This week" : "Earlier";
}

function groups(rows: ConversationRow[]) {
  const out: [string, ConversationRow[]][] = [];
  for (const r of rows) {
    const b = bucket(r.updated);
    if (out.length && out[out.length - 1][0] === b) out[out.length - 1][1].push(r);
    else out.push([b, [r]]);
  }
  return out;
}

/** Hl marks the query in a text. */
function Hl({ text, q }: { text: string; q: string }) {
  if (!q) return <>{text}</>;
  const parts: ComponentChildren[] = [];
  const lo = text.toLowerCase(), ql = q.toLowerCase();
  let i = 0;
  for (let j = lo.indexOf(ql); j >= 0 && parts.length < 20; j = lo.indexOf(ql, i)) {
    parts.push(text.slice(i, j), <mark key={j}>{text.slice(j, j + q.length)}</mark>);
    i = j + q.length;
  }
  parts.push(text.slice(i));
  return <>{parts}</>;
}

/** where says where a conversation sits in its tree. */
function where(r: ConversationRow, w: Workspace) {
  const name = (id?: string) => { const a = w.agents.find((x) => x.id === id); return a ? (a.parent_id || a.origin ? a.name : w.tasks.find((x) => x.id === a.task_id)?.title ?? a.name) : ""; };
  if (r.origin) return tr("Forked from {0}", name(r.origin) || r.origin);
  if (r.parent_id) return r.role === "subagent" ? tr("Sub-agent of {0}", name(r.parent_id) || r.parent_id) : tr("Under {0}", name(r.parent_id) || r.parent_id);
  return r.children ? tr(r.children === 1 ? "Tree · {0} conversation under it" : "Tree · {0} conversations under it", r.children) : tr("Independent tree");
}

function Tags({ r, w }: { r: ConversationRow; w: Workspace }) {
  const src = r.split_from ? w.agents.find((x) => x.id === r.split_from) : undefined;
  return <>
    {r.archived && <span class="chip"><Glyph name="archive" size={10} />{tr("Archived")}</span>}
    {r.imported && <span class="chip"><Glyph name="import" size={10} />{tr("Imported")}</span>}
    {r.split_from && <a class="chip hx-link" href={"#/session/" + r.split_from} onClick={(e) => { e.preventDefault(); e.stopPropagation(); navigate("/session/" + r.split_from); }}>
      {tr("Split from {0}", src?.name ?? r.split_from)}</a>}
    {(r.split_to ?? []).map((id) => { const x = w.agents.find((a) => a.id === id); return <a key={id} class="chip hx-link" href={"#/session/" + id}
      onClick={(e) => { e.preventDefault(); e.stopPropagation(); navigate("/session/" + id); }}>{tr("Split out →")} {x ? w.tasks.find((tk) => tk.id === x.task_id)?.title ?? x.name : id}</a>; })}
  </>;
}

// Rows have fixed heights (nowrap text), so long histories are
// virtualized (vlist.tsx): only the rows near the viewport render.
type Entry = { head: string } | { row: ConversationRow };
const flat = (rows: ConversationRow[]): Entry[] => groups(rows).flatMap(([h, list]) => [{ head: h } as Entry, ...list.map((row) => ({ row }))]);
const entryKey = (e: Entry) => "head" in e ? "h:" + e.head : e.row.id;

function DesktopList({ rows, w, q }: { rows: ConversationRow[]; w: Workspace; q: string }) {
  const items = useMemo(() => flat(rows), [rows]);
  return <VList class="card hx-list" items={items} getKey={entryKey} rowHeight={(e) => "head" in e ? 30 : 52} render={(e) => "head" in e
    ? <div class="label hx-ghead">{tr(e.head)}</div>
    : <DesktopRow r={e.row} w={w} q={q} />} />;
}

/** rowTip holds what the row leaves out: ids, full times, usage. */
function rowTip(r: ConversationRow) {
  return [r.id, tr("Started {0}", new Date(r.started).toLocaleString()), tr("Updated {0}", new Date(r.updated).toLocaleString()),
    tr("{0} msgs", r.messages), r.device, r.cost_usd ? "$" + r.cost_usd.toFixed(2) : ""].filter(Boolean).join("\n");
}

function DesktopRow({ r, w, q }: { r: ConversationRow; w: Workspace; q: string }) {
  return <div class={"hx-row" + (r.archived ? " archived" : "")} role="link" tabIndex={0} title={rowTip(r)}
    onClick={() => navigate("/session/" + r.id)} onKeyDown={(e) => { if (e.key === "Enter") navigate("/session/" + r.id); }}>
    <WithHoverCard a={r} w={w}><Mark icon={r.icon} name={r.program_name} size={28} /></WithHoverCard>
    <div class="hx-main">
      <div class="row hx-l1">
        {(r.parent_id || r.origin) && !q ? <b><RoleName a={r} w={w} editable={false} /></b> : <b class="nowrap"><Hl text={r.parent_id || r.origin ? r.name : r.title || r.name} q={q} /></b>}
        {(r.parent_id || r.origin) && <span class="faint nowrap hx-in"><Hl text={r.title} q={q} /></span>}
        <Tags r={r} w={w} />
      </div>
      <div class="row hx-l2">
        <span class="nowrap hx-who">{r.program_name}{r.model ? " · " + r.model : ""} · {where(r, w)}</span>
        {r.snippet ? <span class="nowrap hx-snip">· <Hl text={r.snippet} q={q} /></span> : r.activity && <span class="nowrap faint hx-snip">· {r.activity}</span>}
      </div>
    </div>
    <span class="chip hx-proj"><Icon name="folder" size={11} />{r.project_name || tr("Other")}</span>
    <span class="hx-st"><Status status={r.status} /></span>
    <span class="faint small nowrap hx-ago">{agoText(r.updated)}</span>
    <span class="hx-menu" onClick={(e) => e.stopPropagation()}><NodeMenuButton a={r} w={w} size={24} /></span>
  </div>;
}

function PhoneList({ rows, w, q }: { rows: ConversationRow[]; w: Workspace; q: string }) {
  const items = useMemo(() => flat(rows), [rows]);
  return <VList class="group hx-pgroup" items={items} getKey={entryKey} rowHeight={(e) => "head" in e ? 34 : 78} render={(e) => {
    if ("head" in e) return <div class="ghead hx-phead">{tr(e.head)}</div>;
    const r = e.row;
    return <div class={"item hx-pitem" + (r.archived ? " archived" : "")} onClick={() => navigate("/session/" + r.id)}>
      <Mark icon={r.icon} name={r.program_name} size={30} />
      <div class="grow" style={{ minWidth: 0 }}>
        <div class="row hx-pl"><b class="nowrap grow"><Hl text={r.parent_id || r.origin ? `${r.name} · ${r.title}` : r.title || r.name} q={q} /></b><span class="faint tiny">{ago(r.updated)}</span></div>
        <div class="muted small nowrap">{r.snippet ? <Hl text={r.snippet} q={q} /> : [r.program_name, where(r, w), r.activity].filter(Boolean).join(" · ")}</div>
        <div class="row hx-pl" style={{ gap: 6 }}><Status status={r.status} /><span class="faint tiny nowrap">{r.project_name || tr("Other")}</span>{r.archived && <span class="chip">{tr("Archived")}</span>}{r.imported && <span class="chip">{tr("Imported")}</span>}</div>
      </div>
      <span onClick={(e) => e.stopPropagation()}><NodeMenuButton a={r} w={w} size={28} /></span>
    </div>;
  }} />;
}

// ── Import ─────────────────────────────────────────────────

function ImportDialog({ w, onClose, onDone }: { w: Workspace; onClose: () => void; onDone: (ids: string[]) => void }) {
  const [list, setList] = useState<ImportCandidate[] | undefined>(undefined);
  const [err, setErr] = useState("");
  const [pick, setPick] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!inShell) { setList([]); return; }
    Paddock.importableConversations().then((l) => setList(l ?? [])).catch((e) => {
      setList([]);
      setErr(/not supported/i.test(errText(e))
        ? tr("This data source can't import yet: the Hub reads the agents' histories once its import endpoint lands (docs/PLAN.md).")
        : errText(e));
    });
  }, []);
  const toggle = (id: string) => { const n = new Set(pick); n.has(id) ? n.delete(id) : n.add(id); setPick(n); };
  const go = async () => {
    setBusy(true); setErr("");
    try { onDone((await Paddock.importConversations([...pick])) ?? []); } catch (e) { setErr(errText(e)); setBusy(false); }
  };
  const projName = (c: ImportCandidate) => w.projects.find((p) => p.id === c.project)?.name;
  return <Modal title={tr("Import external conversations")} onClose={onClose} width={640}
    foot={<>
      <button class="btn" onClick={onClose}>{tr("Cancel")}</button>
      {list && list.length > 1 && <button class="btn ghost" onClick={() => setPick(pick.size === list.length ? new Set() : new Set(list.map((c) => c.id)))}>
        {pick.size === list.length ? tr("Select none") : tr("Select all")}</button>}
      <span class="spacer" />
      <button class="btn primary" disabled={busy || !pick.size} onClick={go}>{pick.size ? tr("Import {0}", pick.size) : tr("Import")}</button>
    </>}>
    {list === undefined ? <div class="faint small nm-p">{tr("Looking for conversations…")}</div>
      : list.length === 0 && !err ? <Empty title={tr("Nothing new to import")}>{tr("Every conversation found is already here.")}</Empty>
      : <div class="nm-list tall">{list.map((c) => <label key={c.id} class={"nm-opt hx-imp" + (pick.has(c.id) ? " on" : "")}>
        <input type="checkbox" checked={pick.has(c.id)} onChange={() => toggle(c.id)} />
        <Mark icon={c.icon} name={c.program_name} size={26} />
        <span class="grow col" style={{ gap: 1, minWidth: 0 }}>
          <span class="nowrap"><b>{c.title}</b></span>
          <span class="faint tiny nowrap">{c.program_name}{c.model ? " · " + c.model : ""} · {tr("{0} msgs", c.messages)} · {bytes(c.size)} · {agoText(c.updated)}</span>
          <span class="faint tiny mono nowrap" title={c.path}>{c.path}</span>
        </span>
        <span class="chip" title={c.dir}><Icon name="folder" size={11} />{projName(c) ?? tr("New project {0}", c.dir.split("/").pop() ?? c.dir)}</span>
      </label>)}</div>}
    {err && <div class="notice nm-err">{err}</div>}
  </Modal>;
}
