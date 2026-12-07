// Agent programs, devices and the library (CONCEPTS §5.9–5.11).

import { useEffect, useState } from "preact/hooks";
import { Paddock, Shell, type AgentDefault, type AgentSetup, type Device, type HubSummary, type PairingOffer, type NodeInvite } from "../mygo";
import { useWorkspace, agoText, nativeChrome, isPhone, inShell, errText, can, workspace, useRoute, navigate, platform } from "../lib";
import { Logo, Icon, PageHead, Empty, Bar, Seg, Toggle, ModelPicker, agentModes, agentEfforts, tj } from "../ui";
import { Loading } from "./board";
import { LibImport } from "./libimport";
import { Modal } from "../treeops";
import { t as tr } from "../i18n";
import { Dropdown } from "../dropdown";

export function Agents() {
  const w = useWorkspace();
  const [open, setOpen] = useState("");
  const [setup, setSetup] = useState("");
  if (!w) return <Loading />;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page wide">
      <PageHead title={tr("Agent programs")} sub={tr("Coding agents on each device, how Paddock talks to them (ACP), and what each starts with. Every agent goes through the gateway unless set to direct.")} />
      {w.programs.length === 0 ? <Empty title={tr("No agent programs found")}>{tr("agentd lists the agents it can start; install one with its command.")}</Empty>
        : <div class="card list aglist">{[...w.programs].sort(byFame).map((p) => {
          const d = w.defaults?.[p.id] ?? {};
          const isOpen = open === p.id;
          return <div key={p.id + p.device} style={{ borderTop: "1px solid var(--border)" }}>
            <div class="agrow">
              <Logo icon={p.icon} name={p.name} size={20} />
              <div style={{ minWidth: 0 }}><b class="nowrap">{p.name}</b><div class="faint tiny nowrap">{p.device} · {p.acp === "adapter" ? tr("ACP adapter") : tr("native ACP")}</div></div>
              <div class="agver">{p.installed ? <span class="row gap4"><span class="mono small">{p.version ?? "—"}</span>{p.latest && p.version && p.latest !== p.version && <span class="chip gold">{tr("{0} available", p.latest)}</span>}</span> : <span class="faint small">{tr("Not installed")}</span>}</div>
              <div class="agdefs row gap4">
                {p.installed && <>
                  {d.model ? (d.model.startsWith("group/") ? <Icon name="arrow.triangle.branch" size={13} /> : <Logo icon={w.models?.find((m) => m.id === d.model)?.icon} size={13} />) : null}
                  <span class="mono small nowrap">{d.model || <span class="faint">{tr("agent's own model")}</span>}</span>
                  {d.mode && <span class="chip">{tr((agentModes[p.id] ?? []).find(([v]) => v === d.mode)?.[1] ?? d.mode)}</span>}
                  {d.effort && <span class="chip">{tr("effort {0}", tr(d.effort))}</span>}
                </>}
              </div>
              <div class="agwire">{!p.installed ? null : p.wiring === "direct" || d.direct ? <span class="muted small">{tr("Direct to vendor")}</span> : <span class="chip">{tr("Through gateway")}</span>}</div>
              {p.installed ? <span class="row gap4">
                <button class="btn sm" disabled={!can(w, "full")} onClick={() => setSetup(p.id)}>{tr("Set up")}</button>
                <button class="btn sm" disabled={!can(w, "full")} onClick={() => setOpen(isOpen ? "" : p.id)}>{isOpen ? tr("Done") : tr("Defaults")}</button></span>
                : p.install && <InstallButton id={p.id} cmd={p.install} disabled={!can(w, "full")} onDone={() => setSetup(p.id)} />}
            </div>
            {isOpen && <DefaultsEditor id={p.id} />}
          </div>;
        })}</div>}
    </div>
    {setup && <SetupSheet id={setup} onClose={() => setSetup("")} />}
  </div>;
}

// Best known first: the order people look for them in.
const fame = ["claude", "codex", "antigravity", "copilot", "cursor", "gemini", "opencode", "kimi", "qwen", "cline", "grok", "goose",
  "droid", "kiro", "hermes", "openclaw", "pi", "qoder", "codebuddy", "auggie", "vibe", "crush", "dsh", "mcode", "codewhale"];
const byFame = (a: { id: string }, b: { id: string }) => {
  const r = (id: string) => { const i = fame.indexOf(id); return i < 0 ? fame.length : i; };
  return r(a.id) - r(b.id) || a.id.localeCompare(b.id);
};

/** InstallButton installs an agent program with one click (agentd runs
 *  the best installer for the machine: npm, brew, the vendor's script…)
 *  and follows it until it is done. */
function InstallButton({ id, cmd, disabled, onDone }: { id: string; cmd: string; disabled?: boolean; onDone?: () => void }) {
  const [job, setJob] = useState<{ running: boolean; ok: boolean; error?: string; log: string } | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    if (!job?.running) return;
    const t = window.setInterval(async () => {
      try { const j = await Paddock.agentInstallStatus(id); if (j) setJob(j); if (j && !j.running && j.ok) { workspace.refresh(); onDone?.(); } } catch { /* keep polling */ }
    }, 1500);
    return () => clearInterval(t);
  }, [job?.running, id]);
  const start = async () => {
    setErr("");
    try { const j = await Paddock.installAgent(id); setJob(j); } catch (e) { setErr(errText(e)); }
  };
  const tail = (job?.log ?? "").trim().split("\n").slice(-6).join("\n");
  if (job?.running) return <span class="row gap4 small faint" title={tail}><span class="spin" />{tr("Installing…")}</span>;
  if (job && !job.ok || err) return <span class="row gap4">
    <span class="small" style={{ color: "var(--red)" }} title={tail || err}>{tr("Install failed")}</span>
    <button class="btn sm" disabled={disabled} onClick={start}>{tr("Retry")}</button></span>;
  return <button class="btn sm" disabled={disabled} title={cmd} onClick={start}><Icon name="download" size={13} />{tr("Install")}</button>;
}

/** SetupSheet sets an agent up: through the quota pool (a model of it;
 *  Paddock points the agent's own config at the gateway, backed up) or
 *  direct to its own subscription (the config put back). */
function SetupSheet({ id, onClose }: { id: string; onClose: () => void }) {
  const w = useWorkspace()!;
  const prog = w.programs.find((p) => p.id === id);
  const [s, setS] = useState<AgentSetup | null>(null);
  const [mode, setMode] = useState("pool");
  const [model, setModel] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [done, setDone] = useState<AgentSetup | null>(null);
  useEffect(() => {
    Paddock.agentSetup(id).then((v) => { if (v) { setS(v); setMode(v.mode || "pool"); setModel(v.model ?? ""); } }).catch((e) => setErr(errText(e)));
  }, [id]);
  const launch = id === "claude" || id === "codex";
  const apply = async () => {
    setBusy(true); setErr("");
    try { const v = await Paddock.setUpAgent(id, mode, mode === "pool" ? model : ""); if (v) { setDone(v); workspace.refresh(); } } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  const choice = (m: string, title: string, body: string) => <button class={"card setup-choice" + (mode === m ? " on" : "")} onClick={() => setMode(m)} aria-pressed={mode === m}>
    <b>{title}</b><span class="faint small">{body}</span></button>;
  return <Modal title={tr("Set up {0}", prog?.name ?? id)} onClose={onClose} width={560}
    foot={done ? <><span class="spacer" /><button class="btn primary" onClick={onClose}>{tr("Done")}</button></>
      : <><span class="spacer" /><button class="btn" onClick={onClose}>{tr("Cancel")}</button>
        <button class="btn primary" disabled={busy || !s || (mode === "pool" && !model)} onClick={apply}>{busy ? <span class="spin" /> : tr("Apply")}</button></>}>
    {!s && !err ? <span class="spin" /> : done ? <div class="col gap8">
      <b>{done.mode === "pool" ? tr("Through the quota pool · {0}", done.model ?? "") : tr("Direct to its own subscription")}</b>
      {done.changes?.length ? <><span class="faint small">{tr("Changed, with a backup Paddock can restore:")}</span>
        {done.changes.map((c) => <code key={c} class="mono tiny">{c}</code>)}</>
        : <span class="faint small">{launch ? tr("Paddock gives it the gateway when it starts it: its own config is untouched.") : tr("Its own config needed no change.")}</span>}
    </div> : <div class="col gap8">
      {choice("pool", tr("Through the quota pool"), tr("Every plan in the pool, switching accounts when one runs out. Pick the model it starts with."))}
      {mode === "pool" && <div style={{ paddingLeft: 4 }}><ModelPicker value={model} models={w.models ?? []} onChange={setModel} width={320} /></div>}
      {choice("direct", tr("Direct to its own subscription"), tr("Its own sign-in, as if Paddock weren't there: no routing, no pooling."))}
      {s && !launch && (s.wireable
        ? <span class="faint tiny">{mode === "pool" ? tr("Paddock points its own config at the gateway and keeps a backup.") : s.wired ? tr("Paddock puts its own config back as it was.") : ""}</span>
        : s.note && <span class="faint tiny">{s.note}</span>)}
    </div>}
    {err && <div class="err-item">{err}</div>}
  </Modal>;
}

function DefaultsEditor({ id }: { id: string }) {
  const w = useWorkspace()!;
  const cur = w.defaults?.[id] ?? {};
  const [err, setErr] = useState("");
  const save = async (patch: Partial<AgentDefault>) => {
    setErr("");
    try { await Paddock.setDefault(id, { ...cur, ...patch }); workspace.refresh(); } catch (e) { setErr(errText(e)); }
  };
  const modes = agentModes[id];
  const efforts = agentEfforts[id];
  const devices = w.devices.filter((d) => !d.perm && d.kind !== "phone");
  return <div class="row wrap gap16" style={{ padding: "4px 12px 14px 44px", alignItems: "flex-end" }}>
    <div class="col gap4"><label class="label">{tr("Default model")}</label><ModelPicker value={cur.model ?? ""} models={w.models ?? []} onChange={(v) => save({ model: v })} width={240} /></div>
    {modes && <div class="col gap4"><label class="label">{tr("Mode")}</label>
      <Dropdown value={cur.mode ?? ""} onChange={(v) => save({ mode: v as string })} options={[{ value: "", label: tr("Agent's default") }, ...modes.map(([v, l]) => ({ value: v, label: tr(l) }))]} /></div>}
    {efforts && <div class="col gap4"><label class="label">{tr("Reasoning effort")}</label>
      <Dropdown value={cur.effort ?? ""} onChange={(v) => save({ effort: v as string })} options={[{ value: "", label: tr("Default") }, ...efforts.map((v) => ({ value: v, label: tr(v) }))]} /></div>}
    <div class="col gap4"><label class="label">{tr("Device")}</label>
      <Dropdown value={cur.device ?? ""} onChange={(v) => save({ device: v as string })} options={[{ value: "", label: tr("The Hub") }, ...devices.map((d) => ({ value: d.name, label: d.name }))]} /></div>
    {w.programs?.some((p) => p.id === id && p.native) && <div class="col gap4"><label class="label">{tr("Connection")}</label>
      <Dropdown value={cur.driver ?? ""} onChange={(v) => save({ driver: v as string })} options={[
        { value: "", label: tr("ACP adapter") }, { value: "native", label: tr("Native protocol") }]} /></div>}
    <div class="col gap4"><label class="label">{id === "claude" ? tr("Direct to Anthropic") : tr("Direct to its own subscription")}</label>
      <div class="row" style={{ height: 30 }}><Toggle on={!!cur.direct} onChange={(v) => save({ direct: v })} /><span class="faint tiny">{tr("Skips the gateway: no routing, no quota pooling")}</span></div></div>
    {err && <div class="err-item">{err}</div>}
  </div>;
}

// English names; shown through tr().
const kindName: Record<string, string> = { hub: "Hub", ssh: "SSH node", node: "Node", phone: "Phone", desktop: "Computer" };
export const permName: Record<string, string> = { view: "View only", approve: "Approve", full: "Full" };
export const routeName: Record<string, string> = { local: "This machine", lan: "Local network", private: "Private network", direct: "Direct", relay: "Relay (end-to-end encrypted)", offline: "Offline" };

export function Devices() {
  const w = useWorkspace();
  const [offer, setOffer] = useState<PairingOffer | null>(null);
  const [perm, setPerm] = useState("approve");
  const [err, setErr] = useState("");
  if (!w) return <Loading />;
  const nodes = w.devices.filter((d) => !d.perm);
  const paired = w.devices.filter((d) => d.perm);
  const manage = can(w, "full") && w.source !== "hub" && inShell && !isPhone();
  const manageNodes = can(w, "full") && inShell && w.source !== "mock" || (w.source === "mock" && inShell);
  const pair = async () => {
    setErr("");
    try { setOffer(await Shell.createPairingOffer(perm)); } catch (e) { setErr(errText(e)); }
  };
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    {isPhone() && <div class="ptitle">{tr("Devices")}</div>}
    <div class="page wide">
      {!isPhone() && <PageHead title={tr("Devices")} sub={<>Hub <b>{w.hub.name}</b> · {tr(routeName[w.hub.link] ?? w.hub.link)}{w.hub.encrypted ? " · " + tr("encrypted") : ""}</>} />}
      <div class="row" style={{ margin: "4px 0 8px" }}>
        <div class="label grow">{tr("Machines that run agents")}</div>
        {manageNodes && !isPhone() && <AddNode />}
      </div>
      <div class="qgrid" style={{ marginBottom: 22 }}>{nodes.map((d) => <NodeCard key={d.id} d={d} manage={manageNodes} />)}</div>

      <div class="row" style={{ margin: "4px 0 8px" }}>
        <div class="label grow">{tr("Paired phones and computers")}</div>
        {manage && <><Seg value={perm} onChange={setPerm} options={[["view", tr("View")], ["approve", tr("Approve")], ["full", tr("Full")]]} />
          <button class="btn sm primary" onClick={pair}><Icon name="qrcode" size={13} />{tr("Pair a device")}</button></>}
      </div>
      {err && <div class="err-item" style={{ marginBottom: 10 }}>{err}</div>}
      {offer && <div class="card pad row gap20" style={{ marginBottom: 12, alignItems: "flex-start" }}>
        <img src={offer.qr} width={168} height={168} style={{ imageRendering: "pixelated", borderRadius: 8, background: "#fff", padding: 6, border: "1px solid var(--border)" }} alt={tr("Pairing code")} />
        <div class="col grow">
          <h2>{tr("Scan with the Paddock app")}</h2>
          <div class="muted small">{tj("Me › Pair with a Hub, then point the camera here. The code works once, until {0}, and gives {1} permission.", new Date(offer.expires * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }), <b>{tr(permName[offer.perm] ?? offer.perm)}</b>)}</div>
          <div class="muted small">{offer.relay ? tr("Away from this network the phone goes through the relay; it sees only encrypted bytes.") : tr("No relay is set: the phone reaches this Hub on the same or a private network (set one in remote.json).")}</div>
          <div class="small">{tj("On another computer: {0}", <code class="mono" style={{ wordBreak: "break-all" }}>paddock join '{offer.url.slice(0, 48)}…'</code>)}</div>
          <div class="faint tiny">{tj("Keep {0} running so the device can complete pairing.", <code>paddock hub</code>)}</div>
          <div><button class="btn sm" onClick={() => setOffer(null)}>{tr("Done")}</button></div>
        </div>
      </div>}
      {paired.length === 0 ? <div class="card"><Empty title={tr("No paired devices")}>{tr("Pair a phone to approve from anywhere: it reaches this Hub on the local network, a private network or through the relay.")}</Empty></div>
        : <div class="card list">{paired.map((d) => <div key={d.id} class="item" style={{ minHeight: 48, opacity: d.revoked ? 0.55 : 1 }}>
          <Icon name={d.kind === "phone" ? "laptopcomputer.and.iphone" : "cpu"} size={16} />
          <div class="grow" style={{ minWidth: 0 }}>
            <div class="row"><b>{d.name}</b>{d.revoked ? <span class="chip">{tr("Revoked")}</span> : <span class={"status " + (d.online ? "running" : "done")}><span class="dot" />{d.online ? tr("Online") : tr("Offline")}</span>}</div>
            <div class="faint tiny">{d.os}{d.route ? " · " + tr("last via {0}", tr(routeName[d.route] ?? d.route)) : ""}{d.last_seen ? " · " + tr("seen {0}", agoText(d.last_seen)) : ""}</div>
          </div>
          {manage && !d.revoked ? <>
            <Dropdown size="sm" align="end" value={d.perm ?? ""} onChange={async (v) => {
              try { await Shell.setDevicePerm(d.id, v as string); workspace.refresh(); } catch (x) { alert(errText(x)); }
            }} options={Object.entries(permName).map(([k, v]) => ({ value: k, label: tr(v) }))} />
            <button class="btn sm danger" onClick={async () => {
              if (!confirm(tr("Revoke {0}? It is disconnected at once and cannot reconnect.", d.name))) return;
              try { await Shell.revokeDevice(d.id); workspace.refresh(); } catch (x) { alert(errText(x)); }
            }}>{tr("Revoke")}</button>
          </> : <span class="chip">{tr(permName[d.perm ?? ""] ?? d.perm ?? "")}</span>}
        </div>)}</div>}

      {inShell && <HubsSection />}
    </div>
  </div>;
}

const nodeStatus = (d: Device): [string, string] =>
  d.status === "connecting" ? ["waiting", "Connecting"] : d.online ? ["running", "Online"] : d.error ? ["error", "Offline"] : ["done", "Offline"];

function NodeCard({ d, manage }: { d: Device; manage: boolean }) {
  const w = useWorkspace()!;
  const [logs, setLogs] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const name = d.id.startsWith("node:") ? d.id.slice(5) : d.name;
  const isNode = d.id.startsWith("node:") && d.kind !== "hub";
  const [cls, label] = nodeStatus(d);
  const act = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    try { await fn(); workspace.refresh(); } catch (e) { alert(errText(e)); } finally { setBusy(false); }
  };
  const progs = (d.programs ?? []).map((id) => w.programs.find((p) => p.id === id) ?? { id, name: id, icon: id });
  return <div class="card pad col gap8">
    <div class="row">
      <Icon name={d.kind === "phone" ? "laptopcomputer.and.iphone" : "cpu"} size={18} />
      <div class="grow" style={{ minWidth: 0 }}>
        <div class="row"><b class="nowrap">{d.name}</b>{d.this && <span class="chip">{tr("This machine")}</span>}{d.outdated && <span class="chip gold" title={tr("Its agentd is older than the Hub's; reconnect to update it")}>{tr("Update on reconnect")}</span>}</div>
        <div class="faint tiny nowrap">{tr(kindName[d.kind] ?? d.kind)}{d.os ? " · " + d.os : ""}{d.address ? " · " + d.address : ""}</div>
      </div>
      <span class={"status " + cls}><span class="dot" />{tr(label)}</span>
    </div>
    {d.online ? <div class="win" style={{ marginTop: 0 }}><span class="muted">{tr("Load")}</span><Bar pct={Math.min(100, d.load * 100)} /><span class="tiny muted" style={{ textAlign: "right" }}>{tr(d.agents === 1 ? "{0} session" : "{0} sessions", d.agents)}</span></div>
      : <div class="faint small">{d.error ? d.error : d.last_seen ? tr("Last seen {0}", agoText(d.last_seen)) : tr("Not connected yet")}</div>}
    {progs.length > 0 && <div class="row gap4" style={{ flexWrap: "wrap" }}>{progs.map((p) => <span key={p.id} class="chip row gap4" title={p.name}><Logo icon={p.icon} name={p.name} size={11} />{p.name}</span>)}</div>}
    {d.agentd && <div class="faint tiny mono">agentd {d.agentd}</div>}
    {platform.terminal && !isPhone() && d.online && d.kind !== "phone" && can(w, "full") && <div class="row gap4">
      <button class="btn sm" onClick={() => Shell.openMachineShell(d.this ? "" : name, d.name).catch((e) => alert(errText(e)))}>
        <Icon name="terminal" size={13} />{tr("Terminal")}</button>
      <span class="faint tiny">{tr("A shell in its home folder")}</span></div>}
    {manage && isNode && <div class="row gap4">
      <button class="btn sm" disabled={busy} onClick={() => act(() => Paddock.reconnectNode(name))}>{tr("Reconnect")}</button>
      <button class="btn sm" disabled={busy} onClick={async () => { try { setLogs(logs === null ? await Paddock.nodeLogs(name) : null); } catch (e) { alert(errText(e)); } }}>{logs === null ? tr("Logs") : tr("Hide logs")}</button>
      <span class="spacer" />
      <button class="btn sm danger" disabled={busy} onClick={() => confirm(tr("Remove {0}? Its agentd is stopped; sessions on it end.", d.name)) && act(() => Paddock.removeNode(name))}>{tr("Remove")}</button>
    </div>}
    {logs !== null && <pre class="mono tiny" style={{ maxHeight: 220, overflow: "auto", margin: 0, padding: 8, background: "var(--bg2)", borderRadius: 6, whiteSpace: "pre-wrap" }}>{logs || tr("The log is empty.")}</pre>}
  </div>;
}

/** AddNode: an SSH host the Hub deploys agentd to, or an invite code for
 *  a machine that dials in (behind NAT). */
function AddNode() {
  const [open, setOpen] = useState<"" | "ssh" | "invite">("");
  const [host, setHost] = useState("");
  const [name, setName] = useState("");
  const [trust, setTrust] = useState<{ host: string; fingerprint: string } | null>(null);
  const [invite, setInvite] = useState<NodeInvite | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // /devices?add=ssh (the sidebar's 通过 SSH 添加机器) opens the form.
  const r = useRoute(), asked = r.query.get("add");
  useEffect(() => { if (asked === "ssh") setOpen("ssh"); else if (asked === "invite") makeInvite(); }, [asked]);
  const close = () => {
    setOpen(""); setHost(""); setName(""); setTrust(null); setInvite(null); setErr("");
    if (asked) navigate("/devices", true);
  };
  const add = async (fp = "") => {
    setBusy(true); setErr("");
    try {
      const r = await Paddock.addNode(host.trim(), name.trim(), fp);
      if (r?.fingerprint) setTrust({ host: r.host ?? host, fingerprint: r.fingerprint });
      else { close(); workspace.refresh(); }
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  const makeInvite = async () => {
    setOpen("invite"); setBusy(true); setErr("");
    try { setInvite(await Paddock.inviteNode(name.trim())); } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  return <>
    <button class="btn sm" onClick={() => setOpen("ssh")}><Icon name="plus" size={12} />{tr("Add SSH host")}</button>
    <button class="btn sm" onClick={makeInvite}><Icon name="link" size={12} />{tr("Invite code")}</button>
    {open === "ssh" && <Modal title={tr("Add an SSH host")} onClose={close}
      foot={<><span class="spacer" /><button class="btn" onClick={close}>{tr("Cancel")}</button>
        {trust ? <button class="btn primary" disabled={busy} onClick={() => add(trust.fingerprint)}>{busy && <span class="spin" />}{tr("Trust and add")}</button>
          : <button class="btn primary" disabled={!host.trim() || busy} onClick={() => add()}>{busy && <span class="spin" />}{tr("Add")}</button>}</>}>
      <div class="col gap12">
        <div class="muted small">{tr("The Hub connects with your SSH config and keys, copies agentd there and starts it. Agents on it reach the gateway through the same connection.")}</div>
        {!trust ? <>
          <div class="col gap4"><label class="label">{tr("Host")}</label><input class="input mono" autoFocus placeholder={tr("user@build-server or an ssh_config alias")} value={host} onInput={(e) => setHost((e.target as HTMLInputElement).value)} onKeyDown={(e) => e.key === "Enter" && host && add()} /></div>
          <div class="col gap4"><label class="label">{tr("Name (optional)")}</label><input class="input" placeholder="build-server" value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} /></div>
        </> : <div class="col gap8">
          <div class="small">{tj("{0} is not a known host. Check its key fingerprint before trusting it:", <b>{trust.host}</b>)}</div>
          <code class="mono small" style={{ wordBreak: "break-all", padding: 8, background: "var(--bg2)", borderRadius: 6 }}>{trust.fingerprint}</code>
          <div class="faint tiny">{tj("On the host: {0}", <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code>)}</div>
        </div>}
        {err && <div class="err-item">{err}</div>}
      </div>
    </Modal>}
    {open === "invite" && <Modal title={tr("Invite a machine")} onClose={close}
      foot={<><span class="spacer" />
        {invite && <button class="btn" onClick={() => navigator.clipboard?.writeText(`paddock node join ${invite.listen ? invite.listen + " " : ""}${invite.code}`)}>{tr("Copy")}</button>}
        <button class="btn primary" onClick={close}>{tr("Done")}</button></>}>
      <div class="col gap12">
        <div class="muted small">{tr("For a machine the Hub cannot reach (behind NAT): run this on it. The code works once.")}</div>
        {busy && <Loading />}
        {invite && <>
          <code class="mono small" style={{ wordBreak: "break-all", padding: 10, background: "var(--bg2)", borderRadius: 6 }}>paddock node join {invite.listen ? invite.listen + " " : ""}{invite.code}</code>
          <div class="faint tiny">{tr("Expires {0}", new Date(invite.expires).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }))}{invite.fingerprint ? <> · {tj("Hub key {0}", <span class="mono">{invite.fingerprint.slice(0, 24)}…</span>)}</> : null}</div>
        </>}
        {err && <div class="err-item">{err}</div>}
      </div>
    </Modal>}
  </>;
}

/** HubsSection: the Hubs this device paired with, and joining another. */
export function HubsSection() {
  const [hubs, setHubs] = useState<HubSummary[]>([]);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const load = () => Shell.hubs().then((h) => setHubs(h ?? [])).catch(() => {});
  useEffect(() => { load(); }, []);
  const join = async () => {
    setBusy(true); setErr("");
    try { await Shell.pairWith(code); setCode(""); load(); } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  return <section style={{ marginTop: 22 }}>
    <div class="label" style={{ margin: "4px 0 8px" }}>{tr("Hubs this device can reach")}</div>
    <div class="card list">
      {hubs.map((h) => <div key={h.id} class="item" style={{ minHeight: 46 }}>
        <Icon name="link" size={15} />
        <div class="grow"><b>{h.name}</b><div class="faint tiny">{tr(permName[h.perm] ?? h.perm)} · {tr("paired {0}", agoText(h.paired_at))}{h.route ? " · " + tr(routeName[h.route] ?? h.route) : ""}</div></div>
        {h.current ? <span class="chip">{tr("In use")}</span> : <button class="btn sm" onClick={() => Shell.useHub(h.id).then(load)}>{tr("Use")}</button>}
        <button class="btn sm ghost" onClick={() => confirm(tr("Forget {0}?", h.name)) && Shell.forgetHub(h.id).then(load)}>{tr("Forget")}</button>
      </div>)}
      <div class="item" style={{ minHeight: 52 }}>
        {isPhone() ? <button class="btn primary" onClick={() => Shell.scanPairingCode()}><Icon name="qrcode" size={14} />{tr("Scan a Hub's code")}</button>
          : <input class="input mono" placeholder={tr("paddock://pair?o=…  (from paddock pair on the Hub)")} value={code} onInput={(e) => setCode((e.target as HTMLInputElement).value)} />}
        {!isPhone() && <button class="btn" disabled={!code.startsWith("paddock://") || busy} onClick={join}>{busy ? <span class="spin" /> : null}{tr("Join")}</button>}
      </div>
    </div>
    {err && <div class="err-item" style={{ marginTop: 8 }}>{err}</div>}
  </section>;
}

const libKind: Record<string, string> = { instructions: "Instructions", mcp: "MCP servers", skill: "Skills", subagent: "Sub-agents" };

export function Library() {
  const w = useWorkspace();
  if (!w) return <Loading />;
  const icon = (id: string) => w.programs.find((p) => p.id === id);
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page wide">
      <PageHead title={tr("Library")} sub={tr("Instructions, MCP servers, skills and sub-agents, written once and installed into every agent's own format.")}>{can(w, "full") && <LibImport />}</PageHead>
      {w.library.length === 0 && <Empty title={tr("The library is empty")}>{tj("Add items with {0}.", <code>paddock library add</code>)}</Empty>}
      {Object.entries(libKind).map(([k, label]) => {
        const items = w.library.filter((l) => l.kind === k);
        if (!items.length) return null;
        return <section key={k} style={{ marginBottom: 18 }}>
          <div class="label" style={{ margin: "4px 0 8px" }}>{tr(label)}</div>
          <div class="card list">{items.map((l) => <div key={l.id} class="item" style={{ minHeight: 50 }}>
            <div class="grow" style={{ minWidth: 0 }}><b>{l.name}</b><div class="faint small nowrap">{l.description}</div></div>
            <span class="row gap4">{l.targets.map((id) => <Logo key={id} icon={icon(id)?.icon} name={icon(id)?.name ?? id} size={15} />)}</span>
            <span class="faint tiny" style={{ width: 54, textAlign: "right" }}>{agoText(l.updated)}</span>
          </div>)}</div>
        </section>;
      })}
    </div>
  </div>;
}
