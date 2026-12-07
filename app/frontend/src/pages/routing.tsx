// Routing & groups (CONCEPTS §5.8): model groups across accounts and the
// gateway's recent routing decisions.

import { useState } from "preact/hooks";
import { useWorkspace, clock, nativeChrome, workspace } from "../lib";
import { Paddock, type Group, type ModelInfo, type Tiers } from "../mygo";
import { Logo, PageHead, Empty, Seg, ModelPicker, Icon } from "../ui";
import { Loading } from "./board";
import { t } from "../i18n";
import { VList } from "../vlist";

const routeRow = 36;

// English names; shown through t().
const strategyName: Record<string, string> = { smart: "Smart", pace: "Pace quotas", failover: "Failover", "round-robin": "Round robin", cheapest: "Cheapest first" };

// Difficulty tiers (按难度路由), in order; English names shown through t().
const tiers: [keyof Tiers & ("light" | "standard" | "heavy"), string][] = [["light", "Light tier"], ["standard", "Standard tier"], ["heavy", "Heavy tier"]];
const tierName: Record<string, string> = Object.fromEntries(tiers);

/** TierEditor sets where a difficulty-routed group sends each tier. */
function TierEditor({ id: id0, cur, models, onDone }: { id: string; cur?: Tiers; models: ModelInfo[]; onDone: () => void }) {
  const [id, setID] = useState(id0);
  const [v, setV] = useState<Tiers>({ ...cur });
  const [err, setErr] = useState("");
  const save = (next: Tiers | null) => Paddock.setTiers(id.trim(), next).then(() => { workspace.refresh(); onDone(); }, (e) => setErr(String(e?.message ?? e)));
  return <div class="col gap8" style={{ marginTop: 10 }}>
    {!id0 && <input class="input mono" placeholder="auto" value={id} onInput={(e) => setID((e.target as HTMLInputElement).value)} />}
    {tiers.map(([k, name]) => <div key={k} class="row gap8 small"><span style={{ width: 64 }}>{t(name)}</span>
      <ModelPicker value={v[k] ?? ""} models={models.filter((m) => m.id !== "group/" + id)} none={t("Fall back")} onChange={(x) => setV({ ...v, [k]: x })} /></div>)}
    {err && <span class="small" style={{ color: "var(--red)" }}>{err}</span>}
    <div class="row gap8">
      <button class="btn sm primary" disabled={!id.trim() || !(v.light || v.standard || v.heavy)} onClick={() => save(v)}>{t("Save")}</button>
      {cur && <button class="btn sm" onClick={() => save(null)}>{t("Turn off")}</button>}
      <button class="btn sm" onClick={onDone}>{t("Cancel")}</button>
    </div>
  </div>;
}

function GroupCard({ g, models }: { g: Group; models: ModelInfo[] }) {
  const [edit, setEdit] = useState(false);
  return <div class="card pad">
    <div class="row gap8"><b class="mono grow">group/{g.id}</b>
      <span class="chip">{g.tiers ? t("By difficulty") : t(strategyName[g.strategy] ?? g.strategy)}</span>
      {!edit && <button class="btn sm ghost" title={t("Route by difficulty")} onClick={() => setEdit(true)}><Icon name="wrench" size={12} /></button>}</div>
    {edit ? <TierEditor id={g.id} cur={g.tiers} models={models} onDone={() => setEdit(false)} /> : <>
      {g.tiers && <div class="col gap4" style={{ marginTop: 10 }}>{tiers.map(([k, name]) => <div key={k} class="row small">
        <span class="faint tiny" style={{ width: 56 }}>{t(name)}</span><span class="mono nowrap">{g.tiers![k] || "—"}</span></div>)}</div>}
      <div class="col gap4" style={{ marginTop: 10 }}>{g.models.map((m, i) => <div key={m} class="row small">
        <span class="faint tiny" style={{ width: 14 }}>{i + 1}</span><span class="mono nowrap">{m}</span></div>)}</div>
    </>}
  </div>;
}

export function Routing() {
  const w = useWorkspace();
  const [adding, setAdding] = useState(false);
  if (!w) return <Loading />;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page wide">
      <PageHead title={t("Routing & groups")} sub={t("A group is a model name agents can use (group/coding); the gateway picks an account for every request.")} />
      <div class="card pad row wrap gap16" style={{ marginBottom: 22, alignItems: "center" }}>
        <div class="grow col gap4" style={{ minWidth: 240 }}><b>{t("Switch accounts automatically")}</b>
          <span class="faint small">{t("When an account fails, the gateway can move the request to the next account or model; every switch shows in the conversation and the log below.")}</span></div>
        <Seg value={w.failover || "on"} onChange={(v) => Paddock.setFailover(v as string).then(() => workspace.refresh()).catch(() => {})}
          options={[["on", t("On")], ["quota", t("Only when out of quota")], ["off", t("Off")]]} />
      </div>
      <div class="row" style={{ margin: "4px 0 8px" }}><div class="label grow">{t("Groups")}</div>
        {!adding && <button class="btn sm" onClick={() => setAdding(true)}><Icon name="plus" size={12} />{t("Difficulty group")}</button>}</div>
      {adding && <div class="card pad" style={{ marginBottom: 12 }}><b>{t("Route by difficulty")}</b>
        <div class="faint small" style={{ marginTop: 4 }}>{t("Each request to this group is scored light, standard or heavy (prompt size, context, effort, tools, keywords) and sent to that tier.")}</div>
        <TierEditor id="" models={w.models} onDone={() => setAdding(false)} /></div>}
      {w.groups.length === 0 ? !adding && <Empty title={t("No groups")}>{t("Define groups in gateway.json; agents then ask for group/<name>.")}</Empty>
        : <div class="qgrid" style={{ marginBottom: 22 }}>{w.groups.map((g) => <GroupCard key={g.id} g={g} models={w.models} />)}</div>}
      <div class="label" style={{ margin: "4px 0 8px" }}>{t("Recent requests")}</div>
      {w.route_log.length === 0 ? <Empty title={t("No routing log")}>{t("Requests show here as agents use the gateway.")}</Empty>
        : <div class="card" style={{ overflow: "auto" }}><table class="t">
          <thead><tr><th>{t("Time")}</th><th>{t("Model")}</th><th>{t("Account")}</th><th>{t("Why")}</th><th>{t("Status")}</th><th style={{ textAlign: "right" }}>{t("Latency")}</th></tr></thead>
          <VList as="tbody" items={w.route_log} rowHeight={routeRow} getKey={(r, i) => r.time + i} render={(r) => <tr style={{ height: routeRow }}>
            <td class="muted">{clock(r.time)}</td>
            <td class="mono"><span class="row gap4">{r.model}{r.tier && <span class="chip" title={r.tier_reason}>{t(tierName[r.tier] ?? r.tier)}</span>}</span></td>
            <td><span class="row gap4"><Logo icon={r.icon} name={r.account} size={14} />{r.account}</span></td>
            <td class="muted">{r.tier_reason ? `${r.tier_reason} · ${r.reason}` : r.reason}</td>
            <td>{r.status < 300 ? <span class="status done"><span class="dot" style={{ background: "var(--green)" }} />{r.status}</span> : <span class="status error"><span class="dot" />{r.status}</span>}</td>
            <td class="muted" style={{ textAlign: "right" }}>{(r.latency_ms / 1000).toFixed(2)}s</td>
          </tr>} />
        </table></div>}
    </div>
  </div>;
}
