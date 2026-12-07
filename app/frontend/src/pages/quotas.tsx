// Subscriptions & quotas (CONCEPTS §5.7): every account's windows, how
// much is left and when it resets; accounts resting after a 429.

import type { Account } from "../mygo";
import { useWorkspace, until, money, tokens, windowName, nativeChrome, isPhone } from "../lib";
import { Logo, Bar, PageHead, Notices, Empty } from "../ui";
import { Loading } from "./board";

const categories: [string, string][] = [
  ["subscription", "Subscriptions"], ["coding-plan", "Coding plans"], ["payg", "Pay as you go"], ["local", "Local models"],
];

export function Quotas() {
  const w = useWorkspace();
  if (!w) return <Loading />;
  const total = w.accounts.reduce((s, a) => s + a.requests, 0);
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    {isPhone() && <div class="ptitle">Quotas</div>}
    <div class="page wide">
      {!isPhone() && <PageHead title="Subscriptions & quotas" sub={<>Today: {total.toLocaleString()} requests · {money(w.cost_usd)} pay-as-you-go{w.cost_cny ? ` · ¥${w.cost_cny.toFixed(2)}` : ""}. Subscriptions are used first; pay-as-you-go is the reserve.</>} />}
      <Notices list={w.notices?.filter((n) => n.toLowerCase().includes("gateway"))} />
      {w.accounts.length === 0 && <Empty title="No accounts">Add subscriptions and API keys with <code>paddock login</code>; the gateway shows their windows here.</Empty>}
      {categories.map(([cat, label]) => {
        const list = w.accounts.filter((a) => a.category === cat);
        if (!list.length) return null;
        return <section key={cat} style={{ marginBottom: 20 }}>
          <div class="label" style={{ margin: "4px 0 8px" }}>{label}</div>
          <div class="qgrid">{list.map((a) => <AccountCard key={a.id} a={a} />)}</div>
        </section>;
      })}
    </div>
  </div>;
}

function AccountCard({ a }: { a: Account }) {
  const resting = !!a.rest_until && Date.parse(a.rest_until) > Date.now();
  return <div class="card pad">
    <div class="row">
      <Logo icon={a.icon} name={a.provider} size={22} boxed />
      <div class="grow" style={{ minWidth: 0 }}>
        <div class="nowrap" style={{ fontWeight: 600 }}>{a.label}</div>
        <div class="faint tiny nowrap">{a.plan ?? a.provider}</div>
      </div>
      {resting ? <span class="status waiting"><span class="dot" />Resting · {until(a.rest_until)}</span>
        : a.error ? <span class="status error"><span class="dot" />Error</span>
        : <span class="status running"><span class="dot" />Ready</span>}
    </div>
    {a.windows.map((q, i) => q.kind === "balance"
      ? <div class="win" key={i}><span class="muted">Balance</span><span style={{ fontWeight: 600 }}>{q.currency === "CNY" ? "¥" : "$"}{(q.balance ?? 0).toFixed(2)}</span><span /></div>
      : <div class="win" key={i}>
        <span class="muted">{windowName[q.kind] ?? q.kind}</span>
        <Bar pct={q.used_percent} />
        <span class="tiny muted" style={{ textAlign: "right" }}>{Math.round(q.used_percent)}%{q.reset_at ? ` · ${until(q.reset_at)}` : ""}</span>
      </div>)}
    {resting && a.rest_why && <div class="faint tiny" style={{ marginTop: 8 }}>{a.rest_why}</div>}
    {a.error && <div class="tiny" style={{ marginTop: 8, color: "var(--red)" }}>{a.error}</div>}
    <div class="row faint tiny" style={{ marginTop: 10, borderTop: "1px solid var(--border)", paddingTop: 8 }}>
      <span>{a.requests} req</span><span>{tokens(a.tokens_in)} in</span><span>{tokens(a.tokens_out)} out</span>
      <span class="spacer" />{(a.cost_usd > 0 || a.cost_cny > 0) && <span>{money(a.cost_usd, a.cost_cny)}</span>}
    </div>
  </div>;
}
