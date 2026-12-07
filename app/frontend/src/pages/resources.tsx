// Agent programs, devices and the library (CONCEPTS §5.9–5.11).

import { useEffect, useState } from "preact/hooks";
import { Paddock, Shell, type AgentDefault, type Device, type HubSummary, type PairingOffer, type NodeInvite } from "../mygo";
import { useWorkspace, ago, nativeChrome, isPhone, inShell, errText, can, workspace } from "../lib";
import { Logo, Icon, PageHead, Empty, Bar, Seg, Toggle, ModelPicker, agentModes, agentEfforts } from "../ui";
import { Loading } from "./board";

export function Agents() {
  const w = useWorkspace();
  const [open, setOpen] = useState("");
  if (!w) return <Loading />;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page wide">
      <PageHead title="Agent programs" sub="Coding agents on each device, how Paddock talks to them (ACP), and what each starts with. Every agent goes through the gateway unless set to direct." />
      {w.programs.length === 0 ? <Empty title="No agent programs found">agentd lists the agents it can start; install one with its command.</Empty>
        : <div class="card list">{w.programs.map((p) => {
          const d = w.defaults?.[p.id] ?? {};
          const isOpen = open === p.id;
          return <div key={p.id + p.device} style={{ borderTop: "1px solid var(--border)" }}>
            <div class="row" style={{ minHeight: 46, padding: "0 12px" }}>
              <Logo icon={p.icon} name={p.name} size={20} />
              <div style={{ width: 170 }}><b>{p.name}</b><div class="faint tiny">{p.device} · {p.acp === "adapter" ? "ACP adapter" : "native ACP"}</div></div>
              <div style={{ width: 170 }}>{p.installed ? <span class="row gap4"><span class="mono small">{p.version ?? "—"}</span>{p.latest && p.version && p.latest !== p.version && <span class="chip gold">{p.latest} available</span>}</span> : <span class="faint small">Not installed</span>}</div>
              <div class="grow row gap4" style={{ minWidth: 0 }}>
                {p.installed && <>
                  {d.model ? (d.model.startsWith("group/") ? <Icon name="arrow.triangle.branch" size={13} /> : <Logo icon={w.models?.find((m) => m.id === d.model)?.icon} size={13} />) : null}
                  <span class="mono small nowrap">{d.model || <span class="faint">agent's own model</span>}</span>
                  {d.mode && <span class="chip">{(agentModes[p.id] ?? []).find(([v]) => v === d.mode)?.[1] ?? d.mode}</span>}
                  {d.effort && <span class="chip">effort {d.effort}</span>}
                </>}
              </div>
              <div style={{ width: 130 }}>{!p.installed ? null : p.wiring === "direct" || d.direct ? <span class="muted small">Direct to vendor</span> : <span class="chip">Through gateway</span>}</div>
              {p.installed ? <button class="btn sm" disabled={!can(w, "full")} onClick={() => setOpen(isOpen ? "" : p.id)}>{isOpen ? "Done" : "Defaults"}</button>
                : p.install && <code class="mono faint small" title="Install command">{p.install}</code>}
            </div>
            {isOpen && <DefaultsEditor id={p.id} />}
          </div>;
        })}</div>}
    </div>
  </div>;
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
    <div class="col gap4"><label class="label">Default model</label><ModelPicker value={cur.model ?? ""} models={w.models ?? []} onChange={(v) => save({ model: v })} width={240} /></div>
    {modes && <div class="col gap4"><label class="label">Mode</label>
      <select class="input" style={{ width: 150 }} value={cur.mode ?? ""} onChange={(e) => save({ mode: (e.target as HTMLSelectElement).value })}>
        <option value="">Agent's default</option>{modes.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select></div>}
    {efforts && <div class="col gap4"><label class="label">Reasoning effort</label>
      <select class="input" style={{ width: 130 }} value={cur.effort ?? ""} onChange={(e) => save({ effort: (e.target as HTMLSelectElement).value })}>
        <option value="">Default</option>{efforts.map((v) => <option key={v}>{v}</option>)}
      </select></div>}
    <div class="col gap4"><label class="label">Device</label>
      <select class="input" style={{ width: 160 }} value={cur.device ?? ""} onChange={(e) => save({ device: (e.target as HTMLSelectElement).value })}>
        <option value="">The Hub</option>{devices.map((d) => <option key={d.id} value={d.name}>{d.name}</option>)}
      </select></div>
    {id === "claude" && <div class="col gap4"><label class="label">Direct to Anthropic</label>
      <div class="row" style={{ height: 30 }}><Toggle on={!!cur.direct} onChange={(v) => save({ direct: v })} /><span class="faint tiny">Skips the gateway: no routing, no quota pooling</span></div></div>}
    {err && <div class="err-item">{err}</div>}
  </div>;
}

const kindName: Record<string, string> = { hub: "Hub", ssh: "SSH node", node: "Node", phone: "Phone", desktop: "Computer" };
const permName: Record<string, string> = { view: "View only", approve: "Approve", full: "Full" };
const routeName: Record<string, string> = { local: "This machine", lan: "Local network", private: "Private network", direct: "Direct", relay: "Relay (end-to-end encrypted)", offline: "Offline" };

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
    {isPhone() && <div class="ptitle">Devices</div>}
    <div class="page wide">
      {!isPhone() && <PageHead title="Devices" sub={<>Hub <b>{w.hub.name}</b> · {routeName[w.hub.link] ?? w.hub.link}{w.hub.encrypted ? " · encrypted" : ""}</>} />}
      <div class="row" style={{ margin: "4px 0 8px" }}>
        <div class="label grow">Machines that run agents</div>
        {manageNodes && !isPhone() && <AddNode />}
      </div>
      <div class="qgrid" style={{ marginBottom: 22 }}>{nodes.map((d) => <NodeCard key={d.id} d={d} manage={manageNodes} />)}</div>

      <div class="row" style={{ margin: "4px 0 8px" }}>
        <div class="label grow">Paired phones and computers</div>
        {manage && <><Seg value={perm} onChange={setPerm} options={[["view", "View"], ["approve", "Approve"], ["full", "Full"]]} />
          <button class="btn sm primary" onClick={pair}><Icon name="qrcode" size={13} />Pair a device</button></>}
      </div>
      {err && <div class="err-item" style={{ marginBottom: 10 }}>{err}</div>}
      {offer && <div class="card pad row gap20" style={{ marginBottom: 12, alignItems: "flex-start" }}>
        <img src={offer.qr} width={168} height={168} style={{ imageRendering: "pixelated", borderRadius: 8, background: "#fff", padding: 6, border: "1px solid var(--border)" }} alt="Pairing code" />
        <div class="col grow">
          <h2>Scan with the Paddock app</h2>
          <div class="muted small">Me › Pair with a Hub, then point the camera here. The code works once, until {new Date(offer.expires * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}, and gives <b>{permName[offer.perm]}</b> permission.</div>
          <div class="muted small">{offer.relay ? "Away from this network the phone goes through the relay; it sees only encrypted bytes." : "No relay is set: the phone reaches this Hub on the same or a private network (set one in remote.json)."}</div>
          <div class="small">On another computer: <code class="mono" style={{ wordBreak: "break-all" }}>paddock join '{offer.url.slice(0, 48)}…'</code></div>
          <div class="faint tiny">Keep <code>paddock hub</code> running so the device can complete pairing.</div>
          <div><button class="btn sm" onClick={() => setOffer(null)}>Done</button></div>
        </div>
      </div>}
      {paired.length === 0 ? <div class="card"><Empty title="No paired devices">Pair a phone to approve from anywhere: it reaches this Hub on the local network, a private network or through the relay.</Empty></div>
        : <div class="card list">{paired.map((d) => <div key={d.id} class="item" style={{ minHeight: 48, opacity: d.revoked ? 0.55 : 1 }}>
          <Icon name={d.kind === "phone" ? "laptopcomputer.and.iphone" : "cpu"} size={16} />
          <div class="grow" style={{ minWidth: 0 }}>
            <div class="row"><b>{d.name}</b>{d.revoked ? <span class="chip">Revoked</span> : <span class={"status " + (d.online ? "running" : "done")}><span class="dot" />{d.online ? "Online" : "Offline"}</span>}</div>
            <div class="faint tiny">{d.os}{d.route ? " · last via " + (routeName[d.route] ?? d.route) : ""}{d.last_seen ? " · seen " + ago(d.last_seen) + " ago" : ""}</div>
          </div>
          {manage && !d.revoked ? <>
            <select class="input" style={{ width: 120, height: 26 }} value={d.perm} onChange={async (e) => {
              try { await Shell.setDevicePerm(d.id, (e.target as HTMLSelectElement).value); workspace.refresh(); } catch (x) { alert(errText(x)); }
            }}>{Object.entries(permName).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
            <button class="btn sm danger" onClick={async () => {
              if (!confirm(`Revoke ${d.name}? It is disconnected at once and cannot reconnect.`)) return;
              try { await Shell.revokeDevice(d.id); workspace.refresh(); } catch (x) { alert(errText(x)); }
            }}>Revoke</button>
          </> : <span class="chip">{permName[d.perm ?? ""] ?? d.perm}</span>}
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
        <div class="row"><b class="nowrap">{d.name}</b>{d.this && <span class="chip">This machine</span>}{d.outdated && <span class="chip gold" title="Its agentd is older than the Hub's; reconnect to update it">Update on reconnect</span>}</div>
        <div class="faint tiny nowrap">{kindName[d.kind] ?? d.kind}{d.os ? " · " + d.os : ""}{d.address ? " · " + d.address : ""}</div>
      </div>
      <span class={"status " + cls}><span class="dot" />{label}</span>
    </div>
    {d.online ? <div class="win" style={{ marginTop: 0 }}><span class="muted">Load</span><Bar pct={Math.min(100, d.load * 100)} /><span class="tiny muted" style={{ textAlign: "right" }}>{d.agents} session{d.agents === 1 ? "" : "s"}</span></div>
      : <div class="faint small">{d.error ? d.error : d.last_seen ? "Last seen " + ago(d.last_seen) + " ago" : "Not connected yet"}</div>}
    {progs.length > 0 && <div class="row gap4" style={{ flexWrap: "wrap" }}>{progs.map((p) => <span key={p.id} class="chip row gap4" title={p.name}><Logo icon={p.icon} name={p.name} size={11} />{p.name}</span>)}</div>}
    {d.agentd && <div class="faint tiny mono">agentd {d.agentd}</div>}
    {manage && isNode && <div class="row gap4">
      <button class="btn sm" disabled={busy} onClick={() => act(() => Paddock.reconnectNode(name))}>Reconnect</button>
      <button class="btn sm" disabled={busy} onClick={async () => { try { setLogs(logs === null ? await Paddock.nodeLogs(name) : null); } catch (e) { alert(errText(e)); } }}>{logs === null ? "Logs" : "Hide logs"}</button>
      <span class="spacer" />
      <button class="btn sm danger" disabled={busy} onClick={() => confirm(`Remove ${d.name}? Its agentd is stopped; sessions on it end.`) && act(() => Paddock.removeNode(name))}>Remove</button>
    </div>}
    {logs !== null && <pre class="mono tiny" style={{ maxHeight: 220, overflow: "auto", margin: 0, padding: 8, background: "var(--bg2)", borderRadius: 6, whiteSpace: "pre-wrap" }}>{logs || "The log is empty."}</pre>}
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
  const close = () => { setOpen(""); setHost(""); setName(""); setTrust(null); setInvite(null); setErr(""); };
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
    <button class="btn sm" onClick={() => setOpen("ssh")}><Icon name="plus" size={12} />Add SSH host</button>
    <button class="btn sm" onClick={makeInvite}><Icon name="link" size={12} />Invite code</button>
    {open && <div class="modal-bg" onClick={close}><div class="card pad col gap12 modal" style={{ width: 460 }} onClick={(e) => e.stopPropagation()}>
      {open === "ssh" ? <>
        <h2>Add an SSH host</h2>
        <div class="muted small">The Hub connects with your SSH config and keys, copies agentd there and starts it. Agents on it reach the gateway through the same connection.</div>
        {!trust ? <>
          <div class="col gap4"><label class="label">Host</label><input class="input mono" autoFocus placeholder="user@build-server or an ssh_config alias" value={host} onInput={(e) => setHost((e.target as HTMLInputElement).value)} onKeyDown={(e) => e.key === "Enter" && host && add()} /></div>
          <div class="col gap4"><label class="label">Name (optional)</label><input class="input" placeholder="build-server" value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} /></div>
        </> : <div class="col gap8">
          <div class="small"><b>{trust.host}</b> is not a known host. Check its key fingerprint before trusting it:</div>
          <code class="mono small" style={{ wordBreak: "break-all", padding: 8, background: "var(--bg2)", borderRadius: 6 }}>{trust.fingerprint}</code>
          <div class="faint tiny">On the host: <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code></div>
        </div>}
        {err && <div class="err-item">{err}</div>}
        <div class="row gap8"><span class="spacer" /><button class="btn" onClick={close}>Cancel</button>
          {trust ? <button class="btn primary" disabled={busy} onClick={() => add(trust.fingerprint)}>{busy && <span class="spin" />}Trust and add</button>
            : <button class="btn primary" disabled={!host.trim() || busy} onClick={() => add()}>{busy && <span class="spin" />}Add</button>}</div>
      </> : <>
        <h2>Invite a machine</h2>
        <div class="muted small">For a machine the Hub cannot reach (behind NAT): run this on it. The code works once.</div>
        {busy && <Loading />}
        {invite && <>
          <code class="mono small" style={{ wordBreak: "break-all", padding: 10, background: "var(--bg2)", borderRadius: 6 }}>paddock node join {invite.listen ? invite.listen + " " : ""}{invite.code}</code>
          <div class="faint tiny">Expires {new Date(invite.expires).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}{invite.fingerprint ? <> · Hub key <span class="mono">{invite.fingerprint.slice(0, 24)}…</span></> : null}</div>
        </>}
        {err && <div class="err-item">{err}</div>}
        <div class="row gap8"><span class="spacer" />
          {invite && <button class="btn" onClick={() => navigator.clipboard?.writeText(`paddock node join ${invite.listen ? invite.listen + " " : ""}${invite.code}`)}>Copy</button>}
          <button class="btn primary" onClick={close}>Done</button></div>
      </>}
    </div></div>}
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
    <div class="label" style={{ margin: "4px 0 8px" }}>Hubs this device can reach</div>
    <div class="card list">
      {hubs.map((h) => <div key={h.id} class="item" style={{ minHeight: 46 }}>
        <Icon name="link" size={15} />
        <div class="grow"><b>{h.name}</b><div class="faint tiny">{permName[h.perm]} · paired {ago(h.paired_at)} ago{h.route ? " · " + (routeName[h.route] ?? h.route) : ""}</div></div>
        {h.current ? <span class="chip">In use</span> : <button class="btn sm" onClick={() => Shell.useHub(h.id).then(load)}>Use</button>}
        <button class="btn sm ghost" onClick={() => confirm(`Forget ${h.name}?`) && Shell.forgetHub(h.id).then(load)}>Forget</button>
      </div>)}
      <div class="item" style={{ minHeight: 52 }}>
        {isPhone() ? <button class="btn primary" onClick={() => Shell.scanPairingCode()}><Icon name="qrcode" size={14} />Scan a Hub's code</button>
          : <input class="input mono" placeholder="paddock://pair?o=…  (from paddock pair on the Hub)" value={code} onInput={(e) => setCode((e.target as HTMLInputElement).value)} />}
        {!isPhone() && <button class="btn" disabled={!code.startsWith("paddock://") || busy} onClick={join}>{busy ? <span class="spin" /> : null}Join</button>}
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
      <PageHead title="Library" sub="Instructions, MCP servers, skills and sub-agents, written once and installed into every agent's own format." />
      {w.library.length === 0 && <Empty title="The library is empty">Add items with <code>paddock library add</code>.</Empty>}
      {Object.entries(libKind).map(([k, label]) => {
        const items = w.library.filter((l) => l.kind === k);
        if (!items.length) return null;
        return <section key={k} style={{ marginBottom: 18 }}>
          <div class="label" style={{ margin: "4px 0 8px" }}>{label}</div>
          <div class="card list">{items.map((l) => <div key={l.id} class="item" style={{ minHeight: 50 }}>
            <div class="grow" style={{ minWidth: 0 }}><b>{l.name}</b><div class="faint small nowrap">{l.description}</div></div>
            <span class="row gap4">{l.targets.map((t) => <Logo key={t} icon={icon(t)?.icon} name={icon(t)?.name ?? t} size={15} />)}</span>
            <span class="faint tiny" style={{ width: 54, textAlign: "right" }}>{ago(l.updated)} ago</span>
          </div>)}</div>
        </section>;
      })}
    </div>
  </div>;
}
