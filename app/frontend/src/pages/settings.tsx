// Settings (CONCEPTS §5.12): appearance, data source, page updates (hot
// updates with channel and rollback), the shell's own updates,
// notifications and privacy.

import { useState } from "preact/hooks";
import { Paddock, Shell, type Settings } from "../mygo";
import { useSettings, usePagesStatus, saveSettings, platform, nativeChrome, isPhone, inShell, errText, ago, workspace, pagesStatus } from "../lib";
import { PageHead, Seg, Toggle, Icon } from "../ui";
import { Loading } from "./board";

function Row({ title, sub, children }: { title: string; sub?: string; children: preact.ComponentChildren }) {
  return <div class="item" style={{ minHeight: 52, padding: "8px 14px" }}>
    <div class="grow" style={{ minWidth: 0 }}><div>{title}</div>{sub && <div class="faint tiny" style={{ marginTop: 2 }}>{sub}</div>}</div>
    {children}
  </div>;
}

export function SettingsPage({ embedded }: { embedded?: boolean }) {
  const s = useSettings();
  const ps = usePagesStatus();
  const [busy, setBusy] = useState("");
  const [msg, setMsg] = useState("");
  if (!s) return <Loading />;
  const set = (patch: Partial<Settings>) => saveSettings(patch).catch((e) => alert(errText(e)));
  const run = async (what: string, fn: () => Promise<unknown>) => {
    setBusy(what); setMsg("");
    try { await fn(); } catch (e) { setMsg(errText(e)); } finally { setBusy(""); }
  };
  const body = <>
    <div class="ghead">Appearance</div>
    <div class="card list">
      <Row title="Theme" sub="The app follows the system unless you choose."><Seg value={s.theme} onChange={(v) => set({ theme: v })} options={[["system", "System"], ["light", "Light"], ["dark", "Dark"]]} /></Row>
    </div>

    <div class="ghead">Data</div>
    <div class="card list">
      <Row title="Source" sub={s.source === "mock" ? "A sample workspace that moves on its own: nothing runs." : s.source === "live" ? "This machine's gateway (3535) and agentd (3536)." : "A paired Hub, through the local network, a private network or the relay."}>
        <Seg value={s.source} onChange={(v) => run("source", async () => { await Paddock.setSource(v); workspace.refresh(); })}
          options={[["mock", "Sample"], ...(isPhone() ? [] : [["live", "This machine"] as [string, string]]), ["hub", "Paired Hub"]]} />
      </Row>
    </div>

    <div class="ghead">Page updates</div>
    <div class="card list">
      <Row title={`Pages ${ps?.serving ?? __PAGES_VERSION__}`} sub={ps ? `Built in ${ps.builtin}${ps.previous ? ` · previous ${ps.previous}` : ""}${ps.checked ? ` · checked ${ago(ps.checked)} ago` : ""}${ps.last_rolled_back ? ` · ${ps.last_rolled_back} did not start and was rolled back` : ""}` : "The screens are a signed bundle that updates without reinstalling."}>
        {ps?.pending ? <button class="btn sm primary" onClick={() => run("now", () => Shell.updatePagesNow())}>Update to {ps.pending} now</button>
          : <button class="btn sm" disabled={!!busy || !inShell} onClick={() => run("check", async () => pagesStatus.set(await Shell.checkPages()))}>{busy === "check" ? <span class="spin" /> : null}Check now</button>}
      </Row>
      {ps?.pending_notes && <div class="item small muted" style={{ padding: "8px 14px" }}>{ps.pending_notes}</div>}
      <Row title="Channel" sub="Beta gets new screens first."><Seg value={s.pages_channel} onChange={(v) => set({ pages_channel: v })} options={[["stable", "Stable"], ["beta", "Beta"]]} /></Row>
      <Row title="Download updates automatically" sub="A new version switches on the next start, or when you choose. If it fails to start it goes back on its own."><Toggle on={s.auto_update_pages} onChange={(v) => set({ auto_update_pages: v })} /></Row>
      {ps?.previous && <Row title="Go back to the previous version" sub={ps.previous}><button class="btn sm" onClick={() => run("rollback", () => Shell.rollbackPages())}><Icon name="arrow.uturn.backward" size={12} />Roll back</button></Row>}
      {ps?.last_error && <div class="item small" style={{ padding: "8px 14px", color: /no such host|dial tcp|timeout|offline/i.test(ps.last_error) ? "var(--text2)" : "var(--red)" }}>
        {/no such host|dial tcp|timeout/i.test(ps.last_error) ? "The update server is not reachable now; the app keeps the pages it has." : ps.last_error}</div>}
    </div>

    {!isPhone() && <>
      <div class="ghead">App</div>
      <div class="card list">
        <Row title={`Paddock ${platform.shell_version || ""}`} sub="The app itself (window, sidebar, terminal) updates from catvinci.com, signed."><button class="btn sm" disabled={!inShell} onClick={() => run("shell", () => Shell.checkShellUpdate())}>Check for updates</button></Row>
      </div>
    </>}

    <div class="ghead">Notifications</div>
    <div class="card list">
      {([["approvals", "An agent needs approval"], ["done", "A task finished"], ["errors", "An agent stopped with an error"], ["quota", "A subscription is nearly used up"], ["mentions", "An agent messages you"]] as [keyof Settings["notify"], string][]).map(([k, label]) =>
        <Row key={k} title={label}><Toggle on={s.notify[k]} onChange={(v) => set({ notify: { ...s.notify, [k]: v } })} /></Row>)}
    </div>

    <div class="ghead">Privacy</div>
    <div class="card list">
      <Row title="Mask secrets before they reach a vendor" sub="Keys, tokens and personal data in prompts are replaced with placeholders by the gateway."><Toggle on={s.mask} onChange={(v) => set({ mask: v })} /></Row>
      {!isPhone() && <Row title="Share the gateway on the local network" sub="Other machines can use your subscriptions through this one."><Toggle on={s.gateway_lan} onChange={(v) => set({ gateway_lan: v })} /></Row>}
    </div>
    {msg && <div class="err-item" style={{ marginTop: 12 }}>{msg}</div>}
    <div class="faint tiny" style={{ margin: "18px 4px" }}>Pages {__PAGES_VERSION__} · shell {platform.shell_version} · {platform.os}</div>
  </>;
  if (embedded) return body;
  return <div class="scroll">
    {nativeChrome() && <div class="edge" />}
    <div class="page" style={{ maxWidth: 760 }}>
      <PageHead title="Settings" />
      {body}
    </div>
  </div>;
}
