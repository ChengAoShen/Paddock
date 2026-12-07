// Routing & groups (CONCEPTS §5.8): model groups across accounts and the
// gateway's recent routing decisions.

import { useWorkspace, clock, nativeChrome } from "../lib";
import { Logo, PageHead, Empty } from "../ui";
import { Loading } from "./board";
import { t } from "../i18n";
import { VList } from "../vlist";

const routeRow = 36;

// English names; shown through t().
const strategyName: Record<string, string> = { smart: "Smart", pace: "Pace quotas", failover: "Failover", "round-robin": "Round robin", cheapest: "Cheapest first" };

export function Routing() {
  const w = useWorkspace();
  if (!w) return <Loading />;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page wide">
      <PageHead title={t("Routing & groups")} sub={t("A group is a model name agents can use (group/coding); the gateway picks an account for every request.")} />
      <div class="label" style={{ margin: "4px 0 8px" }}>{t("Groups")}</div>
      {w.groups.length === 0 ? <Empty title={t("No groups")}>{t("Define groups in gateway.json; agents then ask for group/<name>.")}</Empty>
        : <div class="qgrid" style={{ marginBottom: 22 }}>{w.groups.map((g) => <div key={g.id} class="card pad">
          <div class="row"><b class="mono grow">group/{g.id}</b><span class="chip">{t(strategyName[g.strategy] ?? g.strategy)}</span></div>
          <div class="col gap4" style={{ marginTop: 10 }}>{g.models.map((m, i) => <div key={m} class="row small">
            <span class="faint tiny" style={{ width: 14 }}>{i + 1}</span><span class="mono nowrap">{m}</span></div>)}</div>
        </div>)}</div>}
      <div class="label" style={{ margin: "4px 0 8px" }}>{t("Recent requests")}</div>
      {w.route_log.length === 0 ? <Empty title={t("No routing log")}>{t("The gateway does not publish its routing log yet.")}</Empty>
        : <div class="card" style={{ overflow: "auto" }}><table class="t">
          <thead><tr><th>{t("Time")}</th><th>{t("Model")}</th><th>{t("Account")}</th><th>{t("Why")}</th><th>{t("Status")}</th><th style={{ textAlign: "right" }}>{t("Latency")}</th></tr></thead>
          <VList as="tbody" items={w.route_log} rowHeight={routeRow} getKey={(r, i) => r.time + i} render={(r) => <tr style={{ height: routeRow }}>
            <td class="muted">{clock(r.time)}</td>
            <td class="mono">{r.model}</td>
            <td><span class="row gap4"><Logo icon={r.icon} name={r.account} size={14} />{r.account}</span></td>
            <td class="muted">{r.reason}</td>
            <td>{r.status < 300 ? <span class="status done"><span class="dot" style={{ background: "var(--green)" }} />{r.status}</span> : <span class="status error"><span class="dot" />{r.status}</span>}</td>
            <td class="muted" style={{ textAlign: "right" }}>{(r.latency_ms / 1000).toFixed(2)}s</td>
          </tr>} />
        </table></div>}
    </div>
  </div>;
}
