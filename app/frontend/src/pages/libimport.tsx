// Importing MCP servers and skills into the library (CONCEPTS §4, Library).
// Every import is a plan first: the preview (a dry run) says per item what
// importing would do and what it runs, needs and reaches; the user picks
// items and confirms; syncing to the agents is offered afterwards.

import { createPortal } from "preact/compat";
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Paddock, Shell, type ImportMCP, type ImportSkill, type ImportPlan, type ImportSource, type ImportLocations, type SyncReport } from "../mygo";
import { errText, inShell, isPhone, workspace, bytes, useWorkspace } from "../lib";
import { Icon, Seg, Empty } from "../ui";
import { t as tr } from "../i18n";
import { agentdText } from "../agentd_zh";
import "../libimport.css";

type Kind = "mcp" | "skill";
type McpWay = "text" | "file" | "url" | "agents";
type SkillWay = "folder" | "zip" | "git" | "agents";
type Item = ImportMCP | ImportSkill;

const pickable = (a: string) => a === "add" || a === "replace" || a === "conflict";
const actionName: Record<string, [string, string]> = {
  add: ["New", "ok"], replace: ["Replaces", "warn"], unchanged: ["Unchanged", ""], conflict: ["Conflict", "warn"],
  duplicate: ["Duplicate", ""], invalid: ["Invalid", "error"], skip: ["Skipped", ""],
};

/** LibImport is the Library page's Import button and its sheet. */
export function LibImport() {
  const [open, setOpen] = useState(false);
  return <>
    <button class="btn sm primary" onClick={() => setOpen(true)}><Icon name="plus" size={12} />{tr("Import")}</button>
    {open && <ImportSheet onClose={() => setOpen(false)} />}
  </>;
}

function ImportSheet({ onClose }: { onClose: () => void }) {
  const [kind, setKind] = useState<Kind>("mcp");
  const [mcpWay, setMcpWay] = useState<McpWay>("text");
  const [skillWay, setSkillWay] = useState<SkillWay>("folder");
  const [src, setSrc] = useState<ImportSource | null>(null);
  const [plan, setPlan] = useState<ImportPlan | null>(null);
  const [envRefs, setEnvRefs] = useState(false);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [done, setDone] = useState<ImportPlan | null>(null);
  const [synced, setSynced] = useState<SyncReport | null>(null);

  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    addEventListener("keydown", esc);
    return () => removeEventListener("keydown", esc);
  }, []);

  const items = (p: ImportPlan | null): Item[] => (kind === "mcp" ? p?.mcp : p?.skills) ?? [];
  const preview = async (s: ImportSource, refs = envRefs) => {
    setBusy(true); setErr("");
    try {
      const p = await Paddock.previewImport({ ...s, skills: kind === "skill" }, { env_refs: refs });
      if (!p) return;
      setSrc(s); setPlan(p);
      setPicked(new Set(items(p).filter((i) => i.action === "add").map((i) => i.name)));
    } catch (e) { setErr(agentdText(errText(e))); } finally { setBusy(false); }
  };
  const doImport = async () => {
    if (!src || !plan) return;
    setBusy(true); setErr("");
    const only = [...picked];
    const replace = items(plan).some((i) => picked.has(i.name) && i.action === "conflict");
    try {
      const p = await Paddock.importLibrary({ ...src, skills: kind === "skill" }, { only, replace, env_refs: envRefs });
      setDone(p ?? { dry_run: false });
      workspace.refresh();
    } catch (e) { setErr(agentdText(errText(e))); } finally { setBusy(false); }
  };
  const sync = async () => {
    setBusy(true); setErr("");
    try { setSynced(await Paddock.syncLibrary(false, [])); workspace.refresh(); } catch (e) { setErr(agentdText(errText(e))); } finally { setBusy(false); }
  };
  const back = () => { setPlan(null); setErr(""); };
  const switchKind = (k: Kind) => { setKind(k); setPlan(null); setErr(""); };

  const imported = items(done).filter((i) => i.action === "add" || i.action === "replace");
  const title = done ? tr("Imported") : plan ? sourceLabel(src!) : tr("Import into the library");

  return createPortal(<div class="modal-bg" onClick={onClose}><div class="card modal li-sheet" onClick={(e) => e.stopPropagation()}>
    <div class="li-head">
      {plan && !done && <button class="btn sm ghost" onClick={back} title={tr("Back")}><Icon name="chevron.left" size={13} /></button>}
      <h2 class="grow"><span class="li-src" title={src?.text}>{title}</span></h2>
      {!plan && !done && <Seg value={kind} onChange={switchKind} options={[["mcp", tr("MCP servers")], ["skill", tr("Skills")]]} />}
      <button class="btn sm ghost" onClick={onClose} title={tr("Close")}><Icon name="xmark" size={13} /></button>
    </div>

    {done ? <div class="li-body"><div class="li-done">
      <Icon name="check" size={22} />
      <b>{imported.length === 1 ? tr("Imported {0}", imported[0].name) : tr("Imported {0} items", imported.length)}</b>
      {synced ? <span class="muted small">{synced.changes.length ? tr("Synced to the agents: {0} changes", synced.changes.length) : tr("The agents already have everything")}</span>
        : <span class="muted small">{tr("Agents get it on the next sync")}</span>}
      {[...(done.problems ?? []), ...(synced?.problems ?? [])].map((p) => <div key={p} class="li-warn small">{agentdText(p)}</div>)}
    </div></div>
      : plan ? <PlanList kind={kind} plan={plan} picked={picked} setPicked={setPicked}
        envRefs={kind === "mcp" ? envRefs : undefined} setEnvRefs={(v) => { setEnvRefs(v); src && preview(src, v); }} busy={busy} />
        : <div class="li-body">
          <div class="li-ways">{kind === "mcp"
            ? <Seg value={mcpWay} onChange={(v) => { setMcpWay(v); setErr(""); }} options={[["text", tr("Paste")], ["file", tr("File")], ["url", tr("URL")], ["agents", tr("Agents")]]} />
            : <Seg value={skillWay} onChange={(v) => { setSkillWay(v); setErr(""); }} options={[["folder", tr("Folder")], ["zip", tr("Zip")], ["git", tr("Git")], ["agents", tr("Agents")]]} />}
          </div>
          {kind === "mcp" && mcpWay === "text" && <PasteConfig busy={busy} onScan={preview} />}
          {kind === "mcp" && mcpWay === "file" && <PickPath busy={busy} onScan={preview} file />}
          {kind === "mcp" && mcpWay === "url" && <AddURL busy={busy} onScan={preview} />}
          {kind === "skill" && skillWay === "folder" && <PickPath busy={busy} onScan={preview} />}
          {kind === "skill" && skillWay === "zip" && <DropZip busy={busy} onScan={preview} />}
          {kind === "skill" && skillWay === "git" && <GitURL busy={busy} onScan={preview} />}
          {((kind === "mcp" && mcpWay === "agents") || (kind === "skill" && skillWay === "agents")) && <FromAgents kind={kind} busy={busy} onScan={preview} />}
        </div>}

    {err && <div class="err-item li-err">{err}</div>}
    {(plan || done) && <div class="li-foot">
      {done ? <><span class="spacer" />
        {!synced && imported.length > 0 && <button class="btn" disabled={busy} onClick={sync}>{busy ? <span class="spin" /> : <Icon name="loop" size={13} />}{tr("Sync to agents")}</button>}
        <button class="btn primary" onClick={onClose}>{tr("Done")}</button></>
        : <><span class="muted small">{tr("{0} of {1} selected", picked.size, items(plan).filter((i) => pickable(i.action)).length)}</span><span class="spacer" />
          <button class="btn" onClick={onClose}>{tr("Cancel")}</button>
          <button class="btn primary" disabled={!picked.size || busy} onClick={doImport}>{busy && <span class="spin" />}{picked.size === 1 ? tr("Import 1 item") : tr("Import {0} items", picked.size)}</button></>}
    </div>}
  </div></div>, document.body);
}

function sourceLabel(s: ImportSource) {
  switch (s.kind) {
    case "text": return tr("Pasted config");
    case "zip": return s.name || "zip";
    case "agents": return !s.agents?.length || s.agents.includes("all") ? tr("All agents") : s.agents.join(", ");
  }
  return s.text ?? "";
}

type ScanProps = { busy: boolean; onScan: (s: ImportSource) => void };

const PreviewBtn = ({ busy, disabled, onClick }: { busy: boolean; disabled: boolean; onClick: () => void }) =>
  <button class="btn primary" disabled={disabled || busy} onClick={onClick}>{busy && <span class="spin" />}{tr("Preview")}</button>;

const val = (e: Event) => (e.target as HTMLInputElement).value;

function PasteConfig({ busy, onScan }: ScanProps) {
  const [text, setText] = useState("");
  const [name, setName] = useState("");
  const lone = /^\s*\{\s*"(command|url|httpUrl|serverUrl)"/.test(text);
  return <div class="col gap8">
    <textarea class="input mono li-json" autoFocus spellcheck={false} value={text} onInput={(e) => setText(val(e))}
      placeholder={'{\n  "mcpServers": {\n    "github": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"] }\n  }\n}'} />
    <div class="row gap8">
      {lone && <input class="input" style={{ width: 200 }} placeholder={tr("Name")} value={name} onInput={(e) => setName(val(e))} />}
      <span class="spacer" />
      <PreviewBtn busy={busy} disabled={!text.trim()} onClick={() => onScan({ kind: "text", text, name: lone ? name : undefined })} />
    </div>
  </div>;
}

/** PickPath: an MCP config file, or a skills folder (or .zip) on the Hub. */
function PickPath({ busy, onScan, file }: ScanProps & { file?: boolean }) {
  const [p, setP] = useState("");
  const kind = file ? "file" : "folder";
  const canPick = inShell && !isPhone();
  const choose = async () => {
    try {
      const d = file ? await Shell.chooseFile(tr("Choose an MCP config"), ["json", "jsonc", "toml"]) : await Shell.chooseFolder(tr("Choose a skills folder"));
      if (d) { setP(d); onScan({ kind, text: d }); }
    } catch { /* canceled */ }
  };
  return <div class="col gap8">
    <div class="row gap8">
      <input class="input mono grow" autoFocus placeholder={file ? "~/.cursor/mcp.json" : "~/skills"} value={p} onInput={(e) => setP(val(e))} onKeyDown={(e) => e.key === "Enter" && p.trim() && onScan({ kind, text: p.trim() })} />
      {canPick && <button class="btn" onClick={choose}><Icon name="folder" size={13} />{tr("Choose…")}</button>}
    </div>
    <div class="row"><span class="spacer" /><PreviewBtn busy={busy} disabled={!p.trim()} onClick={() => onScan({ kind, text: p.trim() })} /></div>
  </div>;
}

function AddURL({ busy, onScan }: ScanProps) {
  const [url, setURL] = useState("");
  const [name, setName] = useState("");
  const [tp, setTp] = useState<"" | "http" | "sse">("");
  const ok = /^https?:\/\/\S+$/.test(url.trim());
  const go = () => ok && onScan({ kind: "url", text: url.trim(), name: name.trim() || undefined, transport: tp });
  return <div class="col gap8">
    <input class="input mono" autoFocus placeholder="https://mcp.example.com/mcp" value={url} onInput={(e) => setURL(val(e))} onKeyDown={(e) => e.key === "Enter" && go()} />
    <div class="row gap8">
      <input class="input" style={{ width: 200 }} placeholder={tr("Name (optional)")} value={name} onInput={(e) => setName(val(e))} />
      <Seg value={tp} onChange={setTp} options={[["", tr("Auto")], ["http", "HTTP"], ["sse", "SSE"]]} />
      <span class="spacer" />
      <PreviewBtn busy={busy} disabled={!ok} onClick={go} />
    </div>
  </div>;
}

function DropZip({ busy, onScan }: ScanProps) {
  const [over, setOver] = useState(false);
  const [err, setErr] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const take = (f: File | undefined) => {
    setErr("");
    if (!f) return;
    if (!/\.zip$/i.test(f.name)) { setErr(tr("Drop a .zip file")); return; }
    const r = new FileReader();
    r.onload = () => onScan({ kind: "zip", name: f.name, data: String(r.result).replace(/^data:[^,]*,/, "") });
    r.readAsDataURL(f);
  };
  return <div class={"li-drop" + (over ? " over" : "")} onClick={() => input.current?.click()}
    onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)}
    onDrop={(e) => { e.preventDefault(); setOver(false); take(e.dataTransfer?.files[0]); }}>
    {busy ? <span class="spin" /> : <Icon name="arrow.down.circle" size={22} />}
    <span>{tr("Drop a zip of skills, or click to choose")}</span>
    {err && <span class="li-warn">{err}</span>}
    <input ref={input} type="file" accept=".zip,application/zip" hidden onChange={(e) => take((e.target as HTMLInputElement).files?.[0])} />
  </div>;
}

function GitURL({ busy, onScan }: ScanProps) {
  const [url, setURL] = useState("");
  const [ref, setRef] = useState("");
  const [sub, setSub] = useState("");
  const ok = /^(https?:\/\/|ssh:\/\/|file:\/\/|git@)\S+$/.test(url.trim());
  const go = () => ok && onScan({ kind: "git", text: url.trim(), ref: ref.trim() || undefined, subpath: sub.trim() || undefined });
  return <div class="col gap8">
    <input class="input mono" autoFocus placeholder="https://github.com/anthropics/skills" value={url} onInput={(e) => setURL(val(e))} onKeyDown={(e) => e.key === "Enter" && go()} />
    <div class="row gap8">
      <input class="input mono" style={{ width: 150 }} placeholder={tr("Branch or tag")} value={ref} onInput={(e) => setRef(val(e))} />
      <input class="input mono grow" placeholder={tr("Folder in the repository")} value={sub} onInput={(e) => setSub(val(e))} />
      <PreviewBtn busy={busy} disabled={!ok} onClick={go} />
    </div>
  </div>;
}

function FromAgents({ kind, busy, onScan }: ScanProps & { kind: Kind }) {
  const w = useWorkspace();
  const [locs, setLocs] = useState<ImportLocations | null>(null);
  const [err, setErr] = useState("");
  const [agent, setAgent] = useState("all");
  useEffect(() => { Paddock.importSources("").then((l) => setLocs(l ?? { mcp: [], skills: {} })).catch((e) => { setErr(agentdText(errText(e))); setLocs({ mcp: [], skills: {} }); }); }, []);
  if (err) return <div class="err-item">{err}</div>;
  if (!locs) return <div class="li-center"><span class="spin" /></div>;
  const nameOf = (id: string) => locs.mcp?.find((l) => l.agent === id)?.name ?? w?.programs.find((p) => p.id === id)?.name ?? id;
  const opts: [string, string, string][] = kind === "mcp"
    ? [...new Set((locs.mcp ?? []).map((l) => l.agent))].map((id) => [id, nameOf(id), (locs.mcp ?? []).filter((l) => l.agent === id).map((l) => l.path).join("\n")])
    : Object.entries(locs.skills ?? {}).map(([id, dir]) => [id, nameOf(id), dir]);
  if (!opts.length) return <Empty title={tr("No agent configs found on the Hub")} />;
  const tip = agent === "all" ? opts.map((o) => o[2]).join("\n") : opts.find((o) => o[0] === agent)?.[2];
  return <div class="row gap8">
    <select class="input grow" value={agent} title={tip} onChange={(e) => setAgent((e.target as HTMLSelectElement).value)}>
      <option value="all">{tr("All agents")}</option>
      {opts.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
    </select>
    <PreviewBtn busy={busy} disabled={false} onClick={() => onScan({ kind: "agents", agents: [agent] })} />
  </div>;
}

// ---- the plan ----

function PlanList({ kind, plan, picked, setPicked, envRefs, setEnvRefs, busy }: {
  kind: Kind; plan: ImportPlan; picked: Set<string>; setPicked: (s: Set<string>) => void;
  envRefs?: boolean; setEnvRefs: (v: boolean) => void; busy: boolean;
}) {
  const [open, setOpen] = useState("");
  const items: Item[] = (kind === "mcp" ? plan.mcp : plan.skills) ?? [];
  const can = items.filter((i) => pickable(i.action));
  const all = can.length > 0 && can.every((i) => picked.has(i.name));
  const toggle = (n: string) => { const s = new Set(picked); s.has(n) ? s.delete(n) : s.add(n); setPicked(s); };
  const anySecret = kind === "mcp" && (plan.mcp ?? []).some((m) => m.secrets?.length);
  return <div class="li-body">
    {plan.problems?.map((p) => <div key={p} class="li-warn small">{agentdText(p)}</div>)}
    {items.length === 0 ? <Empty title={tr("Nothing to import")} /> : <>
      <div class="row gap12 li-all">
        <label class="row gap8"><input type="checkbox" checked={all} disabled={!can.length} onChange={() => setPicked(all ? new Set() : new Set(can.map((i) => i.name)))} /><span class="label">{tr("Select all")}</span></label>
        <span class="spacer" />
        {envRefs !== undefined && (anySecret || envRefs) && <label class="row gap8 small" title={tr("Secrets written in the config become ${VAR} references; set the variables in each agent's environment")}>
          <input type="checkbox" checked={envRefs} disabled={busy} onChange={() => setEnvRefs(!envRefs)} />{tr("Move secrets to variables")}{busy && <span class="spin" />}
        </label>}
      </div>
      <div class="card list li-list">{items.map((it) => <PlanRow key={it.name + it.action} it={it} on={picked.has(it.name)} toggle={() => toggle(it.name)} open={open === it.name} setOpen={(v) => setOpen(v ? it.name : "")} />)}</div>
    </>}
  </div>;
}

const isMCP = (it: Item): it is ImportMCP => "transport" in it;
const hostText = (u: string) => u.replace(/^\w+:\/\//, "").replace(/\/.*$/, "");

function PlanRow({ it, on, toggle, open, setOpen }: { it: Item; on: boolean; toggle: () => void; open: boolean; setOpen: (v: boolean) => void }) {
  const [label, cls] = actionName[it.action] ?? [it.action, ""];
  const mcp = isMCP(it);
  const line2 = mcp ? it.runs || it.url : it.description;
  const meta: ComponentChildren[] = [];
  if (mcp) {
    const needs = it.env_needed ?? [];
    if (needs.length) meta.push(<span title={needs.join("\n")}><Icon name="lock" size={11} />{needs.length === 1 ? needs[0] : tr("{0} variables", needs.length)}</span>);
    if (it.secrets?.length) meta.push(<span class="li-warn" title={it.secrets.map(agentdText).join("\n")}><Icon name="lock" size={11} />{tr("Secret in the config")}</span>);
    if (it.oauth) meta.push(<span class="li-warn" title={it.oauth}>{tr("Needs sign-in")}</span>);
  } else {
    meta.push(<span><Icon name="doc" size={11} />{tr(it.files === 1 ? "{0} file" : "{0} files", it.files)} · {bytes(it.bytes)}</span>);
    if (it.scripts?.length) meta.push(<span title={it.scripts.map((s) => s.path).join("\n")}><Icon name="terminal" size={11} />{tr(it.scripts.length === 1 ? "{0} script" : "{0} scripts", it.scripts.length)}</span>);
    if (it.findings?.length) meta.push(<span class="li-warn" title={it.findings.map((f) => `${f.file}:${f.line ?? ""} ${f.text}`).join("\n")}>{tr(it.findings.length === 1 ? "{0} finding" : "{0} findings", it.findings.length)}</span>);
  }
  const net = it.network ?? [];
  if (net.length) meta.splice(mcp ? 1 : 2, 0, <span title={net.join("\n")}><Icon name="globe" size={11} />{net.length === 1 ? hostText(net[0]) : tr("{0} hosts", net.length)}</span>);
  return <div class={"li-item" + (on ? " on" : "")}>
    <div class="li-row">
      <input type="checkbox" checked={on} disabled={!pickable(it.action)} onChange={toggle} title={it.reason && agentdText(it.reason)} />
      <div class="grow" style={{ minWidth: 0 }} onClick={() => setOpen(!open)}>
        <div class="row li-gap6">
          <b class="nowrap">{it.name}</b>
          {mcp && <span class="chip">{it.transport === "stdio" ? tr("local") : it.transport.toUpperCase()}</span>}
          <span class={"pill " + cls} title={it.reason && agentdText(it.reason)}>{tr(label)}</span>
        </div>
        {line2 && <div class={"li-line2 nowrap" + (mcp ? " mono" : "")} title={line2}>{line2}</div>}
        {meta.length > 0 && <div class="li-meta">{meta}</div>}
      </div>
      <button class="btn sm ghost" onClick={() => setOpen(!open)} title={open ? tr("Hide details") : tr("Details")}><Icon name={open ? "chevron.down" : "chevron.right"} size={12} /></button>
    </div>
    {open && <Details it={it} />}
  </div>;
}

const chips = (xs: string[], gold = false) => <div class="row wrap gap4">{xs.map((x) => <span key={x} class={"chip mono" + (gold ? " gold" : "")}>{x}</span>)}</div>;
const lines = (xs: string[], warn = false) => <div class="col li-gap2">{xs.map((x) => <span key={x} class={warn ? "li-warn" : ""}>{x}</span>)}</div>;

function Details({ it }: { it: Item }) {
  const rows: [string, ComponentChildren][] = [];
  if (it.reason) rows.push([tr("Why"), agentdText(it.reason)]);
  if (isMCP(it)) {
    if (it.runs) rows.push([tr("Runs"), <code class="mono li-code">{it.runs}</code>]);
    if (it.url) rows.push([tr("Connects to"), <code class="mono li-code">{it.url}</code>]);
    if (it.binary) rows.push([tr("Program"), <span class="mono">{it.binary}</span>]);
    if (it.env_needed?.length) rows.push([tr("Needs"), chips(it.env_needed, true)]);
    if (it.env?.length) rows.push([tr("Environment"), chips(it.env)]);
    if (it.headers?.length) rows.push([tr("Headers"), chips(it.headers)]);
    if (it.secrets?.length) rows.push([tr("Secrets"), lines(it.secrets.map(agentdText), true)]);
    if (it.oauth) rows.push([tr("Sign-in"), <span class="li-warn">{it.oauth}</span>]);
  } else {
    if (it.scripts?.length) rows.push([tr("Scripts"), <div class="col li-gap2">{it.scripts.map((s) => <span key={s.path} class="row gap8"><code class="mono">{s.path}</code><span class="faint tiny">{s.kind}{s.exec ? " · " + tr("executable") : ""}</span></span>)}</div>]);
    if (it.findings?.length) rows.push([tr("Findings"), <div class="col li-gap2">{it.findings.map((f, i) => <div key={i} class="col" style={{ gap: 1 }}>
      <span class="faint tiny">{tr(findingName[f.kind] ?? f.kind)} · {f.file}{f.line ? ":" + f.line : ""}</span><code class="mono li-code">{f.text}</code></div>)}</div>]);
  }
  if (it.network?.length) rows.push([tr("Network"), chips(it.network)]);
  if (it.notes?.length) rows.push([tr("Notes"), lines(it.notes.map(agentdText))]);
  const src = it.source;
  const from = (isMCP(it) && it.from) || [src?.source, src?.ref, src?.path, src?.commit?.slice(0, 7)].filter(Boolean).join(" · ");
  if (from) rows.push([tr("From"), <span class="mono faint nowrap" title={from}>{from}</span>]);
  return <div class="li-detail">{rows.map(([k, v], i) => <div key={i} class="li-drow"><span class="label">{k}</span><div style={{ minWidth: 0 }}>{v}</div></div>)}</div>;
}

const findingName: Record<string, string> = { download: "Piped download", credentials: "Reads credentials", hidden: "Hidden file", env: "Reads environment" };
