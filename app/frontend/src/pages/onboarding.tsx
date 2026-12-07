// Onboarding (CONCEPTS §5.1): what Paddock is, where the work comes
// from (this machine, a paired Hub, or the sample), then the board.

import { useState } from "preact/hooks";
import { Paddock, Shell, events } from "../mygo";
import { navigate, saveSettings, isPhone, inShell, errText, workspace, useWorkspace, platform } from "../lib";
import { Icon, Logo } from "../ui";
import { useEffect } from "preact/hooks";
import { t as tr } from "../i18n";

export function Onboarding() {
  const [step, setStep] = useState(0);
  const [choice, setChoice] = useState(isPhone() ? "hub" : "live");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const w = useWorkspace();

  useEffect(() => (inShell ? events.paired.on((r) => {
    if (r.error) setErr(r.error);
    else if (r.hub) finish();
  }) : undefined), []);

  const finish = async () => {
    await saveSettings({ onboarded: true }).catch(() => {});
    workspace.refresh();
    navigate("/board", true);
  };
  const go = async () => {
    setErr(""); setBusy(true);
    try {
      if (choice === "hub") {
        if (isPhone()) { await Shell.scanPairingCode(); return; }
        navigate("/devices"); await saveSettings({ onboarded: true }); return;
      }
      await Paddock.setSource(choice);
      await finish();
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };

  const vendors = ["claudecode", "codex", "antigravity", "opencode", "kimi", "qwen", "githubcopilot"];
  return <div class="scroll" style={{ background: "var(--bg)" }}>
    <div class="onb" style={{ paddingTop: isPhone() ? "calc(30px + env(safe-area-inset-top))" : 80 }}>
      <div class="stepdots">{[0, 1].map((i) => <i key={i} class={i <= step ? "on" : ""} />)}</div>
      {step === 0 ? <>
        <h1 style={{ fontSize: 28, letterSpacing: "-0.02em" }}>{tr("Your agents, one team")}</h1>
        <p class="muted" style={{ fontSize: 15, lineHeight: 1.55, marginTop: 10 }}>
          {tr("Paddock runs Claude Code, Codex, Antigravity and the others side by side — each in its own worktree, talking on a shared team bus — and spends your subscriptions before any pay-as-you-go key.")}
        </p>
        <div class="row wrap" style={{ gap: 10, margin: "22px 0 28px" }}>
          {vendors.map((v) => <Logo key={v} icon={v} size={26} boxed />)}
        </div>
        <div class="col gap12">
          {[["people", "Teams across vendors", "A lead plans and delegates; workers build in parallel; you approve what matters."],
            ["gauge", "Every subscription in one place", "Quotas and resets for ChatGPT, Claude, Copilot, GLM, Kimi and more; requests route to what has room."],
            ["laptopcomputer.and.iphone", "From your phone", "Pair once, then approve and follow along from anywhere — end-to-end encrypted."]].map(([ic, title, d]) =>
            <div key={title} class="row" style={{ alignItems: "flex-start", gap: 12 }}>
              <span style={{ width: 30, height: 30, borderRadius: 8, background: "var(--bg2)", border: "1px solid var(--border)", display: "grid", placeItems: "center", flex: "none" }}><Icon name={ic} size={16} /></span>
              <div><b>{tr(title)}</b><div class="muted small">{tr(d)}</div></div>
            </div>)}
        </div>
        <div class="row" style={{ marginTop: 32 }}><span class="spacer" /><button class="btn primary lg" onClick={() => setStep(1)}>{tr("Continue")}</button></div>
      </> : <>
        <h1 style={{ fontSize: 24 }}>{tr("Where do your agents run?")}</h1>
        <p class="muted" style={{ marginTop: 6 }}>{tr("You can change this later in Settings.")}</p>
        <div class="col gap12" style={{ marginTop: 18 }}>
          {!isPhone() && <Choice id="live" on={choice} set={setChoice} icon="cpu" title={tr("On this machine")}
            sub={w?.hub.agentd ? tr("agentd is running here.") : tr("Uses the gateway (paddock) and agentd (paddock agentd) on this machine.")} />}
          <Choice id="hub" on={choice} set={setChoice} icon="qrcode" title={isPhone() ? tr("Pair with a Hub") : tr("On another machine (a Hub)")}
            sub={isPhone() ? tr("Scan the code that `paddock pair` or Devices › Pair a device shows on your computer.") : tr("Paste the pairing link from `paddock pair` on that machine.")} />
          {platform.sample && <Choice id="mock" on={choice} set={setChoice} icon="sparkle" title={tr("Look around first")} sub={tr("A sample workspace with a team at work. Nothing runs.")} />}
        </div>
        {err && <div class="err-item" style={{ marginTop: 14 }}>{err}</div>}
        <div class="row" style={{ marginTop: 28 }}>
          <button class="btn ghost" onClick={() => setStep(0)}>{tr("Back")}</button><span class="spacer" />
          <button class="btn primary lg" disabled={busy} onClick={go}>{busy ? <span class="spin" /> : null}{choice === "hub" && isPhone() ? tr("Scan code") : tr("Start")}</button>
        </div>
      </>}
    </div>
  </div>;
}

function Choice({ id, on, set, icon, title, sub }: { id: string; on: string; set: (v: string) => void; icon: string; title: string; sub: string }) {
  return <div class={"card click choice" + (on === id ? " on" : "")} onClick={() => set(id)}>
    <Icon name={icon} size={20} />
    <div class="grow"><b>{title}</b><div class="muted small" style={{ marginTop: 2 }}>{sub}</div></div>
    <span style={{ width: 16, height: 16, borderRadius: 8, border: on === id ? "5px solid var(--accent)" : "1.5px solid var(--border-strong)", flex: "none" }} />
  </div>;
}
