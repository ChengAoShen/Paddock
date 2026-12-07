// Phone tabs (CONCEPTS §5.13): approvals (swipe to answer), sessions,
// and me (Hub, pairing, settings). Board and quotas reuse the desktop
// pages in their phone layout.

import { useEffect, useRef, useState } from "preact/hooks";
import { events, type Approval, type Workspace } from "../mygo";
import { useWorkspace, navigate, ago, statusOrder, inShell, can } from "../lib";
import { Logo, Status, Icon, Empty, Diff } from "../ui";
import { Loading, answer } from "./board";
import { HubsSection } from "./resources";
import { SettingsPage } from "./settings";

export function Approvals() {
  const w = useWorkspace();
  if (!w) return <Loading />;
  const may = can(w, "approve");
  return <div class="scroll">
    <div class="ptitle">Approvals</div>
    <div class="psub">{w.approvals.length ? `${w.approvals.length} waiting · swipe right to allow, left to deny` : "Nothing waiting"}</div>
    <div class="page col gap12">
      {!may && <div class="notice">This device can view only. Ask the Hub's owner for approve permission (Devices).</div>}
      {w.approvals.length === 0 && <Empty title="All clear">Agents ask here before commands, edits outside their worktree, or network access. You get a notification.</Empty>}
      {w.approvals.map((p) => <Swipe key={p.id} p={p} w={w} may={may} />)}
    </div>
  </div>;
}

function Swipe({ p, w, may }: { p: Approval; w: Workspace; may: boolean }) {
  const [dx, setDx] = useState(0);
  const start = useRef<number | null>(null);
  const a = w.agents.find((x) => x.id === p.session_id);
  const t = w.tasks.find((x) => x.id === (p.task_id ?? a?.task_id));
  const end = () => {
    if (dx > 110) answer(p.id, "allow_once");
    else if (dx < -110) answer(p.id, "reject_once");
    start.current = null; setDx(0);
  };
  return <div class="swipe">
    {dx !== 0 && <div class={"under " + (dx > 0 ? "allow" : "deny")}>{dx > 0 ? "Allow" : "Deny"}</div>}
    <div class="card" style={{ transform: `translateX(${dx}px)`, transition: start.current === null ? "transform .2s" : "none", padding: 14, borderRadius: 14 }}
      onTouchStart={(e) => { if (may) start.current = e.touches[0].clientX; }}
      onTouchMove={(e) => { if (start.current !== null) setDx(e.touches[0].clientX - start.current); }}
      onTouchEnd={end}>
      <div class="row"><Logo icon={p.icon} name={p.agent} size={20} /><b class="grow">{p.agent}</b><span class="faint small">{ago(p.created)}</span></div>
      <div style={{ marginTop: 8, fontSize: 15, fontWeight: 600 }}>{p.title}</div>
      {t && <div class="faint small" style={{ marginTop: 2 }}>{t.title}</div>}
      {p.command && <pre class="mono" style={{ margin: "10px 0 0", padding: "8px 10px", background: "var(--code-bg)", borderRadius: 8, whiteSpace: "pre-wrap", wordBreak: "break-all" }}>{p.command}</pre>}
      {p.diff && <div style={{ marginTop: 10 }}><Diff text={p.diff} max={10} /></div>}
      {may && <div class="row" style={{ marginTop: 12, gap: 8 }}>
        <button class="btn lg" style={{ flex: 1 }} onClick={() => answer(p.id, "reject_once")}>Deny</button>
        {p.options.some((o) => o.kind === "allow_always") && <button class="btn lg" style={{ flex: 1 }} onClick={() => answer(p.id, "allow_always")}>Always</button>}
        <button class="btn lg primary" style={{ flex: 1 }} onClick={() => answer(p.id, "allow_once")}>Allow</button>
      </div>}
    </div>
  </div>;
}

export function Sessions() {
  const w = useWorkspace();
  if (!w) return <Loading />;
  const agents = w.agents.filter((a) => a.role !== "subagent")
    .sort((a, b) => (statusOrder[a.status] ?? 9) - (statusOrder[b.status] ?? 9) || b.updated.localeCompare(a.updated));
  const groups: [string, typeof agents][] = [
    ["Needs you", agents.filter((a) => a.status === "waiting" || a.status === "error")],
    ["Working", agents.filter((a) => a.status === "running" || a.status === "starting")],
    ["Earlier", agents.filter((a) => !["waiting", "error", "running", "starting"].includes(a.status))],
  ];
  return <div class="scroll">
    <div class="ptitle">Sessions</div>
    <div class="page">
      {groups.map(([label, list]) => list.length > 0 && <div key={label}>
        <div class="ghead">{label}</div>
        <div class="group">{list.map((a) => {
          const t = w.tasks.find((x) => x.id === a.task_id);
          return <div key={a.id} class="item" onClick={() => navigate("/session/" + a.id)}>
            <Logo icon={a.icon} name={a.program_name} size={26} />
            <div class="grow" style={{ minWidth: 0 }}>
              <div class="row"><b class="nowrap grow">{a.name}</b><span class="faint tiny">{ago(a.updated)}</span></div>
              <div class="muted small nowrap">{t?.title}</div>
              <div class="row" style={{ marginTop: 2 }}><Status status={a.status} /><span class="faint tiny nowrap">{a.activity}</span></div>
            </div>
            <Icon name="chevron.right" size={14} class="faint" />
          </div>;
        })}</div>
      </div>)}
      {agents.length === 0 && <Empty title="No sessions">Start a task on your computer; its agents show here.</Empty>}
    </div>
  </div>;
}

export function Me() {
  const w = useWorkspace();
  const [paired, setPaired] = useState("");
  useEffect(() => (inShell ? events.paired.on((r) => setPaired(r.error ? "Pairing failed: " + r.error : `Paired with ${r.hub?.name}.`)) : undefined), []);
  return <div class="scroll">
    <div class="ptitle">Me</div>
    <div class="page">
      {w && <div class="group"><div class="item">
        <Icon name="link" size={22} />
        <div class="grow"><b>{w.hub.name}</b>
          <div class="muted small">{w.source === "mock" ? "Sample workspace" : `${w.hub.link}${w.hub.encrypted ? " · end-to-end encrypted" : ""} · ${w.hub.perm}`}</div></div>
        <span class={"status " + (w.hub.online ? "running" : "done")}><span class="dot" />{w.hub.online ? "Connected" : "Offline"}</span>
      </div>
      <div class="item" onClick={() => navigate("/devices")}><Icon name="laptopcomputer.and.iphone" size={18} /><span class="grow">Devices</span><Icon name="chevron.right" size={14} /></div>
      <div class="item" onClick={() => navigate("/deliverables")}><Icon name="photo.on.rectangle" size={18} /><span class="grow">Deliverables</span><span class="faint">{w.deliverables.length}</span><Icon name="chevron.right" size={14} /></div>
      </div>}
      {paired && <div class="notice" style={{ marginTop: 12 }}>{paired}</div>}
      {inShell && <HubsSection />}
      <SettingsPage embedded />
    </div>
  </div>;
}
