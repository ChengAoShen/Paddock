// The canvas's connectors: soft curves in one SVG layer, under the cards.
// The paths are written straight to the DOM (not through Preact) so they
// can glide with the cards when the layout changes; a message on a line
// shows as small dots of light running along it.

import { useLayoutEffect, useRef } from "preact/hooks";
import type { LEdge, LLine } from "./canvas_layout";
import { t as tr } from "../i18n";

type Pts = [number, number, number, number];

function edgePath(e: { h: boolean }, [x1, y1, x2, y2]: Pts) {
  if (e.h) {
    const dx = Math.max(28, Math.abs(x2 - x1) * 0.5);
    return `M${x1} ${y1}C${x1 + dx} ${y1} ${x2 - dx} ${y2} ${x2} ${y2}`;
  }
  const dy = Math.max(28, Math.abs(y2 - y1) * 0.5);
  return `M${x1} ${y1}C${x1} ${y1 + dy} ${x2} ${y2 - dy} ${x2} ${y2}`;
}
function linePath(l: { side: LLine["side"] }, [x1, y1, x2, y2]: Pts) {
  if (l.side === "up") {
    const h = Math.min(84, 34 + Math.abs(x2 - x1) * 0.12);
    return `M${x1} ${y1}C${x1} ${y1 - h} ${x2} ${y2 - h} ${x2} ${y2}`;
  }
  if (l.side === "right") {
    const h = Math.min(56, 26 + Math.abs(y2 - y1) * 0.12);
    return `M${x1} ${y1}C${x1 + h} ${y1} ${x2 + h} ${y2} ${x2} ${y2}`;
  }
  return `M${x1} ${y1}L${x2} ${y2}`;
}
/** Where a line's label goes: the top of the arc. */
export function lineMid(l: LLine): [number, number] {
  if (l.side === "up") { const h = Math.min(84, 34 + Math.abs(l.x2 - l.x1) * 0.12); return [(l.x1 + l.x2) / 2, Math.min(l.y1, l.y2) - h * 0.75]; }
  if (l.side === "right") { const h = Math.min(56, 26 + Math.abs(l.y2 - l.y1) * 0.12); return [Math.max(l.x1, l.x2) + h * 0.75, (l.y1 + l.y2) / 2]; }
  return [(l.x1 + l.x2) / 2, (l.y1 + l.y2) / 2];
}

const pid = (id: string) => "cvp-" + id.replace(/[^A-Za-z0-9_-]/g, "_");
const ease = (p: number) => 1 - Math.pow(1 - p, 3);
const RECENT = 20 * 60e3;

export function Edges({ edges, lines, instant, motion, far }: { edges: LEdge[]; lines: LLine[]; instant: boolean; motion: boolean; far: boolean }) {
  const els = useRef(new Map<string, SVGPathElement>());
  const prev = useRef(new Map<string, Pts>());
  const raf = useRef(0);

  useLayoutEffect(() => {
    const moves: [SVGPathElement, Pts, Pts, (p: Pts) => string][] = [];
    const seen = new Set<string>();
    const put = (id: string, to: Pts, d: (p: Pts) => string) => {
      const el = els.current.get(id);
      if (!el) return;
      els.current.get(id + ":hit")?.setAttribute("d", d(to));
      seen.add(id);
      const from = prev.current.get(id);
      prev.current.set(id, to);
      if (!from || instant || !motion || from.every((v, i) => Math.abs(v - to[i]) < 0.5)) { el.setAttribute("d", d(to)); return; }
      moves.push([el, from, to, d]);
    };
    for (const e of edges) put(e.id, [e.x1, e.y1, e.x2, e.y2], (p) => edgePath(e, p));
    for (const l of lines) put(l.id, [l.x1, l.y1, l.x2, l.y2], (p) => linePath(l, p));
    for (const id of [...prev.current.keys()]) if (!seen.has(id)) prev.current.delete(id);
    if (!moves.length) return;
    cancelAnimationFrame(raf.current);
    const t0 = performance.now();
    const step = (now: number) => {
      const p = Math.min(1, (now - t0) / 450), e = ease(p);
      for (const [el, a, b, d] of moves) el.setAttribute("d", d(a.map((v, i) => v + (b[i] - v) * e) as Pts));
      if (p < 1) raf.current = requestAnimationFrame(step);
    };
    for (const [el, a, , d] of moves) el.setAttribute("d", d(a));
    raf.current = requestAnimationFrame(step);
  });

  const now = Date.now();
  const flowing = (time?: string) => motion && !far && !!time && now - Date.parse(time) < RECENT;
  const ref = (id: string) => (el: SVGPathElement | null) => { if (el) els.current.set(id, el); else els.current.delete(id); };
  const dots = (id: string, cls: string, back: boolean) => [0, 1].map((i) =>
    <circle key={id + i} r="3" class={"cv-dotflow " + cls}>
      <animateMotion dur="2.8s" begin={`${-i * 1.4}s`} repeatCount="indefinite" keyPoints={back ? "1;0" : "0;1"} keyTimes="0;1" calcMode="linear">
        <mpath href={"#" + pid(id)} />
      </animateMotion>
    </circle>);

  // One network mark per place: marks closer than 28 to one already placed
  // are skipped (bundled edges near a lead), and none at the far level.
  const marks: { id: string; x: number; y: number }[] = [];
  if (!far) {
    const add = (id: string, x: number, y: number) => { if (!marks.some((m) => Math.hypot(m.x - x, m.y - y) < 28)) marks.push({ id, x, y }); };
    for (const e of edges) if (e.net) add(e.id, (e.x1 + e.x2) / 2, (e.y1 + e.y2) / 2);
    for (const l of lines) if (l.net) { const [x, y] = lineMid(l); add(l.id, x, y); }
  }
  // Each line says what it is on hover (there's no legend): a wide,
  // invisible twin path catches the pointer and carries the title.
  const what = (kind: string, net?: boolean) => tr(({ dispatch: "Task dispatch", sub: "Sub-agent", msg: "Message between agents", split: "Split" } as Record<string, string>)[kind] ?? kind) + (net ? " · " + tr("across machines") : "");
  return <svg class="cv-edges" width="1" height="1" aria-hidden="true">
    {edges.map((e) => <path key={e.id} id={pid(e.id)} ref={ref(e.id)} class={"cv-e " + e.kind + (e.flow ? " flow" : "") + (e.net ? " net" : "")} />)}
    {lines.map((l) => <path key={l.id} id={pid(l.id)} ref={ref(l.id)} class={"cv-e msg" + (l.net ? " net" : "")} />)}
    {!far && edges.map((e) => <path key={e.id + ":hit"} ref={ref(e.id + ":hit")} class="cv-ehit"><title>{what(e.kind, e.net)}</title></path>)}
    {!far && lines.map((l) => <path key={l.id + ":hit"} ref={ref(l.id + ":hit")} class="cv-ehit"><title>{what("msg", l.net)}</title></path>)}
    {marks.map((m) => <NetMark key={"n" + m.id} x={m.x} y={m.y} />)}
    {edges.filter((e) => e.flow && flowing(e.time)).map((e) => dots(e.id, e.kind, e.flow === -1))}
    {lines.filter((l) => flowing(l.time)).map((l) => dots(l.id, "msg", false))}
  </svg>;
}

/** The small "over the network" mark on a line between two machines. */
function NetMark({ x, y }: { x: number; y: number }) {
  return <g class="cv-netmark" transform={`translate(${x} ${y})`}>
    <circle r="9" />
    <circle r="4.5" class="g" />
    <path d="M-4.5 0H4.5M0 -4.5C-2 -2 -2 2 0 4.5M0 -4.5C2 -2 2 2 0 4.5" class="g" />
  </g>;
}
