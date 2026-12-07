// The board's node states on one sheet (#/gallery/nodes), for the
// screenshot set: every state an agent card can be in, at each of the
// four levels of detail, at the zoom that level is drawn at.

import { useState } from "preact/hooks";
import type { Agent } from "../mygo";
import { useWorkspace } from "../lib";
import { t as tr } from "../i18n";
import { AgentCard, type Ctx, type Lod, type Machine } from "./canvas_nodes";
import { SIZE, type LNode } from "./canvas_layout";

interface Row { label: string; patch: Partial<Agent>; pend?: number; off?: boolean; sub?: boolean }

const rows: Row[] = [
  { label: "Running", patch: { status: "running", activity: "Editing internal/auth/passkey.go" } },
  { label: "Starting", patch: { status: "starting", activity: "" } },
  { label: "Waiting for approval", patch: { status: "running", activity: "Wants to run go test ./..." }, pend: 2 },
  { label: "Error", patch: { status: "error", activity: "Exited: the gateway refused the key" } },
  { label: "Queued", patch: { status: "queued", activity: "" } },
  { label: "Idle", patch: { status: "idle", activity: "" } },
  { label: "Done", patch: { status: "done", activity: "Opened PR #42" } },
  { label: "Stopped", patch: { status: "stopped", activity: "" } },
  { label: "Offline, reconnecting", patch: { status: "running" }, off: true },
  { label: "Bypass", patch: { status: "running", mode: "bypass", activity: "Refactoring the session store" } },
  { label: "Sub-agent", patch: { status: "running", activity: "Reading web/signin" }, sub: true },
  { label: "Sub-agent, waiting", patch: { status: "running", activity: "" }, sub: true, pend: 1 },
];

const lodName: Record<Lod, string> = { far: "Far", mid: "Mid", normal: "Normal", near: "Near" };
const levels: [Lod, number][] = [["far", 0.2], ["mid", 0.5], ["normal", 1], ["near", 1.6]];

export function NodeGallery() {
  const w = useWorkspace();
  const [, rerender] = useState(0);
  const base = w?.agents.find((a) => a.role === "lead") ?? w?.agents[0];
  if (!w || !base) return <div class="page"><span class="faint">—</span></div>;
  const agents = rows.map((r, i) => ({ ...base, id: "g" + i, name: base.name, ...r.patch } as Agent));
  const approvals = new Map(rows.flatMap((r, i) => (r.pend ? [["g" + i, r.pend] as [string, number]] : [])));
  const machine = (a: Agent): Machine => ({ name: rows[+a.id.slice(1)]?.off ? "build-box" : w.hub.name || "This Mac", slot: rows[+a.id.slice(1)]?.off ? 2 : 0, online: !rows[+a.id.slice(1)]?.off });
  const ctx: Ctx = {
    w, approvals, lastMsg: new Map(), subCount: new Map(), canFull: true, renaming: "",
    onRename: () => rerender((x) => x + 1), onRevoke: () => {}, onFold: () => {}, onAct: () => {}, pinTop: [], machine, multi: true,
  } as unknown as Ctx;
  return <div class="scroll"><div class="page wide cvg">
    <div class="pagehead"><div class="grow"><h1>{tr("Node states")}</h1></div></div>
    <div class="cvg-grid" style={{ gridTemplateColumns: `140px ${levels.map(([, k]) => Math.ceil(SIZE.worker[0] * k) + "px").join(" ")}` }}>
      <span />
      {levels.map(([lv, k]) => <span key={lv} class="label">{tr(lodName[lv])} · {Math.round(k * 100)}%</span>)}
      {rows.map((r, i) => {
        const a = agents[i];
        const kind = r.sub ? "sub" : "worker";
        const [nw, nh] = SIZE[kind];
        const n: LNode = { id: a.id, kind, x: 0, y: 0, w: nw, h: nh, group: "", agent: a };
        return [<span key={"l" + i} class="small cvg-label">{tr(r.label)}</span>,
          ...levels.map(([lv, k]) => <div key={lv + i} class="cvg-cell" style={{ width: nw * k, height: nh * k }}>
            <div class={"cv-world lod-" + lv} style={{ transform: `scale(${k})`, transformOrigin: "0 0", "--k": String(k) } as Record<string, string>}>
              <div class={"cv-n k-" + kind} style={{ width: nw, height: nh, position: "relative" }}>
                <AgentCard n={n} ctx={ctx} lod={lv} selected={false} menu={false} setMenu={() => {}} />
              </div>
            </div>
          </div>)];
      })}
    </div>
  </div></div>;
}
