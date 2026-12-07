// Split (CONCEPTS.md §5.1), Paddock's flagship: a conversation becomes
// several lines, each with only the context it needs (a context pack),
// each handed to the agent that suits it; finished lines report back and
// can be joined back.
//
// Entry points, each opening the split panel:
//   <SplitButton sessionId />              the session panel header's 拆分
//   <SplitSelectionButton sessionId />     the floating 拆出 over selected text or messages
//   useMessageMenu(sessionId)              a message's context menu (拆出 / 从这里拆出)
//   useSplitShortcut(sessionId)            ⌘⇧S
//   longPress(sessionId, itemId)           phones: long-press a message
// In the conversation: <SplitInline sessionId itemId /> after each item
// (folded "已拆出" cards, result cards, the agent's 建议拆分 card), and
// <SplitAtNote a /> in the session tree. <SplitHost /> (once, in main.tsx)
// draws the panel and the 合回来 dialog.

import { createPortal } from "preact/compat";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { ComponentChildren, JSX } from "preact";
import { Paddock, events, type SplitLine, type SplitOut, type SplitSelection, type SplitState, type Workspace, type Agent, type Excerpt } from "./mygo";
import { useWorkspace, useSession, navigate, errText, inShell, isPhone, agoText } from "./lib";
import { roleName } from "./pages/board";
import { Icon, Mark, Seg, Status, Bar, Toggle } from "./ui";
import { Dropdown, type Option } from "./dropdown";
import { Modal } from "./treeops";
import { t } from "./i18n";
import "./split.css";

// ── Opening ────────────────────────────────────────────────

type Open = { session: string; sel: SplitSelection };
let panel: Open | null = null;
let rejoin: string | null = null;
const subs = new Set<() => void>();
const changed = () => subs.forEach((f) => f());

/** openSplit opens the split panel for a conversation, with a selection
 *  (messages, text, or a point in history) or for the whole of it. */
export function openSplit(session: string, sel: SplitSelection = {}) { panel = { session, sel }; changed(); }
export function closeSplit() { panel = null; changed(); }
/** openRejoin opens the 合回来 dialog. */
export function openRejoin(session: string) { rejoin = session; changed(); }

function useOpen() {
  const [, tick] = useState(0);
  useEffect(() => { const f = () => tick((n) => n + 1); subs.add(f); return () => { subs.delete(f); }; }, []);
  return { panel, rejoin };
}

/** SplitHost draws the split panel and the rejoin dialog; mount it once. */
export function SplitHost() {
  const o = useOpen();
  return <>
    {o.panel && <SplitPanel key={o.panel.session + JSON.stringify(o.panel.sel)} session={o.panel.session} sel={o.panel.sel} onClose={closeSplit} />}
    {o.rejoin && <RejoinDialog session={o.rejoin} onClose={() => { rejoin = null; changed(); }} />}
  </>;
}

function failText(e: unknown) {
  const s = errText(e);
  return /not supported/i.test(s) ? t("This data source can't split yet: the Hub's split endpoints are coming.") : s;
}

/** selectionIn reads the selected text and the messages it covers, inside
 *  root (messages carry data-item="<id>"). */
export function selectionIn(root: Element | null): SplitSelection | null {
  const s = window.getSelection();
  if (!s || s.isCollapsed || !s.rangeCount) return null;
  const r = s.getRangeAt(0);
  if (root && !root.contains(r.commonAncestorContainer)) return null;
  const text = s.toString().trim();
  if (!text) return null;
  const items = new Set<string>();
  const scope = root ?? document.body;
  scope.querySelectorAll<HTMLElement>("[data-item]").forEach((el) => { if (r.intersectsNode(el)) items.add(el.dataset.item!); });
  return { text: text.slice(0, 4000), items: [...items] };
}

/** SplitButton is the session header's 拆分. */
export function SplitButton({ sessionId, class: cls = "" }: { sessionId: string; class?: string }) {
  return <button class={"btn sm " + cls} title={t("Split this conversation into lines (⌘⇧S)")} onClick={() => openSplit(sessionId, selectionIn(document.querySelector("[data-split-scope]")) ?? {})}>
    <Icon name="split" size={14} />{t("Split")}
  </button>;
}

/** useSplitShortcut opens the panel on ⌘⇧S, with the selection if any. */
export function useSplitShortcut(sessionId: string | undefined) {
  useEffect(() => {
    if (!sessionId) return;
    const k = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.code === "KeyS") {
        e.preventDefault();
        openSplit(sessionId, selectionIn(document.querySelector("[data-split-scope]")) ?? {});
      }
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [sessionId]);
}

/** SplitSelectionButton floats a 拆出 button over a selection inside the
 *  conversation (the element marked data-split-scope, or scope). */
export function SplitSelectionButton({ sessionId, scope }: { sessionId: string; scope?: () => Element | null }) {
  const [at, setAt] = useState<{ x: number; y: number; sel: SplitSelection } | null>(null);
  useEffect(() => {
    let timer = 0;
    const read = () => {
      clearTimeout(timer);
      timer = window.setTimeout(() => {
        const root = scope ? scope() : document.querySelector("[data-split-scope]");
        const sel = selectionIn(root);
        if (!sel) { setAt(null); return; }
        const r = window.getSelection()!.getRangeAt(0).getBoundingClientRect();
        setAt({ x: Math.min(window.innerWidth - 90, Math.max(8, r.left + r.width / 2 - 40)), y: Math.max(8, r.top - 42), sel });
      }, 120);
    };
    document.addEventListener("selectionchange", read);
    return () => { document.removeEventListener("selectionchange", read); clearTimeout(timer); };
  }, [sessionId]);
  if (!at) return null;
  return createPortal(<button class="sp-float glass" style={{ left: at.x, top: at.y }} onMouseDown={(e) => e.preventDefault()}
    onClick={() => { openSplit(sessionId, at.sel); setAt(null); }}>
    <Icon name="split" size={14} />{t("Split out")}{at.sel.items?.length ? <span class="faint tiny">{t("{0} msgs", at.sel.items.length)}</span> : null}
  </button>, document.body);
}

/** useMessageMenu is a message's context menu with 拆出 (this message) and
 *  从这里拆出 (from this point in history, code from its checkpoint):
 *  const mm = useMessageMenu(id); <div onContextMenu={(e) => mm.open(e, it.id)}>…{mm.menu}. */
export function useMessageMenu(sessionId: string) {
  const [st, setSt] = useState<{ x: number; y: number; item: string; at?: string } | null>(null);
  const close = () => setSt(null);
  const menu = st ? createPortal(<>
    <div class="nm-back" onClick={close} onContextMenu={(e) => { e.preventDefault(); close(); }} />
    <div class="nm-at" style={{ left: Math.min(st.x, window.innerWidth - 228), top: Math.min(st.y, window.innerHeight - 120), width: 220 }}>
      <div class="glass nm-pop" role="menu">
        <button class="nm-item" onClick={() => { close(); openSplit(sessionId, { items: [st.item] }); }}><Icon name="split" size={14} /><span class="grow">{t("Split out")}</span></button>
        <button class="nm-item" onClick={() => { close(); openSplit(sessionId, { from: st.item }); }}><Icon name="restore" size={14} /><span class="grow">{t("Split from here…")}</span></button>
        {st.at && <button class="nm-item" title={t("A copy of the conversation as it was at this message, in its own worktree")} onClick={() => {
          close();
          Paddock.fork(sessionId, { at: st.at }).then((nid) => { if (nid) navigate("/session/" + nid); }).catch((e) => alert(errText(e)));
        }}><Icon name="fork" size={14} /><span class="grow">{t("Fork from here")}</span></button>}
      </div>
    </div>
  </>, document.body) : null;
  return {
    open(e: MouseEvent, item: string, at?: string) {
      const s = selectionIn(document.querySelector("[data-split-scope]"));
      e.preventDefault();
      if (s) { openSplit(sessionId, s); return; }
      setSt({ x: e.clientX, y: e.clientY, item, at });
    },
    close,
    menu,
  };
}

/** longPress opens the split panel for a message held down (phones). */
export function longPress(sessionId: string, item: string, ms = 520) {
  let timer = 0, x = 0, y = 0;
  return {
    onTouchStart: (e: TouchEvent) => { x = e.touches[0].clientX; y = e.touches[0].clientY; timer = window.setTimeout(() => { navigator.vibrate?.(10); openSplit(sessionId, { items: [item] }); }, ms); },
    onTouchMove: (e: TouchEvent) => { if (Math.hypot(e.touches[0].clientX - x, e.touches[0].clientY - y) > 10) clearTimeout(timer); },
    onTouchEnd: () => clearTimeout(timer),
    onTouchCancel: () => clearTimeout(timer),
  };
}

// ── The split panel ────────────────────────────────────────

type Card = SplitLine & { open?: boolean };

function SplitPanel({ session, sel, onClose }: { session: string; sel: SplitSelection; onClose: () => void }) {
  const w = useWorkspace();
  const { detail } = useSession(session);
  const [cards, setCards] = useState<Card[] | null>(null);
  const [err, setErr] = useState("");
  const [parent, setParent] = useState<"lead" | "plain">("lead");
  const [busy, setBusy] = useState(false);
  const [drag, setDrag] = useState(-1);
  const seq = useRef(0);

  useEffect(() => {
    if (!inShell) { setCards([]); return; }
    const n = ++seq.current;
    Paddock.suggestSplit(session, sel)
      .then((ls) => Paddock.previewSplit(session, ls ?? []))
      .then((ls) => { if (n === seq.current) setCards((ls ?? []).map((l, i) => ({ ...l, open: i === 0 && (ls ?? []).length === 1 }))); })
      .catch((e) => { if (n === seq.current) { setCards([]); setErr(failText(e)); } });
  }, [session]);

  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === "Escape" && !document.querySelector(".nm-modal")) onClose(); };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);

  const set = (i: number, patch: Partial<Card>) => setCards((cs) => cs!.map((c, j) => j === i ? { ...c, ...patch } : c));
  const remove = (i: number) => setCards((cs) => cs!.filter((_, j) => j !== i));
  const merge = (i: number) => setCards((cs) => {
    const a = cs![i], b = cs![i + 1];
    const uniq = <T,>(x: T[]) => [...new Set(x)];
    const m: Card = { ...a, goal: a.goal + "\n" + b.goal, items: uniq([...(a.items ?? []), ...(b.items ?? [])]), files: uniq([...(a.files ?? []), ...(b.files ?? [])]),
      pack: a.pack && b.pack ? { ...a.pack, goal: a.goal + "\n" + b.goal, excerpts: [...a.pack.excerpts, ...b.pack.excerpts.filter((e) => !a.pack!.excerpts.some((x) => x.item && x.item === e.item))],
        decisions: uniq([...(a.pack.decisions ?? []), ...(b.pack.decisions ?? [])]), files: uniq([...(a.pack.files ?? []), ...(b.pack.files ?? [])]),
        open: uniq([...(a.pack.open ?? []), ...(b.pack.open ?? [])]), tokens: a.pack.tokens + b.pack.tokens } : a.pack ?? b.pack };
    return [...cs!.slice(0, i), m, ...cs!.slice(i + 2)];
  });
  const move = (from: number, to: number) => setCards((cs) => { const c = [...cs!]; const [x] = c.splice(from, 1); c.splice(to, 0, x); return c; });
  const add = () => setCards((cs) => [...(cs ?? []), { id: "n" + Date.now(), name: "", goal: "", agent: "codex", model: "", device: "", open: true,
    pack: { goal: "", excerpts: [], tokens: 120 } }]);

  const start = async () => {
    if (!cards?.length) return;
    setBusy(true); setErr("");
    try {
      const lines = cards.map(({ open: _, ...l }) => ({ ...l, pack: l.pack ? { ...l.pack, goal: l.goal } : undefined }));
      await Paddock.startSplit(session, { lines, parent, from: sel.from });
      onClose();
    } catch (e) { setErr(failText(e)); setBusy(false); }
  };

  const who = w?.agents.find((a) => a.id === session);
  const src = sel.from ? t("From a point in history: the code starts from that message's checkpoint.")
    : sel.items?.length || sel.text ? t("From the selection") : t("Suggested lines for the whole conversation");
  const ready = !!cards?.length && cards.every((c) => c.name.trim() && c.goal.trim());
  return createPortal(<>
    <div class="sp-back" onClick={onClose} />
    <aside class={"sp-panel glass" + (isPhone() ? " phone" : "")} role="dialog" aria-label={t("Split")}>
      <header class="sp-head">
        <div class="grow" style={{ minWidth: 0 }}>
          <div class="sp-title"><Icon name="split" size={16} />{t("Split")}{who && <span class="faint sp-of nowrap">· {roleName(who)}</span>}</div>
          <div class="faint small">{src}</div>
        </div>
        <button class="btn ghost sm" aria-label={t("Close")} onClick={onClose}><Icon name="xmark" size={13} /></button>
      </header>
      <div class="sp-body">
        {cards === null ? <div class="sp-wait"><span class="spin" />{t("Reading the conversation for lines of work…")}</div>
          : cards.map((c, i) => <LineCard key={c.id} c={c} i={i} n={cards.length} w={w} items={detail?.items ?? []}
            dragging={drag === i} onDragStart={() => setDrag(i)} onDragEnd={() => setDrag(-1)} onDropHere={() => { if (drag >= 0 && drag !== i) move(drag, i); setDrag(-1); }}
            set={(p) => set(i, p)} remove={() => remove(i)} merge={i < cards.length - 1 ? () => merge(i) : undefined}
            up={i > 0 ? () => move(i, i - 1) : undefined} />)}
        {cards !== null && <button class="sp-add" onClick={add}><Icon name="plus" size={14} />{t("Add a line")}</button>}
        {err && <div class="notice nm-err">{err}</div>}
      </div>
      <footer class="sp-foot">
        <div class="col" style={{ gap: 6, minWidth: 0 }}>
          <span class="label">{t("This conversation becomes")}</span>
          <Seg value={parent} onChange={setParent} options={[["lead", t("Their lead")], ["plain", t("A plain conversation")]]} />
          <span class="faint tiny sp-modehint">{parent === "lead" ? t("It gets the lines' reports and hands out follow-ups.") : t("The lines go on their own.")}</span>
        </div>
        <span class="spacer" />
        <button class="btn lg primary" disabled={busy || !ready} onClick={start}><Icon name="split" size={15} />{cards?.length ? t("Start {0} lines", cards.length) : t("Start split")}</button>
      </footer>
    </aside>
  </>, document.body);
}

function LineCard({ c, i, n, w, items, dragging, onDragStart, onDragEnd, onDropHere, set, remove, merge, up }: {
  c: Card; i: number; n: number; w?: Workspace; items: { id: string; kind: string; text?: string }[];
  dragging: boolean; onDragStart: () => void; onDragEnd: () => void; onDropHere: () => void;
  set: (p: Partial<Card>) => void; remove: () => void; merge?: () => void; up?: () => void;
}) {
  const [over, setOver] = useState(false);
  const programs = useMemo(() => {
    const m = new Map<string, Option>();
    for (const p of w?.programs ?? []) if (p.installed && !m.has(p.id)) m.set(p.id, { value: p.id, label: p.name, icon: <Mark icon={p.icon} name={p.name} size={16} /> });
    if (!m.has(c.agent)) m.set(c.agent, { value: c.agent, label: c.agent });
    return [...m.values()];
  }, [w?.programs, c.agent]);
  const models: Option[] = [{ value: "", label: t("Agent's own default") }, ...(w?.models ?? []).map((m) => ({ value: m.id, label: m.id, icon: m.group ? <Icon name="arrow.triangle.branch" size={13} /> : <Mark icon={m.icon} name={m.id} size={16} /> }))];
  if (c.model && !models.some((m) => m.value === c.model)) models.push({ value: c.model, label: c.model });
  const devices: Option[] = (w?.devices ?? []).filter((d) => d.kind !== "phone" && !d.perm).map((d) => ({ value: d.name, label: d.name, hint: d.online ? undefined : t("Offline") }));
  if (c.device && !devices.some((d) => d.value === c.device)) devices.push({ value: c.device, label: c.device });
  const pack = c.pack;
  const setPack = (p: Partial<NonNullable<Card["pack"]>>) => set({ pack: { ...(pack ?? { goal: c.goal, excerpts: [], tokens: 120 }), ...p } });
  const addable: Option[] = items.filter((it) => (it.kind === "user" || it.kind === "agent") && it.text && !pack?.excerpts.some((e) => e.item === it.id))
    .map((it) => ({ value: it.id, label: (it.kind === "user" ? t("You") + ": " : "") + it.text!.replace(/\s+/g, " ").slice(0, 70) }));
  return <section class={"sp-card card" + (dragging ? " dragging" : "") + (over ? " over" : "")}
    onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)} onDrop={(e) => { e.preventDefault(); setOver(false); onDropHere(); }}>
    <div class="row sp-cardhead">
      <span class="sp-drag" draggable title={t("Drag to reorder")} onDragStart={(e) => { e.dataTransfer?.setData("text/plain", String(i)); onDragStart(); }} onDragEnd={onDragEnd}><Icon name="drag" size={16} /></span>
      <input class="sp-name" value={c.name} maxLength={24} placeholder={t("Line name, e.g. Backend API")} onInput={(e) => set({ name: (e.target as HTMLInputElement).value })} />
      <span class="faint tiny">{i + 1}/{n}</span>
      {up && <button class="btn ghost sm icon" title={t("Move up")} onClick={up}><Icon name="chevron.up" size={13} /></button>}
      {merge && <button class="btn ghost sm icon" title={t("Merge with the next line")} onClick={merge}><Icon name="rejoin" size={14} /></button>}
      <button class="btn ghost sm icon" title={t("Remove this line")} onClick={remove}><Icon name="trash" size={14} /></button>
    </div>
    <textarea class="input sp-goal" rows={2} value={c.goal} placeholder={t("What this line should get done")} onInput={(e) => set({ goal: (e.target as HTMLTextAreaElement).value })} />
    <div class="sp-pick">
      <Dropdown size="sm" label={t("Agent")} value={c.agent} options={programs} onChange={(v) => set({ agent: v as string, why: v === c.agent ? c.why : "" })} />
      <Dropdown size="sm" label={t("Model")} value={c.model ?? ""} options={models} onChange={(v) => set({ model: v as string })} />
      <Dropdown size="sm" label={t("Device")} value={c.device ?? ""} placeholder={t("Same machine")} options={devices} onChange={(v) => set({ device: v as string })} />
    </div>
    {c.why && <div class="faint tiny sp-why"><Icon name="suggest" size={12} />{c.why}</div>}
    <button class="sp-packtoggle" aria-expanded={!!c.open} onClick={() => set({ open: !c.open })}>
      <Icon name={c.open ? "chevron.down" : "chevron.right"} size={12} />
      <span>{t("Context pack")}</span>
      {pack && <span class="faint tiny">{t("{0} excerpts · about {1} tokens", pack.excerpts.length, pack.tokens)}</span>}
    </button>
    {c.open && <div class="sp-pack">
      <div class="sp-sect">{t("Excerpts")}</div>
      {(pack?.excerpts ?? []).map((e: Excerpt, j: number) => <div key={(e.item ?? "") + j} class="sp-ex">
        <Icon name="quote" size={12} />
        <span class="grow"><b class="sp-role">{e.role === "user" ? t("You") : e.role === "agent" ? t("Agent") : t("Note")}</b>{e.text}</span>
        <button class="btn ghost sm icon" title={t("Remove")} onClick={() => setPack({ excerpts: pack!.excerpts.filter((_, k) => k !== j) })}><Icon name="xmark" size={11} /></button>
      </div>)}
      {!pack?.excerpts.length && <div class="faint tiny">{t("No excerpts: the line starts from its goal alone.")}</div>}
      {addable.length > 0 && <Dropdown size="sm" value="" placeholder={t("Add an excerpt…")} options={addable} class="sp-addex"
        onChange={(v) => { const it = items.find((x) => x.id === v); if (it) setPack({ excerpts: [...(pack?.excerpts ?? []), { item: it.id, role: it.kind, text: (it.text ?? "").slice(0, 280) }] }); }} />}
      <ListEdit title={t("Decisions and constraints")} list={pack?.decisions ?? []} onChange={(l) => setPack({ decisions: l })} placeholder={t("Add a decision…")} />
      <ListEdit title={t("Files")} list={pack?.files ?? c.files ?? []} mono onChange={(l) => setPack({ files: l })} placeholder={t("Add a file…")} />
      <ListEdit title={t("Open questions")} list={pack?.open ?? []} onChange={(l) => setPack({ open: l })} placeholder={t("Add a question…")} />
    </div>}
  </section>;
}

function ListEdit({ title, list, onChange, placeholder, mono }: { title: string; list: string[]; onChange: (l: string[]) => void; placeholder: string; mono?: boolean }) {
  const [v, setV] = useState("");
  return <>
    <div class="sp-sect">{title}</div>
    {list.map((s, j) => <div key={s + j} class="sp-li">
      <span class={"grow" + (mono ? " mono" : "")}>{s}</span>
      <button class="btn ghost sm icon" title={t("Remove")} onClick={() => onChange(list.filter((_, k) => k !== j))}><Icon name="xmark" size={11} /></button>
    </div>)}
    <input class="sp-liadd" value={v} placeholder={placeholder} onInput={(e) => setV((e.target as HTMLInputElement).value)}
      onKeyDown={(e) => { if (e.key === "Enter" && v.trim()) { onChange([...list, v.trim()]); setV(""); } }} />
  </>;
}

// ── In the original conversation ───────────────────────────

/** useSplitState follows a conversation's splits. */
export function useSplitState(sessionId: string | undefined) {
  const [st, setSt] = useState<SplitState | null>(null);
  useEffect(() => {
    setSt(null);
    if (!sessionId || !inShell) return;
    let live = true, last = 0, timer = 0;
    const read = () => { last = Date.now(); Paddock.splitState(sessionId).then((s) => { if (live) setSt(s); }).catch(() => { if (live) setSt(null); }); };
    // Splits change rarely and a streaming session changes every second:
    // at most one read every 3 s, the last change always read.
    const load = () => {
      if (timer) return;
      const wait = Math.max(0, 3000 - (Date.now() - last));
      timer = window.setTimeout(() => { timer = 0; if (live) read(); }, wait);
    };
    read();
    const a = events.sessionChanged.on((sid) => { if (sid === sessionId || sid === "") load(); });
    const b = events.workspaceChanged.on(() => load());
    return () => { live = false; clearTimeout(timer); a(); b(); };
  }, [sessionId]);
  return st;
}

/** SplitFold is a line folded where it left the conversation: its name,
 *  agent, status and progress; it opens the line. */
export function SplitFold({ o }: { o: SplitOut }) {
  const open = (e: Event) => { e.preventDefault(); navigate("/session/" + o.session); };
  return <a class={"sp-fold card" + (o.rejoined ? " rejoined" : "")} href={"#/session/" + o.session} onClick={open} title={o.goal}>
    <span class="sp-foldmark"><Icon name="split" size={13} /></span>
    <Mark icon={o.icon} name={o.program} size={24} />
    <span class="grow col" style={{ gap: 3, minWidth: 0 }}>
      <span class="row" style={{ gap: 8 }}><b class="nowrap">{o.name}</b><span class="faint tiny nowrap">{t("Split out")}{o.device ? " · " + o.device : ""}</span></span>
      <Bar pct={Math.round(o.progress * 100)} class="sp-bar" progress />
    </span>
    {o.rejoined ? <span class="chip">{t("Joined back")}</span> : <Status status={o.status} />}
    <Icon name="chevron.right" size={13} class="faint" />
  </a>;
}

/** SplitResult is what a finished line sent back. */
export function SplitResult({ o, session }: { o: SplitOut; session: string }) {
  const r = o.result!;
  const add = (r.files ?? []).reduce((s, f) => s + f.added, 0), del = (r.files ?? []).reduce((s, f) => s + f.removed, 0);
  return <div class="sp-result card">
    <div class="row sp-rhead">
      <Icon name="result" size={16} class="sp-ok" />
      <Mark icon={o.icon} name={o.program} size={20} />
      <b class="grow nowrap">{t("{0} reported back", o.name)}</b>
      <span class="faint tiny">{agoText(r.done)}</span>
    </div>
    <div class="sp-summary">{r.summary}</div>
    {(r.files?.length || r.deliverables?.length) ? <div class="row wrap sp-rmeta">
      {r.files?.length ? <span class="chip mono" title={r.files.map((f) => f.path).join("\n")}>{t("{0} files", r.files.length)} <span class="sp-plus">+{add}</span> <span class="sp-minus">−{del}</span></span> : null}
      {(r.deliverables ?? []).map((d) => <span key={d} class="chip"><Icon name="image" size={11} />{d}</span>)}
    </div> : null}
    <div class="row sp-ractions">
      <button class="btn sm" onClick={() => navigate("/session/" + o.session)}>{t("Open the line")}</button>
      {!o.rejoined && <button class="btn sm" onClick={() => openRejoin(session)}><Icon name="rejoin" size={13} />{t("Join back…")}</button>}
    </div>
  </div>;
}

/** SplitHintCard is an agent's suggestion to split: inline, never in the
 *  way, dismissible. */
export function SplitHintCard({ session, hint }: { session: string; hint: NonNullable<SplitState["hint"]> }) {
  return <div class="sp-hint">
    <Icon name="suggest" size={16} class="sp-hinticon" />
    <div class="grow" style={{ minWidth: 0 }}>
      <div class="sp-hinttext">{hint.text}</div>
      {hint.lines?.length ? <div class="row wrap" style={{ gap: 6, marginTop: 6 }}>{hint.lines.map((l) => <span key={l} class="chip">{l}</span>)}</div> : null}
    </div>
    <div class="row" style={{ gap: 6, flex: "none" }}>
      <button class="btn sm" onClick={() => openSplit(session)}>{t("Split…")}</button>
      <button class="btn ghost sm icon" title={t("Dismiss")} aria-label={t("Dismiss")} onClick={() => Paddock.dismissSplitHint(session).catch(() => {})}><Icon name="xmark" size={12} /></button>
    </div>
  </div>;
}

/** SplitInline goes after a conversation item: what split off there
 *  (folded cards, then the results of finished lines) and the agent's
 *  suggestion anchored there. With no itemId it shows everything (for a
 *  page without per-item placement). */
export function SplitInline({ sessionId, itemId, st: st0, except }: { sessionId: string; itemId?: string; st?: SplitState | null; except?: Set<string> }) {
  const own = useSplitState(st0 === undefined ? sessionId : undefined);
  const st = st0 === undefined ? own : st0;
  if (!st) return null;
  // except: the ids of the items shown, for the place after the last one,
  // where what is anchored to none of them goes (an anchor in agentd's
  // record that the page's items don't carry)
  const at = (a?: string) => (except ? !a || !except.has(a) : !itemId || a === itemId);
  const outs = st.outs.filter((o) => at(o.anchor));
  const hint = st.hint && at(st.hint.anchor) ? st.hint : null;
  if (!outs.length && !hint) return null;
  return <div class="sp-inline">
    {outs.length > 0 && <div class="col sp-folds">{outs.map((o) => <SplitFold key={o.session} o={o} />)}</div>}
    {outs.filter((o) => o.result).map((o) => <SplitResult key={"r" + o.session} o={o} session={sessionId} />)}
    {/* joining back needs no report: a line that stopped without one can be brought back too */}
    {outs.some((o) => !o.rejoined && !o.result) && <div class="row"><button class="btn sm" onClick={() => openRejoin(sessionId)}>
      <Icon name="rejoin" size={13} />{t("Join back…")}</button></div>}
    {hint && <SplitHintCard session={sessionId} hint={hint} />}
  </div>;
}

/** SplitAtNote says, in the session tree, where a line was split from. */
export function SplitAtNote({ a, w: w0 }: { a: Agent; w?: Workspace }) {
  const live = useWorkspace();
  const w = w0 ?? live;
  if (!a.split_at) return null;
  const p = w?.agents.find((x) => x.id === a.parent_id);
  return <span class="sp-at" title={t("Split from {0}'s conversation at {1}", p?.name ?? a.parent_id ?? "", a.split_at)}>
    <Icon name="split" size={11} />{t("Split from {0}", p?.name ?? "")}
  </span>;
}

// ── 合回来 ─────────────────────────────────────────────────

function RejoinDialog({ session, onClose }: { session: string; onClose: () => void }) {
  const st = useSplitState(session);
  const [pick, setPick] = useState<Set<string> | null>(null);
  const [code, setCode] = useState(true);
  const [digest, setDigest] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const outs = (st?.outs ?? []).filter((o) => !o.rejoined);
  const chosen = pick ?? new Set(outs.filter((o) => o.result).map((o) => o.session));
  const toggle = (id: string) => { const n = new Set(chosen); n.has(id) ? n.delete(id) : n.add(id); setPick(n); };
  const go = async () => {
    setBusy(true); setErr("");
    try { await Paddock.rejoin(session, { lines: [...chosen], code, digest }); onClose(); } catch (e) { setErr(failText(e)); setBusy(false); }
  };
  return <Modal title={t("Join lines back")} onClose={onClose} width={500}
    foot={<><button class="btn" onClick={onClose}>{t("Cancel")}</button><span class="spacer" />
      <button class="btn go" disabled={busy || !chosen.size || (!code && !digest)} onClick={go}><Icon name="rejoin" size={14} />{t("Join back")}</button></>}>
    {st === null ? <div class="faint small nm-p">{t("Loading…")}</div>
      : !outs.length ? <div class="faint small nm-p">{t("No lines to join back.")}</div>
      : <div class="nm-list">{outs.map((o) => <label key={o.session} class={"nm-opt" + (chosen.has(o.session) ? " on" : "")}>
        <input type="checkbox" checked={chosen.has(o.session)} onChange={() => toggle(o.session)} />
        <Mark icon={o.icon} name={o.program} size={22} />
        <span class="grow col" style={{ gap: 1, minWidth: 0 }}><b class="nowrap">{o.name}</b><span class="faint tiny nowrap">{o.result ? o.result.summary : o.goal}</span></span>
        <Status status={o.status} />
      </label>)}</div>}
    <div class="sp-opts">
      <label class="sp-opt"><span class="grow col" style={{ gap: 1 }}><b>{t("Merge the code")}</b><span class="faint tiny">{t("The lead compares the branches' diffs and merges them.")}</span></span><Toggle on={code} onChange={setCode} /></label>
      <label class="sp-opt"><span class="grow col" style={{ gap: 1 }}><b>{t("Add a digest of the conversations")}</b><span class="faint tiny">{t("A merged summary joins this conversation.")}</span></span><Toggle on={digest} onChange={setDigest} /></label>
    </div>
    {err && <div class="notice nm-err">{err}</div>}
  </Modal>;
}

// ── A gallery for the screenshot set ───────────────────────

/** SplitGallery shows the split pieces on their own (#/gallery/split). */
export function SplitGallery() {
  const st = useSplitState("a-pv-claude");
  const lead = useSplitState("a-lead");
  const box = (title: string, children: ComponentChildren, style?: JSX.CSSProperties) => <section class="sp-gbox" style={style}><div class="label" style={{ marginBottom: 10 }}>{title}</div>{children}</section>;
  return <div class="scroll"><div class="page wide sp-gallery">
    <div class="pagehead"><div class="grow"><h1>{t("Split")}</h1></div>
      <button class="btn" onClick={() => openSplit("a-lead")}><Icon name="split" size={14} />{t("Split…")}</button>
      <button class="btn" onClick={() => openRejoin("a-pv-claude")}><Icon name="rejoin" size={14} />{t("Join back…")}</button>
    </div>
    <div class="sp-ggrid">
      {box(t("Suggested by the agent"), lead?.hint ? <SplitHintCard session="a-lead" hint={lead.hint} /> : <span class="faint small">—</span>)}
      {box(t("Split out"), <div class="col sp-folds">{(st?.outs ?? []).map((o) => <SplitFold key={o.session} o={o} />)}</div>)}
      {box(t("Reported back"), (st?.outs ?? []).filter((o) => o.result).map((o) => <SplitResult key={o.session} o={o} session="a-pv-claude" />))}
    </div>
  </div></div>;
}
