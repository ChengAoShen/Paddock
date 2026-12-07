// Routing & groups (CONCEPTS §5.8): model groups across accounts and the
// gateway's recent routing decisions.

import { useWorkspace, clock, nativeChrome } from "../lib";
import { Logo, PageHead, Empty } from "../ui";
import { Loading } from "./board";

const strategyName: Record<string, string> = { smart: "Smart", pace: "Pace quotas", failover: "Failover", "round-robin": "Round robin", cheapest: "Cheapest first" };

export function Routing() {
  const w = useWorkspace();
  if (!w) return <Loading />;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page wide">
      <PageHead title="Routing & groups" sub="A group is a model name agents can use (group/coding); the gateway picks an account for every request." />
      <div class="label" style={{ margin: "4px 0 8px" }}>Groups</div>
      {w.groups.length === 0 ? <Empty title="No groups">Define groups in gateway.json; agents then ask for group/&lt;name&gt;.</Empty>
        : <div class="qgrid" style={{ marginBottom: 22 }}>{w.groups.map((g) => <div key={g.id} class="card pad">
          <div class="row"><b class="mono grow">group/{g.id}</b><span class="chip">{strategyName[g.strategy] ?? g.strategy}</span></div>
          <div class="col gap4" style={{ marginTop: 10 }}>{g.models.map((m, i) => <div key={m} class="row small">
            <span class="faint tiny" style={{ width: 14 }}>{i + 1}</span><span class="mono nowrap">{m}</span></div>)}</div>
        </div>)}</div>}
      <div class="label" style={{ margin: "4px 0 8px" }}>Recent requests</div>
      {w.route_log.length === 0 ? <Empty title="No routing log">The gateway does not publish its routing log yet.</Empty>
        : <div class="card" style={{ overflow: "auto" }}><table class="t">
          <thead><tr><th>Time</th><th>Model</th><th>Account</th><th>Why</th><th>Status</th><th style={{ textAlign: "right" }}>Latency</th></tr></thead>
          <tbody>{w.route_log.map((r, i) => <tr key={i}>
            <td class="muted">{clock(r.time)}</td>
            <td class="mono">{r.model}</td>
            <td><span class="row gap4"><Logo icon={r.icon} name={r.account} size={14} />{r.account}</span></td>
            <td class="muted">{r.reason}</td>
            <td>{r.status < 300 ? <span class="status done"><span class="dot" style={{ background: "var(--green)" }} />{r.status}</span> : <span class="status error"><span class="dot" />{r.status}</span>}</td>
            <td class="muted" style={{ textAlign: "right" }}>{(r.latency_ms / 1000).toFixed(2)}s</td>
          </tr>)}</tbody>
        </table></div>}
    </div>
  </div>;
}
