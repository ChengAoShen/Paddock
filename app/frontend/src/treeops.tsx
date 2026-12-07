// Tree operations on any node of the agent forest (CONCEPTS.md §5.4):
// split out into an independent tree, move to a project, attach under
// another node, export, archive, delete. Conversations are independent
// records, so these change only the links between them.
//
// Mount <NodeMenuButton a={agent} /> on a tree row (it stops the row's
// click), or useNodeMenu() for a context menu at the pointer; <SplitLink>
// shows the "已拆出 →" links a node keeps for the trees split out of it.

import type { ComponentChildren, JSX } from "preact";
import { createPortal } from "preact/compat";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Paddock, type Agent, type ConversationRow, type Workspace } from "./mygo";
import { useWorkspace, navigate, useRoute, errText, inShell, isPhone } from "./lib";
import { Icon, Mark, Seg } from "./ui";
import { t } from "./i18n";
import { Dropdown, type Option } from "./dropdown";
import "./convs.css";

/** A node: an agent of the workspace, or a row of the history page
 *  (archived conversations are only there). */
export type TreeNode = Agent | ConversationRow;

const isArchived = (a: TreeNode) => !!(a as ConversationRow).archived;
const up = (a: { parent_id?: string; origin?: string }) => a.parent_id || a.origin || "";

/** subtree is id and the ids of every node under it. */
function subtree(agents: Agent[], id: string): string[] {
  const out = [id];
  for (let i = 0; i < out.length; i++) for (const a of agents) if (a.id !== out[i] && up(a) === out[i] && !out.includes(a.id)) out.push(a.id);
  return out;
}

const projectOfNode = (w: Workspace | undefined, a: TreeNode) =>
  (a as ConversationRow).project ?? w?.tasks.find((x) => x.id === a.task_id)?.project_id ?? "";

const treeTitle = (w: Workspace | undefined, a: TreeNode) =>
  (a as ConversationRow).title ?? w?.tasks.find((x) => x.id === a.task_id)?.title ?? "";

/** label names a node the way the trees do: its tree's title at a root,
 *  else its name. */
export function nodeLabel(w: Workspace | undefined, a: TreeNode) {
  return !up(a) ? treeTitle(w, a) || a.name : a.name;
}

function failText(e: unknown) {
  const s = errText(e);
  return /not supported/i.test(s) ? t("This data source can't do that yet: the Hub's endpoint is coming.") : s;
}

// Small glyphs the menu needs, drawn like ui.tsx's line icons.
const glyphs: Record<string, string> = {
  ellipsis: `<circle cx="6" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="18" cy="12" r="1.3"/>`,
  scissors: `<circle cx="6" cy="7" r="2.5"/><circle cx="6" cy="17" r="2.5"/><path d="M8.2 8.4 20 17M8.2 15.6 20 7"/>`,
  export: `<path d="M12 15V4M8 8l4-4 4 4"/><path d="M5 12v6.5A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5V12"/>`,
  archive: `<rect x="3.5" y="4.5" width="17" height="4" rx="1"/><path d="M5 8.5v10A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5v-10M10 12.5h4"/>`,
  unarchive: `<rect x="3.5" y="4.5" width="17" height="4" rx="1"/><path d="M5 8.5v10A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5v-10M12 17v-5M9.5 14.5 12 12l2.5 2.5"/>`,
  trash: `<path d="M4 6.5h16M9.5 6.5V4.5h5v2M6.5 6.5l1 13h9l1-13M10 10.5v6M14 10.5v6"/>`,
  attach: `<path d="M6 4v8a4 4 0 0 0 4 4h8"/><path d="M14.5 12.5 18 16l-3.5 3.5"/>`,
  pencil: `<path d="M4 20h4L19 9a2.1 2.1 0 0 0-3-3L5 17z"/><path d="M14 8l3 3"/>`,
  import: `<path d="M12 4v11M8 11l4 4 4-4"/><path d="M5 14v4.5A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5V14"/>`,
};

export function Glyph({ name, size = 14 }: { name: string; size?: number }) {
  if (!glyphs[name]) return <Icon name={name} size={size} />;
  return <svg class="ico" width={size} height={size} viewBox="0 0 24 24" dangerouslySetInnerHTML={{ __html: glyphs[name] }} />;
}

// ── The menu ───────────────────────────────────────────────

type Step = "menu" | "rename" | "split" | "move" | "attach" | "export" | "archive" | "delete";

export interface Anchor { x: number; y: number; right?: boolean }

/** NodeMenu is the popover of a node's operations and the dialogs they
 *  open. at places it (fixed, in a portal) at a point; without it, it
 *  renders in place. */
export function NodeMenu({ a, w: w0, onClose, at }: { a: TreeNode; w?: Workspace; onClose: () => void; at?: Anchor }) {
  const live = useWorkspace();
  const w = w0 ?? live;
  const [step, setStep] = useState<Step>("menu");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const archived = isArchived(a);
  const root = !up(a);

  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === "Escape") { e.stopPropagation(); onClose(); } };
    window.addEventListener("keydown", k, true);
    return () => window.removeEventListener("keydown", k, true);
  }, [onClose]);

  const unarchive = async () => {
    setBusy(true);
    try { await Paddock.archiveConversation(a.id, false); onClose(); } catch (e) { setErr(failText(e)); setBusy(false); }
  };

  if (step !== "menu") return <Dialogs a={a} w={w} step={step} onClose={onClose} />;

  const item = (icon: string, label: string, go: () => void, opts: { disabled?: boolean; hint?: string; danger?: boolean } = {}) =>
    <button class={"nm-item" + (opts.danger ? " danger" : "")} disabled={opts.disabled || busy} title={opts.hint} onClick={(e) => { e.preventDefault(); e.stopPropagation(); go(); }}>
      <Glyph name={icon} size={14} /><span class="grow">{label}</span>
    </button>;
  const menu = <div class="nm-pop glass" role="menu" onClick={(e) => e.stopPropagation()}>
    <div class="nm-head nowrap">{nodeLabel(w, a)}</div>
    {item("pencil", t("Rename…"), () => setStep("rename"))}
    {item("scissors", t("Split out as its own tree…"), () => setStep("split"), { disabled: archived || root, hint: root ? t("Already an independent tree") : archived ? t("Restore it first") : undefined })}
    {item("folder", t("Move to project…"), () => setStep("move"), { disabled: archived, hint: archived ? t("Restore it first") : undefined })}
    {item("attach", t("Attach under…"), () => setStep("attach"), { disabled: archived, hint: archived ? t("Restore it first") : undefined })}
    <div class="nm-sep" />
    {item("export", t("Export…"), () => setStep("export"))}
    {archived ? item("unarchive", t("Restore from archive"), unarchive) : item("archive", t("Archive"), () => setStep("archive"))}
    {item("trash", t("Delete…"), () => setStep("delete"), { danger: true })}
    {err && <div class="nm-err small">{err}</div>}
  </div>;
  if (!at) return menu;
  const W = 220, H = 260;
  const left = Math.max(8, Math.min((at.right ? at.x - W : at.x), window.innerWidth - W - 8));
  const top = at.y + H > window.innerHeight - 8 ? Math.max(8, at.y - H - 8) : at.y;
  return createPortal(<>
    <div class="nm-back" onClick={(e) => { e.stopPropagation(); onClose(); }} onContextMenu={(e) => { e.preventDefault(); onClose(); }} />
    <div class="nm-at" style={{ left, top, width: W }}>{menu}</div>
  </>, document.body);
}

/** NodeMenuButton is a "…" button that opens the node's menu; it keeps the
 *  click from the row it sits in. */
export function NodeMenuButton({ a, w, size = 22, class: cls = "" }: { a: TreeNode; w?: Workspace; size?: number; class?: string }) {
  const [at, setAt] = useState<Anchor | null>(null);
  return <>
    <button class={"nm-btn " + cls} style={{ width: size, height: size }} title={t("More")} aria-label={t("More")} aria-haspopup="menu" aria-expanded={!!at}
      onMouseDown={(e) => e.stopPropagation()}
      onClick={(e) => {
        e.preventDefault(); e.stopPropagation();
        const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
        setAt(at ? null : { x: r.right, y: r.bottom + 4, right: true });
      }}>
      <Glyph name="ellipsis" size={Math.round(size * 0.7)} />
    </button>
    {at && <NodeMenu a={a} w={w} at={at} onClose={() => setAt(null)} />}
  </>;
}

/** useNodeMenu opens a node's menu at the pointer, for context menus:
 *  const m = useNodeMenu(); <div onContextMenu={(e) => m.open(a, e)}>…{m.menu}. */
export function useNodeMenu(w?: Workspace) {
  const [st, setSt] = useState<{ a: TreeNode; at: Anchor } | null>(null);
  return {
    open(a: TreeNode, e: MouseEvent) { e.preventDefault(); e.stopPropagation(); setSt({ a, at: { x: e.clientX, y: e.clientY } }); },
    close: () => setSt(null),
    menu: st ? <NodeMenu a={st.a} w={w} at={st.at} onClose={() => setSt(null)} /> : null,
  };
}

// ── Dialogs ────────────────────────────────────────────────

/** Modal is a centered glass dialog in a portal. */
export function Modal({ title, onClose, children, width = 460, foot }: { title: string; onClose: () => void; children: ComponentChildren; width?: number; foot?: ComponentChildren }) {
  return createPortal(<div class="modal-bg nm-modal-bg" onClick={(e) => { e.stopPropagation(); onClose(); }}>
    <div class="glass modal nm-modal" style={{ width }} role="dialog" aria-label={title} onClick={(e) => e.stopPropagation()}>
      <div class="row nm-mhead"><b class="grow">{title}</b><button class="btn ghost sm" aria-label={t("Close")} onClick={onClose}><Icon name="xmark" size={12} /></button></div>
      <div class="nm-mbody">{children}</div>
      {foot && <div class="row nm-mfoot">{foot}</div>}
    </div>
  </div>, document.body);
}

function Dialogs({ a, w, step, onClose }: { a: TreeNode; w?: Workspace; step: Step; onClose: () => void }) {
  const r = useRoute();
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const agents = w?.agents ?? [];
  const ids = useMemo(() => agents.some((x) => x.id === a.id) ? subtree(agents, a.id) : [a.id], [agents, a.id]);
  const below = Math.max(ids.length - 1, (a as ConversationRow).children ?? 0);
  const name = nodeLabel(w, a);
  const cur = projectOfNode(w, a);
  const run = async (f: () => Promise<unknown>, after?: () => void) => {
    setBusy(true); setErr("");
    try { await f(); onClose(); after?.(); } catch (e) { setErr(failText(e)); setBusy(false); }
  };
  const errLine = err && <div class="notice nm-err">{err}</div>;
  const cancel = <button class="btn" onClick={onClose}>{t("Cancel")}</button>;
  const what = below ? t("“{0}” and the {1} conversations under it", name, below) : t("“{0}”", name);

  if (step === "split") return <SplitDialog a={a} w={w} what={what} cur={cur} busy={busy} err={errLine} cancel={cancel} onClose={onClose}
    go={(p) => run(() => Paddock.splitConversation(a.id, p === cur ? "" : p))} />;
  if (step === "move") return <MoveDialog a={a} w={w} what={what} cur={cur} busy={busy} err={errLine} cancel={cancel} onClose={onClose}
    go={(p) => run(() => Paddock.moveConversation(a.id, p))} />;
  if (step === "attach") return <AttachDialog a={a} w={w} exclude={ids} what={what} busy={busy} err={errLine} cancel={cancel} onClose={onClose}
    go={(p) => run(() => Paddock.attachConversation(a.id, p))} />;
  if (step === "rename") return <RenameDialog a={a} w={w} onClose={onClose} />;
  if (step === "export") return <ExportDialog a={a} name={name} below={below} onClose={onClose} />;
  if (step === "archive") return <Modal title={t("Archive")} onClose={onClose}
    foot={<>{cancel}<span class="spacer" /><button class="btn primary" disabled={busy} onClick={() => run(() => Paddock.archiveConversation(a.id, true))}>{t("Archive")}</button></>}>
    <p class="nm-p">{t("Archive {0}?", what)}</p>
    <p class="nm-p muted">{t("Archived conversations leave the board and the sidebar but stay searchable in Conversations, where you can restore them.")}</p>
    {errLine}
  </Modal>;
  // delete
  const open = r.parts[0] === "session" && ids.includes(r.parts[1] ?? "");
  return <Modal title={t("Delete")} onClose={onClose}
    foot={<>{cancel}<span class="spacer" /><button class="btn primary nm-danger" disabled={busy} onClick={() => run(() => Paddock.deleteConversation(a.id), () => open && navigate("/sessions", true))}>{t("Delete")}</button></>}>
    <p class="nm-p">{t("Delete {0}?", what)}</p>
    <p class="nm-p muted">{t("Their attachments, deliverables and checkpoint references are deleted with them. This cannot be undone; archive keeps them instead.")}</p>
    {errLine}
  </Modal>;
}

type DialogProps = { a: TreeNode; w?: Workspace; what: string; busy: boolean; err: ComponentChildren; cancel: JSX.Element; onClose: () => void; go: (id: string) => void };

/** ProjectPick chooses a project (a glass Dropdown, CONCEPTS.md §3). */
function ProjectPick({ w, value, cur, onPick }: { w?: Workspace; value: string; cur: string; onPick: (id: string) => void }) {
  return <Dropdown value={value} placeholder={t("Choose a project")} onChange={(v) => onPick(v as string)} class="nm-dd"
    options={(w?.projects ?? []).map((p) => ({ value: p.id, label: p.name, icon: <Icon name="folder" size={13} />, hint: p.id === cur ? t("Current") : p.path }))} />;
}

function SplitDialog({ w, what, cur, busy, err, cancel, onClose, go }: DialogProps & { cur: string }) {
  const [p, setP] = useState(cur);
  return <Modal title={t("Split out as its own tree")} onClose={onClose} width={480}
    foot={<>{cancel}<span class="spacer" /><button class="btn primary" disabled={busy} onClick={() => go(p)}>{t("Split out")}</button></>}>
    <p class="nm-p">{t("{0} becomes an independent tree. The conversations don't change; a “Split out →” link stays at the old place.", what)}</p>
    <div class="label nm-label">{t("Into project")}</div>
    <ProjectPick w={w} value={p} cur={cur} onPick={setP} />
    {err}
  </Modal>;
}

function MoveDialog({ a, w, what, cur, busy, err, cancel, onClose, go }: DialogProps & { cur: string }) {
  const [p, setP] = useState("");
  return <Modal title={t("Move to project")} onClose={onClose} width={480}
    foot={<>{cancel}<span class="spacer" /><button class="btn primary" disabled={busy || !p || p === cur} onClick={() => go(p)}>{t("Move")}</button></>}>
    <p class="nm-p">{t("Move {0} to:", what)}</p>
    <ProjectPick w={w} value={p} cur={cur} onPick={setP} />
    {up(a) && <p class="nm-p muted small">{t("It is not a tree's root, so it is split out into its own tree first; a link stays at the old place.")}</p>}
    {err}
  </Modal>;
}

function AttachDialog({ a, w, exclude, what, busy, err, cancel, onClose, go }: DialogProps & { exclude: string[] }) {
  const [p, setP] = useState("");
  const agents = w?.agents ?? [];
  // Every node outside this branch, as the trees nest them, by project.
  const options: Option[] = [];
  const projName = (id: string) => w?.projects.find((pr) => pr.id === id)?.name ?? "";
  const walk = (x: Agent, d: number, proj: string) => {
    if (!exclude.includes(x.id)) options.push({ value: x.id, label: "\u2003".repeat(d) + nodeLabel(w, x), icon: <Mark icon={x.icon} name={x.program_name} size={16} />,
      hint: x.id === up(a) ? t("Current parent") : d ? "" : projName(proj) });
    agents.filter((k) => up(k) === x.id && k.id !== x.id).forEach((k) => walk(k, d + 1, proj));
  };
  for (const pr of w?.projects ?? []) agents.filter((x) => !up(x) && w?.tasks.find((tk) => tk.id === x.task_id)?.project_id === pr.id).forEach((x) => walk(x, 0, pr.id));
  return <Modal title={t("Attach under…")} onClose={onClose} width={480}
    foot={<>{cancel}<span class="spacer" /><button class="btn primary" disabled={busy || !p || p === up(a)} onClick={() => go(p)}>{t("Attach here")}</button></>}>
    <p class="nm-p">{t("Hang {0} under another conversation. Only the link changes; it joins that tree.", what)}</p>
    <Dropdown value={p} placeholder={t("Find a conversation")} options={options} onChange={(v) => setP(v as string)} class="nm-dd" />
    {err}
  </Modal>;
}

/** download saves text through the page (where the shell is absent). */
function download(name: string, mime: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: mime }));
  const el = document.createElement("a");
  el.href = url; el.download = name;
  document.body.appendChild(el); el.click(); el.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export async function copyText(s: string) {
  try { await navigator.clipboard.writeText(s); return; } catch { /* fall back */ }
  const ta = document.createElement("textarea");
  ta.value = s; document.body.appendChild(ta); ta.select();
  document.execCommand("copy"); ta.remove();
}

function ExportDialog({ a, name, below, onClose }: { a: TreeNode; name: string; below: number; onClose: () => void }) {
  const [format, setFormat] = useState<"markdown" | "json" | "link">("markdown");
  const [tree, setTree] = useState(false);
  const [preview, setPreview] = useState<{ name: string; mime: string; text: string } | null>(null);
  const [link, setLink] = useState("");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);

  useEffect(() => {
    setMsg(""); setErr(""); setLink("");
    if (format === "link") { setPreview(null); return; }
    const n = ++seq.current;
    Paddock.exportConversation(a.id, format, tree)
      .then((r) => { if (n === seq.current && r) setPreview({ name: r.name, mime: r.mime, text: r.text ?? "" }); })
      .catch((e) => { if (n === seq.current) { setPreview(null); setErr(failText(e)); } });
  }, [a.id, format, tree]);

  const save = async () => {
    setBusy(true); setErr(""); setMsg("");
    try {
      if (inShell) {
        const to = await Paddock.saveExport(a.id, format, tree);
        if (to) setMsg(t("Saved to {0}", to));
      } else if (preview) download(preview.name, preview.mime, preview.text);
    } catch (e) {
      // No save dialog here: download through the page instead.
      if (preview && !/not supported/i.test(errText(e))) download(preview.name, preview.mime, preview.text);
      else setErr(failText(e));
    }
    setBusy(false);
  };
  const makeLink = async () => {
    setBusy(true); setErr("");
    try { const r = await Paddock.exportConversation(a.id, "link", tree); setLink(r?.link ?? ""); } catch (e) { setErr(failText(e)); }
    setBusy(false);
  };

  const lines = (preview?.text ?? "").split("\n");
  return <Modal title={t("Export")} onClose={onClose} width={560}
    foot={<>
      <button class="btn" onClick={onClose}>{t("Close")}</button>
      <span class="spacer" />
      {format !== "link" ? <>
        <button class="btn" disabled={!preview} onClick={async () => { await copyText(preview!.text); setMsg(t("Copied")); }}>{t("Copy")}</button>
        <button class="btn primary" disabled={busy || !preview} onClick={save}>{isPhone() ? t("Save…") : t("Save as…")}</button>
      </> : link
        ? <button class="btn primary" onClick={async () => { await copyText(link); setMsg(t("Copied")); }}>{t("Copy link")}</button>
        : <button class="btn primary" disabled={busy} onClick={makeLink}>{t("Create link")}</button>}
    </>}>
    <div class="row wrap nm-exrow">
      <Seg value={format} onChange={setFormat} options={[["markdown", "Markdown"], ["json", "JSON"], ["link", t("Share link")]]} />
      {below > 0 && <Seg value={tree ? "tree" : "one"} onChange={(v) => setTree(v === "tree")} options={[["one", t("This conversation")], ["tree", t("With its {0} branches", below)]]} />}
    </div>
    {format !== "link" ? <div class="nm-preview">
      {preview ? <>
        <div class="row faint tiny"><span class="mono grow nowrap">{preview.name}</span><span>{t("{0} lines", lines.length)}</span></div>
        <pre class="mono">{lines.slice(0, 18).join("\n")}{lines.length > 18 ? "\n…" : ""}</pre>
      </> : !err && <div class="faint small">{t("Preparing…")}</div>}
    </div> : <div class="col gap8" style={{ marginTop: 12 }}>
      <p class="nm-p muted">{t("A link to {0} through the relay, end-to-end encrypted. It is private until you share it.", tree && below ? t("“{0}” and its branches", name) : t("“{0}”", name))}</p>
      {link && <div class="field"><Icon name="link" size={13} /><input class="grow mono" readOnly value={link} onFocus={(e) => (e.target as HTMLInputElement).select()} /></div>}
    </div>}
    {msg && <div class="faint small nm-msg">{msg}</div>}
    {err && <div class="notice nm-err">{err}</div>}
  </Modal>;
}

// ── Links ──────────────────────────────────────────────────

/** SplitLink shows, at a node, the "Split out →" links to the trees split
 *  out of it; with from, the node's own "Split from ←" link instead. */
export function SplitLink({ a, w: w0, from, indent = 0, class: cls = "" }: { a: TreeNode; w?: Workspace; from?: boolean; indent?: number; class?: string }) {
  const live = useWorkspace();
  const w = w0 ?? live;
  const go = (id: string) => (e: Event) => { e.preventDefault(); e.stopPropagation(); navigate("/session/" + id); };
  if (from) {
    const src = a.split_from ? w?.agents.find((x) => x.id === a.split_from) : undefined;
    if (!a.split_from) return null;
    return <a class={"splitlink " + cls} style={indent ? { paddingLeft: indent } : undefined} href={"#/session/" + a.split_from} onClick={go(a.split_from)}>
      <Icon name="arrow.uturn.backward" size={11} /><span class="nowrap">{t("Split from {0}", src ? nodeLabel(w, src) : a.split_from)}</span>
    </a>;
  }
  const out = (w?.agents ?? []).filter((x) => x.split_from === a.id);
  if (!out.length) return null;
  const here = projectOfNode(w, a);
  return <>{out.map((x) => {
    const p = projectOfNode(w, x);
    const pn = p !== here ? w?.projects.find((pr) => pr.id === p)?.name : "";
    return <a key={x.id} class={"splitlink " + cls} style={indent ? { paddingLeft: indent } : undefined} href={"#/session/" + x.id} onClick={go(x.id)} title={t("Split out into its own tree")}>
      <Glyph name="scissors" size={11} /><span class="nowrap">{t("Split out →")} {nodeLabel(w, x)}{pn ? ` · ${pn}` : ""}</span>
    </a>;
  })}</>;
}

// ── Role names (CONCEPTS.md §3) ────────────────────────────
// Every agent has a name saying what it is responsible for (后端, 测试),
// never its vendor: the logo and model say that. The board shows at most
// 12 CJK or 20 Latin characters; the full name is in the hover card.

const wide = /[\u2e80-\u9fff\uac00-\ud7af\uf900-\ufaff\uff00-\uffef]/;

/** clipName cuts a name to max Latin characters' width (a CJK character
 *  counts 20/12 of one, so 12 of them fit in 20), with an ellipsis. */
export function clipName(s: string, max = 20) {
  let used = 0, out = "";
  for (const ch of s) {
    const wch = wide.test(ch) ? 20 / 12 : 1;
    if (used + wch > max + 1e-6) return out.trimEnd() + "…";
    used += wch; out += ch;
  }
  return out;
}

const agentOf = (w: Workspace | undefined, a: TreeNode): Agent | undefined =>
  w?.agents.find((x) => x.id === a.id) ?? ("name_source" in a || "task_desc" in a ? (a as Agent) : undefined);

/** RoleName is an agent's name, clipped; double-click renames it in
 *  place (Enter saves, Esc cancels). */
export function RoleName({ a, w: w0, max = 20, editable = true, class: cls = "" }: { a: TreeNode; w?: Workspace; max?: number; editable?: boolean; class?: string }) {
  const live = useWorkspace();
  const w = w0 ?? live;
  const name = agentOf(w, a)?.name ?? a.name;
  const [edit, setEdit] = useState<string | null>(null);
  const [err, setErr] = useState("");
  const done = useRef(false);
  const save = async (v: string) => {
    if (done.current) return;
    done.current = true;
    const n = v.trim();
    setEdit(null);
    if (!n || n === name) return;
    try { await Paddock.renameAgent(a.id, n); setErr(""); } catch (e) { setErr(failText(e)); }
  };
  if (edit !== null) {
    return <input class={"rn-input " + cls} value={edit} autoFocus size={Math.max(4, edit.length + 1)} maxLength={32} aria-label={t("Rename")}
      onClick={(e) => { e.preventDefault(); e.stopPropagation(); }} onMouseDown={(e) => e.stopPropagation()} onDblClick={(e) => e.stopPropagation()}
      onFocus={(e) => (e.target as HTMLInputElement).select()}
      onInput={(e) => setEdit((e.target as HTMLInputElement).value)}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Enter") { e.preventDefault(); save(edit); }
        else if (e.key === "Escape") { e.preventDefault(); done.current = true; setEdit(null); }
      }}
      onBlur={() => save(edit)} />;
  }
  return <span class={"rn " + (err ? "rn-err " : "") + cls} title={err || name}
    onDblClick={editable && !isArchived(a) ? (e) => { e.preventDefault(); e.stopPropagation(); done.current = false; setErr(""); setEdit(name); } : undefined}>
    {clipName(name, max)}
  </span>;
}

function RenameDialog({ a, w, onClose }: { a: TreeNode; w?: Workspace; onClose: () => void }) {
  const cur = agentOf(w, a)?.name ?? a.name;
  const [v, setV] = useState(cur);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const go = async () => {
    const n = v.trim();
    if (!n || n === cur) { onClose(); return; }
    setBusy(true); setErr("");
    try { await Paddock.renameAgent(a.id, n); onClose(); } catch (e) { setErr(failText(e)); setBusy(false); }
  };
  return <Modal title={t("Rename")} onClose={onClose} width={400}
    foot={<><button class="btn" onClick={onClose}>{t("Cancel")}</button><span class="spacer" /><button class="btn primary" disabled={busy || !v.trim()} onClick={go}>{t("Rename")}</button></>}>
    <input class="input" autoFocus maxLength={32} value={v} placeholder={t("What it does, e.g. Backend, Tests, Code review")}
      onFocus={(e) => (e.target as HTMLInputElement).select()} onInput={(e) => setV((e.target as HTMLInputElement).value)}
      onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") go(); else if (e.key === "Escape") onClose(); }} />
    {err && <div class="notice nm-err">{err}</div>}
  </Modal>;
}

const sourceName: Record<string, string> = { user: "Named by you", delegate: "Named by its lead", auto: "Named from its task", fallback: "Default name" };

/** AgentHoverCard is the full picture of an agent: name, vendor, model,
 *  machine, who delegated it and what it was asked to do. */
export function AgentHoverCard({ a: a0, w: w0 }: { a: TreeNode; w?: Workspace }) {
  const live = useWorkspace();
  const w = w0 ?? live;
  const a = agentOf(w, a0);
  const name = a?.name ?? a0.name;
  const by = a?.delegated_by || (a && !a.origin ? a.parent_id : "") || "";
  const byA = by ? w?.agents.find((x) => x.id === by) : undefined;
  const forkOf = a?.origin ? w?.agents.find((x) => x.id === a.origin) : undefined;
  const model = a?.model ?? (a0 as ConversationRow).model;
  const device = a?.device ?? (a0 as ConversationRow).device;
  const row = (label: string, value: ComponentChildren) => value ? <div class="hc-row"><span class="hc-k">{label}</span><span class="hc-v">{value}</span></div> : null;
  return <div class="hc glass" role="tooltip">
    <div class="row hc-head">
      <Mark icon={a0.icon} name={a0.program_name} size={28} />
      <div class="grow" style={{ minWidth: 0 }}>
        <div class="hc-name">{name}</div>
        <div class="faint tiny nowrap">{a0.program_name}{a?.name_source && sourceName[a.name_source] ? " · " + t(sourceName[a.name_source]) : ""}</div>
      </div>
    </div>
    {row(t("Model"), model && <span class="mono">{model}</span>)}
    {row(t("Machine"), device)}
    {row(t("Delegated by"), byA ? byA.name : by)}
    {row(t("Forked from"), forkOf?.name)}
    {a?.task_desc && <div class="hc-task">{a.task_desc}</div>}
  </div>;
}

/** useHoverCard shows an agent's hover card after a short pause over an
 *  element: <a {...hc.bind(agent)}>…</a> … {hc.card}. */
export function useHoverCard(w?: Workspace, delay = 450) {
  const [st, setSt] = useState<{ a: TreeNode; r: DOMRect } | null>(null);
  const timer = useRef<number>(0);
  useEffect(() => () => clearTimeout(timer.current), []);
  const hide = () => { clearTimeout(timer.current); setSt(null); };
  const W = 280;
  let card: JSX.Element | null = null;
  if (st) {
    const below = st.r.bottom + 180 < window.innerHeight;
    const left = Math.max(8, Math.min(st.r.left, window.innerWidth - W - 8));
    const style: JSX.CSSProperties = below ? { left, top: st.r.bottom + 6, width: W } : { left, bottom: window.innerHeight - st.r.top + 6, width: W };
    card = createPortal(<div class="hc-at" style={style}><AgentHoverCard a={st.a} w={w} /></div>, document.body);
  }
  return {
    bind: (a: TreeNode) => ({
      onMouseEnter: (e: MouseEvent) => {
        const el = e.currentTarget as HTMLElement;
        clearTimeout(timer.current);
        timer.current = window.setTimeout(() => setSt({ a, r: el.getBoundingClientRect() }), delay);
      },
      onMouseLeave: hide,
      onMouseDown: hide,
    }),
    hide,
    card,
  };
}

/** WithHoverCard wraps children so hovering them shows a's card. */
export function WithHoverCard({ a, w, children, class: cls = "" }: { a: TreeNode; w?: Workspace; children: ComponentChildren; class?: string }) {
  const hc = useHoverCard(w);
  return <span class={"hc-wrap " + cls} {...hc.bind(a)}>{children}{hc.card}</span>;
}
