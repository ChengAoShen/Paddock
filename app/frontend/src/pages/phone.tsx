// Phone tabs (CONCEPTS §5.13): approvals (swipe to answer), sessions,
// and me (Hub, pairing, settings). Board and quotas reuse the desktop
// pages in their phone layout.

import { useEffect, useState } from "preact/hooks";
import { events } from "../mygo";
import { useWorkspace, navigate, inShell } from "../lib";
import { Icon } from "../ui";
import { HubsSection, routeName, permName } from "./resources";
import { SettingsPage } from "./settings";
import { t as tr } from "../i18n";

// The Conversations tab is the history page in its phone layout.
export { Sessions } from "./conversations";

export function Me() {
  const w = useWorkspace();
  const [paired, setPaired] = useState("");
  useEffect(() => (inShell ? events.paired.on((r) => setPaired(r.error ? tr("Pairing failed: {0}", r.error) : tr("Paired with {0}.", r.hub?.name ?? ""))) : undefined), []);
  return <div class="scroll">
    <div class="ptitle">{tr("Me")}</div>
    <div class="page">
      {w && <div class="group"><div class="item">
        <Icon name="link" size={22} />
        <div class="grow"><b>{w.hub.name}</b>
          <div class="muted small">{w.source === "mock" ? tr("Sample workspace") : w.source === "none" ? tr("Not paired with a Hub yet") : [tr(routeName[w.hub.link] ?? w.hub.link), w.hub.encrypted && tr("end-to-end encrypted"), tr(permName[w.hub.perm] ?? w.hub.perm)].filter(Boolean).join(" · ")}</div></div>
        <span class={"status " + (w.hub.online ? "running" : "done")}><span class="dot" />{w.hub.online ? tr("Connected") : tr("Offline")}</span>
      </div>
      <div class="item" onClick={() => navigate("/devices")}><Icon name="laptopcomputer.and.iphone" size={18} /><span class="grow">{tr("Devices")}</span><Icon name="chevron.right" size={14} /></div>
      <div class="item" onClick={() => navigate("/deliverables")}><Icon name="photo.on.rectangle" size={18} /><span class="grow">{tr("Deliverables")}</span><span class="faint">{w.deliverables.length}</span><Icon name="chevron.right" size={14} /></div>
      </div>}
      {paired && <div class="notice" style={{ marginTop: 12 }}>{paired}</div>}
      {inShell && <HubsSection />}
      <SettingsPage embedded />
    </div>
  </div>;
}
