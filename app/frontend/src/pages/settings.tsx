// Settings (CONCEPTS §5.12): appearance, data source, page updates (hot
// updates with channel and rollback), the shell's own updates,
// notifications and privacy.

import { useEffect, useState } from "preact/hooks";
import { Paddock, Shell, type Settings } from "../mygo";
import { useWorkspace, useRoute, useSettings, usePagesStatus, saveSettings, platform, nativeChrome, isPhone, inShell, errText, agoText, workspace, pagesStatus } from "../lib";
import { PageHead, Seg, Toggle, Icon } from "../ui";
import { Loading } from "./board";
import { accents, defaultAccent } from "../theme";
import { t } from "../i18n";
import { RulesSection } from "../approvals";
import { Dropdown } from "../dropdown";

function Row({ title, sub, children }: { title: string; sub?: string; children: preact.ComponentChildren }) {
  return <div class="item" style={{ minHeight: 52, padding: "8px 14px" }}>
    <div class="grow" style={{ minWidth: 0 }}><div>{title}</div>{sub && <div class="faint tiny" style={{ marginTop: 2 }}>{sub}</div>}</div>
    {children}
  </div>;
}

export function SettingsPage({ embedded }: { embedded?: boolean }) {
  const s = useSettings();
  const ps = usePagesStatus();
  const w = useWorkspace();
  const r = useRoute();
  useEffect(() => { if (r.query.get("section")) setTimeout(() => document.getElementById(r.query.get("section")!)?.scrollIntoView({ behavior: "smooth" }), 50); }, [r.query.get("section"), !!w]);
  const [busy, setBusy] = useState("");
  const [msg, setMsg] = useState("");
  if (!s) return <Loading />;
  const set = (patch: Partial<Settings>) => saveSettings(patch).catch((e) => alert(errText(e)));
  const run = async (what: string, fn: () => Promise<unknown>) => {
    setBusy(what); setMsg("");
    try { await fn(); } catch (e) { setMsg(errText(e)); } finally { setBusy(""); }
  };
  const body = <>
    <div class="ghead">{t("Appearance")}</div>
    <div class="card list">
      <Row title={t("Theme")} sub={t("The app follows the system unless you choose.")}><Seg value={s.theme} onChange={(v) => set({ theme: v })} options={[["system", t("System")], ["light", t("Light")], ["dark", t("Dark")]]} /></Row>
      <Row title={t("Accent color")} sub={t("Buttons, selection and the lead's ring.")}>
        <div class="row" style={{ gap: 8 }}>{accents.map(([hex, name]) => {
          const on = (s.accent || defaultAccent).toLowerCase() === hex;
          return <button key={hex} title={t(name)} aria-label={t(name)} aria-pressed={on} onClick={() => set({ accent: hex })}
            style={{ width: 22, height: 22, borderRadius: 11, border: 0, background: hex, boxShadow: on ? `0 0 0 2px var(--glass-bg), 0 0 0 4px ${hex}` : "inset 0 0 0 1px rgba(0,0,0,.12)" }} />;
        })}</div>
      </Row>
      <Row title={t("Language")} sub={t("Follows the system unless you choose.")}>
        <Dropdown value={s.language || "system"} align="end" onChange={(v) => set({ language: v === "system" ? "" : v as string })}
          options={[{ value: "system", label: t("System") }, { value: "en", label: "English" }, { value: "zh", label: "简体中文" }]} />
      </Row>
    </div>

    <div class="ghead">{t("Data")}</div>
    <div class="card list">
      <Row title={t("Source")} sub={s.source === "mock" ? t("A sample workspace that moves on its own: nothing runs.") : s.source === "live" ? t("This machine's gateway (3535) and agentd (3536).") : t("A paired Hub, through the local network, a private network or the relay.")}>
        <Seg value={s.source} onChange={(v) => run("source", async () => { await Paddock.setSource(v); workspace.refresh(); })}
          options={[...(platform.sample || s.source === "mock" ? [["mock", t("Sample")] as [string, string]] : []), ...(isPhone() ? [] : [["live", t("This machine")] as [string, string]]), ["hub", t("Paired Hub")]]} />
      </Row>
    </div>

    <div class="ghead">{t("Page updates")}</div>
    <div class="card list">
      <Row title={t("Pages {0}", ps?.serving ?? __PAGES_VERSION__)} sub={ps ? [t("Built in {0}", ps.builtin), ps.previous && t("previous {0}", ps.previous), ps.checked && t("checked {0}", agoText(ps.checked)), ps.last_rolled_back && t("{0} did not start and was rolled back", ps.last_rolled_back)].filter(Boolean).join(" · ") : t("The screens are a signed bundle that updates without reinstalling.")}>
        {ps?.pending ? <button class="btn sm primary" onClick={() => run("now", () => Shell.updatePagesNow())}>{t("Update to {0} now", ps.pending)}</button>
          : <button class="btn sm" disabled={!!busy || !inShell} onClick={() => run("check", async () => pagesStatus.set(await Shell.checkPages()))}>{busy === "check" ? <span class="spin" /> : null}{t("Check now")}</button>}
      </Row>
      {ps?.pending_notes && <div class="item small muted" style={{ padding: "8px 14px" }}>{ps.pending_notes}</div>}
      <Row title={t("Channel")} sub={t("Beta gets new screens first.")}><Seg value={s.pages_channel} onChange={(v) => set({ pages_channel: v })} options={[["stable", t("Stable")], ["beta", t("Beta")]]} /></Row>
      <Row title={t("Download updates automatically")} sub={t("A new version switches on the next start, or when you choose. If it fails to start it goes back on its own.")}><Toggle on={s.auto_update_pages} onChange={(v) => set({ auto_update_pages: v })} /></Row>
      {ps?.previous && <Row title={t("Go back to the previous version")} sub={ps.previous}><button class="btn sm" onClick={() => run("rollback", () => Shell.rollbackPages())}><Icon name="arrow.uturn.backward" size={12} />{t("Roll back")}</button></Row>}
      {ps?.last_error && <div class="item small" style={{ padding: "8px 14px", color: /no such host|dial tcp|timeout|offline/i.test(ps.last_error) ? "var(--text2)" : "var(--red)" }}>
        {/no such host|dial tcp|timeout/i.test(ps.last_error) ? t("The update server is not reachable now; the app keeps the pages it has.") : ps.last_error}</div>}
    </div>

    {!isPhone() && <>
      <div class="ghead">{t("App")}</div>
      <div class="card list">
        <Row title={`Paddock ${platform.shell_version || ""}`} sub={t("The app itself (window, sidebar, terminal) updates from paddock.ing, signed.")}><button class="btn sm" disabled={!inShell} onClick={() => run("shell", () => Shell.checkShellUpdate())}>{t("Check for updates")}</button></Row>
      </div>
    </>}

    <div class="ghead" id="rules">{t("Approval rules")}</div>
    <div class="card" style={{ padding: 14 }}>{w ? <RulesSection w={w} /> : <Loading />}</div>

    <div class="ghead">{t("Notifications")}</div>
    <div class="card list">
      {([["approvals", "An agent needs approval"], ["done", "A task finished"], ["errors", "An agent stopped with an error"], ["quota", "A subscription is nearly used up"], ["mentions", "An agent messages you"]] as [keyof Settings["notify"], string][]).map(([k, label]) =>
        <Row key={k} title={t(label)}><Toggle on={s.notify[k]} onChange={(v) => set({ notify: { ...s.notify, [k]: v } })} /></Row>)}
    </div>

    <div class="ghead">{t("Privacy")}</div>
    <div class="card list">
      <Row title={t("Mask secrets before they reach a vendor")} sub={t("Keys, tokens and personal data in prompts are replaced with placeholders by the gateway.")}><Toggle on={s.mask} onChange={(v) => set({ mask: v })} /></Row>
      {!isPhone() && <Row title={t("Share the gateway on the local network")} sub={t("Other machines can use your subscriptions through this one.")}><Toggle on={s.gateway_lan} onChange={(v) => set({ gateway_lan: v })} /></Row>}
    </div>
    {msg && <div class="err-item" style={{ marginTop: 12 }}>{msg}</div>}
    <div class="faint tiny" style={{ margin: "18px 4px" }}>{t("Pages {0} · shell {1} · {2}", __PAGES_VERSION__, platform.shell_version, platform.os)}</div>
  </>;
  if (embedded) return body;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page" style={{ maxWidth: 760 }}>
      <PageHead title={t("Settings")} />
      {body}
    </div>
  </div>;
}
