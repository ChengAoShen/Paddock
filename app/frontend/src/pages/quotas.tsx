// Subscriptions & quotas (design/mockups/Quota.dc.html): one pool of
// subscriptions, coding plans and API keys; each card shows its windows,
// how much is used and when it resets, and whether it is resting.

import { createPortal } from "preact/compat";
import { useState } from "preact/hooks";
import type { Account } from "../mygo";
import { useWorkspace, useRoute, navigate, tokens, windowName, isPhone, resetText, money } from "../lib";
import { Empty, Notices, Mark, vendorColor, Icon } from "../ui";
import { Loading } from "./board";
import { t } from "../i18n";
import { Dropdown } from "../dropdown";

const filters: [string, string][] = [
  ["all", "All"], ["subscription", "Subscriptions"], ["coding-plan", "Coding plans"], ["payg", "Pay-as-you-go API"], ["local", "Local models"],
];

const resting = (a: Account) => !!a.rest_until && Date.parse(a.rest_until) > Date.now();

export function Quotas() {
  const w = useWorkspace();
  const r = useRoute();
  const [f, setF] = useState("all");
  if (!w) return <Loading />;
  const list = w.accounts.filter((a) => f === "all" || a.category === f);
  const rest = w.accounts.filter(resting).length;
  const toks = w.accounts.reduce((s, a) => s + a.tokens_in + a.tokens_out, 0);
  const cards = <div class="quotagrid">{list.map((a) => <AccountCard key={a.id} a={a} />)}</div>;
  if (isPhone()) return <div class="scroll">
    <div class="ptitle">{t("Quotas")}</div>
    <div class="page col" style={{ gap: 12 }}>
      <button class="btn primary" style={{ alignSelf: "center" }} onClick={() => navigate("/quotas?add=1")}><Icon name="plus" size={16} />{t("Add a subscription or API key")}</button>
      <div class="glass qstats">{stat(w.accounts.length, t("Accounts"))}{stat(w.accounts.length - rest, t("Available"))}{stat(rest, t("Resting"), rest ? "var(--orange-fg)" : undefined)}{stat(tokens(toks), t("Tokens today"))}</div>
      {cards}
    </div>
  </div>;
  return <main class="stage wide">
    <div class="row" style={{ alignItems: "flex-end", gap: 24, flex: "none" }}>
      <div class="grow">
        <h1 style={{ fontSize: "var(--fs-h1-lg)" }} title={t("Every subscription, coding plan and API key goes into one pool any agent can use; when one runs out, the next takes over.")}>{t("Subscriptions & quotas")}</h1>
      </div>
      <div class="glass qstats">
        {stat(w.accounts.length, t("Accounts"))}{stat(w.accounts.length - rest, t("Available"))}
        {stat(rest, t("Resting"), rest ? "var(--orange-fg)" : undefined)}{stat(tokens(toks), t("Tokens today"))}
        {(w.cost_usd > 0 || w.cost_cny > 0) && stat(money(w.cost_usd, w.cost_cny), t("Pay-as-you-go"))}
      </div>
    </div>
    <div class="row" style={{ flex: "none" }}>
      <Dropdown label={t("Type")} value={f} onChange={(v) => setF(v as string)}
        options={filters.filter(([k]) => k === "all" || w.accounts.some((a) => a.category === k)).map(([k, l]) => ({ value: k, label: t(l) }))} />
    </div>
    <Notices list={w.notices?.filter((n) => n.toLowerCase().includes("gateway"))} />
    <div class="scroll" style={{ margin: "0 -12px -16px", padding: "0 12px 16px" }}>
      {w.accounts.length === 0 ? <Empty title={t("No accounts")}>{t("Subscriptions you are signed in to are found on their own; add API keys to the gateway's config.")}</Empty> : cards}
    </div>
    {r.query.get("add") && <AddAccount onClose={() => navigate("/quotas", true)} />}
  </main>;
}

const stat = (v: string | number, label: string, color?: string) =>
  <div><div class="v" style={color ? { color } : undefined}>{v}</div>{label}</div>;

function AccountCard({ a }: { a: Account }) {
  const rest = resting(a);
  const color = vendorColor(a.icon);
  return <article class="glass qcard">
    <div class="row" style={{ gap: 10 }}>
      <Mark icon={a.icon} name={a.provider} size={34} />
      <div style={{ lineHeight: 1.25, minWidth: 0 }}>
        <h2 class="nowrap">{a.label}</h2>
        <div class="nowrap" style={{ fontSize: "var(--fs-xs)", color: "var(--text3)" }}>{a.plan ?? a.provider}</div>
      </div>
      <span class="spacer" />
      {rest ? <span class="pill warn">{t("Resting")}</span> : a.error ? <span class="pill error">{t("Error")}</span> : <span class="pill ok">{t("Available")}</span>}
    </div>
    <div class="nowrap" style={{ fontSize: "var(--fs-xs)", color: "var(--text3)" }}>{a.provider}{a.requests ? " · " + t("{0} requests today", a.requests) : ""}</div>
    <div class="col" style={{ gap: 10 }}>
      {a.windows.map((q, i) => {
        if (q.kind === "balance") return <div key={i} class="col" style={{ gap: 5 }}>
          <div class="row" style={{ fontSize: "var(--fs-sm)" }}><span>{t("Balance")}</span><span class="spacer" /><b>{q.currency === "CNY" ? "¥" : "$"}{(q.balance ?? 0).toFixed(2)}</b></div>
        </div>;
        const pct = Math.round(q.used_percent);
        const full = pct >= 100;
        return <div key={i} class="col" style={{ gap: 5 }}>
          <div class="row" style={{ fontSize: "var(--fs-sm)" }}><span>{t(windowName[q.kind] ?? q.kind)}</span><span class="spacer" /><b>{pct}%</b></div>
          <div class="prog" style={{ height: 6, borderRadius: 3 }}><i style={{ width: Math.min(100, pct) + "%", background: full ? "var(--orange)" : `color-mix(in srgb, ${color} 72%, var(--text))`, borderRadius: 3 }} /></div>
          <div style={{ fontSize: "var(--fs-xs)", color: "var(--text3)" }}>
            {full && rest ? resetText(a.rest_until, "recover") + t(", switched to the next") : resetText(q.reset_at)}</div>
        </div>;
      })}
    </div>
    {rest && a.rest_why && <div style={{ fontSize: "var(--fs-xs)", color: "var(--orange-fg)" }}>{a.rest_why}</div>}
    {a.error && <div style={{ fontSize: "var(--fs-xs)", color: "var(--red-fg)" }}>{a.error}</div>}
    <div class="spacer" />
    <div class="row wrap" style={{ gap: 6 }}>
      <span class="chip">{t(catName[a.category] ?? a.category)}</span>
      {a.tokens_in + a.tokens_out > 0 && <span class="chip">{tokens(a.tokens_in + a.tokens_out)} tokens</span>}
      {(a.cost_usd > 0 || a.cost_cny > 0) && <span class="chip">{money(a.cost_usd, a.cost_cny)}</span>}
    </div>
  </article>;
}

const catName: Record<string, string> = { subscription: "Subscription", "coding-plan": "Coding plan", payg: "Pay-as-you-go", local: "Local" };

function AddAccount({ onClose }: { onClose: () => void }) {
  return createPortal(<div class="modal-bg" onClick={onClose}><div class="glass modal col" style={{ width: 520, padding: 20, borderRadius: "var(--r-panel)", gap: 12 }} onClick={(e) => e.stopPropagation()}>
    <h2>{t("Add a subscription or API key")}</h2>
    <p class="small muted" style={{ margin: 0, lineHeight: 1.5 }}>{t("Subscriptions you are signed in to on this machine (Claude Code, Codex, GitHub Copilot, Gemini) join the pool on their own. Coding plans and API keys go in the gateway's config:")}</p>
    <code class="cmd">paddock presets          # {t("list the providers Paddock knows")}{"\n"}paddock accounts         # {t("show the pool and its windows")}</code>
    <div class="row"><span class="spacer" /><button class="btn primary" onClick={onClose}>{t("Done")}</button></div>
  </div></div>, document.body);
}
