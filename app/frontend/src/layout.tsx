// The shared layout system (docs/LAYOUT.md §15): one set of breakpoints,
// a toolbar that folds what doesn't fit into ⋯, panels with remembered
// draggable widths, and the drawer the right panel becomes when narrow.
// Pages don't hand-tune widths; they say what each control is and how
// important it is.

import { createPortal } from "preact/compat";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { Icon } from "./ui";
import { t } from "./i18n";
import { isPhone } from "./lib";
import "./layout.css";

/** W ≥1440, S 1180–1439, C 900–1179, N 600–899, P <600 or a phone. */
export type BP = "W" | "S" | "C" | "N" | "P";

export function bpOf(width: number): BP {
  if (isPhone() || width < 600) return "P";
  return width < 900 ? "N" : width < 1180 ? "C" : width < 1440 ? "S" : "W";
}

const order: BP[] = ["P", "N", "C", "S", "W"];
/** atLeast("C") is true at C, S and W. */
export const atLeast = (bp: BP, min: BP) => order.indexOf(bp) >= order.indexOf(min);

let current: BP = bpOf(innerWidth);
const subs = new Set<(b: BP) => void>();
function apply() {
  const b = bpOf(innerWidth);
  document.documentElement.dataset.bp = b;
  if (b !== current) { current = b; subs.forEach((f) => f(b)); }
}
document.documentElement.dataset.bp = current;
addEventListener("resize", apply);

/** useBreakpoint: the window's breakpoint, re-rendering when it changes. */
export function useBreakpoint(): BP {
  const [b, set] = useState(current);
  useEffect(() => { subs.add(set); set(current); return () => { subs.delete(set); }; }, []);
  return b;
}

// ── Toolbar ────────────────────────────────────────────────

export type ToolItem = {
  key: string;
  /** Lower folds first. */
  priority: number;
  /** The control as it shows in the bar. */
  node: ComponentChildren;
  /** The same control inside the ⋯ menu (default: node). */
  menu?: ComponentChildren;
  /** Filters merge into one 筛选 button when only a few would show. */
  filter?: boolean;
};

/** Toolbar: left (views), middle (dropdowns), right (the one primary
 *  action). It measures itself and folds middle items into ⋯ from the
 *  lowest priority up, then merges filters into one button, then asks the
 *  left to compact (a segmented control becomes a dropdown) and the right
 *  to become an icon. The primary action never goes into ⋯. */
export function Toolbar({ left, items, right, filterCount = 0, class: cls = "" }: {
  left?: (compact: boolean) => ComponentChildren;
  items: ToolItem[];
  right?: (iconOnly: boolean) => ComponentChildren;
  /** How many filters are set, for the merged 筛选 · n button. */
  filterCount?: number;
  class?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const meas = useRef<HTMLDivElement>(null);
  // Level 0: everything; 1..n: that many middle items folded; then
  // merged filters, compact left, icon right.
  const [fold, setFold] = useState({ hidden: 0, merge: false, compact: false, icon: false });
  const sorted = [...items].sort((a, b) => a.priority - b.priority);

  useLayoutEffect(() => {
    const el = ref.current, m = meas.current;
    if (!el || !m) return;
    const fit = () => {
      const avail = el.clientWidth;
      const kids = [...m.children] as HTMLElement[];
      // The measuring row holds: left, left-compact, each item, ⋯, filter, right, right-icon.
      const wOf = (i: number) => kids[i]?.getBoundingClientRect().width ?? 0;
      const gap = 8;
      const L = wOf(0), Lc = wOf(1), more = wOf(2 + items.length), filt = wOf(3 + items.length), R = wOf(4 + items.length), Ri = wOf(5 + items.length);
      const itemW = (k: string) => wOf(2 + items.findIndex((x) => x.key === k));
      const total = (hidden: number, merge: boolean, compact: boolean, icon: boolean) => {
        const shown = sorted.slice(hidden);
        const filters = shown.filter((x) => x.filter);
        let mid = 0;
        if (merge && filters.length) mid += filt + gap;
        for (const x of shown) if (!(merge && x.filter)) mid += itemW(x.key) + gap;
        if (hidden > 0 || (merge && false)) mid += more + gap;
        return (compact ? Lc : L) + gap * 2 + mid + (icon ? Ri : R);
      };
      let best = { hidden: sorted.length, merge: true, compact: true, icon: true };
      search: for (const compact of [false, true]) for (const icon of [false, true]) for (const merge of [false, true]) for (let h = 0; h <= sorted.length; h++) {
        if (total(h, merge, compact, icon) <= avail) { best = { hidden: h, merge, compact, icon }; break search; }
      }
      // Prefer folding middle items before compacting the ends.
      setFold((cur) => (cur.hidden === best.hidden && cur.merge === best.merge && cur.compact === best.compact && cur.icon === best.icon ? cur : best));
    };
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    fit();
    return () => ro.disconnect();
  }, [items.map((x) => x.key + x.priority).join(), !!left, !!right]);

  const shown = sorted.slice(fold.hidden);
  const folded = sorted.slice(0, fold.hidden);
  const merged = fold.merge ? shown.filter((x) => x.filter) : [];
  const inline = shown.filter((x) => !merged.includes(x));
  const order = (xs: ToolItem[]) => items.filter((x) => xs.includes(x));
  return <div ref={ref} class={"tbar " + cls}>
    <div class="tb-left">{left?.(fold.compact)}</div>
    <div class="tb-mid">
      {merged.length > 0 && <FoldMenu label={t("Filter") + (filterCount ? " · " + filterCount : "")} icon="filter">{order(merged).map((x) => <div key={x.key} class="tb-menuitem">{x.menu ?? x.node}</div>)}</FoldMenu>}
      {order(inline).map((x) => <div key={x.key} class="tb-item">{x.node}</div>)}
      {folded.length > 0 && <FoldMenu label="" icon="more" aria={t("More")}>{order(folded).map((x) => <div key={x.key} class="tb-menuitem">{x.menu ?? x.node}</div>)}</FoldMenu>}
    </div>
    <div class="tb-right">{right?.(fold.icon)}</div>
    {/* Off-screen copies measure each part at its natural width. */}
    <div ref={meas} class="tb-measure" aria-hidden="true">
      <div>{left?.(false)}</div><div>{left?.(true)}</div>
      {items.map((x) => <div key={x.key}>{x.node}</div>)}
      <div><button class="btn sm"><Icon name="more" size={16} /></button></div>
      <div><button class="btn sm"><Icon name="filter" size={14} />{t("Filter")} · 9</button></div>
      <div>{right?.(false)}</div><div>{right?.(true)}</div>
    </div>
  </div>;
}

function FoldMenu({ label, icon, aria, children }: { label: string; icon: string; aria?: string; children: ComponentChildren }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  return <>
    <button ref={btn} class={"btn sm" + (open ? " on" : "")} aria-label={aria ?? label} title={aria ?? label} aria-expanded={open} onClick={() => setOpen(!open)}>
      <Icon name={icon} size={icon === "more" ? 16 : 14} />{label}
    </button>
    {open && <Floating anchor={btn.current} close={() => setOpen(false)}>{children}</Floating>}
  </>;
}

/** Floating: a glass layer under an anchor, closed by a click outside or
 *  Escape (clicks inside, e.g. on a dropdown's own menu, keep it). */
export function Floating({ anchor, close, children, width }: { anchor: HTMLElement | null; close: () => void; children: ComponentChildren; width?: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  useLayoutEffect(() => {
    if (!anchor) return;
    const r = anchor.getBoundingClientRect();
    const w = width ?? 260;
    setPos({ left: Math.max(8, Math.min(r.right - w, innerWidth - w - 8)), top: r.bottom + 6 });
    const down = (e: MouseEvent) => {
      const n = e.target as HTMLElement;
      if (ref.current?.contains(n) || anchor.contains(n) || n.closest?.(".ddmenu, .ddscrim")) return;
      close();
    };
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") close(); };
    addEventListener("mousedown", down); addEventListener("keydown", key);
    return () => { removeEventListener("mousedown", down); removeEventListener("keydown", key); };
  }, []);
  return createPortal(<div ref={ref} class="floating glass" style={pos ? { left: pos.left, top: pos.top, width: width ?? 260 } : { visibility: "hidden" }}>{children}</div>, document.body);
}

// ── Panels ─────────────────────────────────────────────────

/** usePanelWidth: a panel's width, dragged between min and max and
 *  remembered (localStorage paddock.panel.<id>). */
export function usePanelWidth(id: string, def: number, min: number, max: number) {
  const key = "paddock.panel." + id;
  const [w, setW] = useState(() => {
    const v = Number(localStorage.getItem(key));
    return v >= min && v <= max ? v : def;
  });
  const set = (v: number) => {
    const c = Math.round(Math.min(max, Math.max(min, v)));
    setW(c);
    localStorage.setItem(key, String(c));
  };
  return [w, set] as const;
}

/** Grip: the drag handle on a panel's edge. side says which edge. */
export function Grip({ width, set, side }: { width: number; set: (v: number) => void; side: "left" | "right" }) {
  const down = (e: PointerEvent) => {
    e.preventDefault();
    const x0 = e.clientX, w0 = width;
    const move = (ev: PointerEvent) => set(w0 + (side === "right" ? ev.clientX - x0 : x0 - ev.clientX));
    const up = () => { removeEventListener("pointermove", move); removeEventListener("pointerup", up); document.body.classList.remove("dragging"); };
    document.body.classList.add("dragging");
    addEventListener("pointermove", move); addEventListener("pointerup", up);
  };
  return <div class={"grip " + side} role="separator" aria-orientation="vertical" onPointerDown={down} onDblClick={() => localStorage.removeItem("")} />;
}

// ── Drawer ─────────────────────────────────────────────────

/** Drawer: the right panel when there is no room for it: slides over the
 *  content from the right, under a scrim; Esc or the scrim closes it. */
export function Drawer({ open, close, width = 360, label, left, children }: { open: boolean; close: () => void; width?: number; label: string; left?: boolean; children: ComponentChildren }) {
  useEffect(() => {
    if (!open) return;
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") close(); };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, [open]);
  if (!open) return null;
  return createPortal(<div class={"drawerscrim" + (left ? " left" : "")} onClick={(e) => { if (e.target === e.currentTarget) close(); }}>
    <aside class="drawer glass" style={{ width: Math.min(width, innerWidth - 48) }} aria-label={label}>{children}</aside>
  </div>, document.body);
}

// ── The top bar's drawer button ────────────────────────────

/** When a page's right panel is a drawer, the top bar shows a button for
 *  it (right_panel_open with the waiting count), left of search. A page
 *  publishes it with useTopDrawer; the top bar reads it. */
export type TopDrawer = { label: string; count?: number; open: () => void } | null;
let topDrawer: TopDrawer = null;
const tdSubs = new Set<() => void>();
export function setTopDrawer(d: TopDrawer) { topDrawer = d; tdSubs.forEach((f) => f()); }
export function useTopDrawer(): TopDrawer {
  const [, bump] = useState(0);
  useEffect(() => { const f = () => bump((n) => n + 1); tdSubs.add(f); return () => { tdSubs.delete(f); }; }, []);
  return topDrawer;
}
/** usePublishDrawer: publish this page's drawer while it is one. */
export function usePublishDrawer(on: boolean, label: string, count: number, open: () => void) {
  useEffect(() => {
    setTopDrawer(on ? { label, count, open } : null);
    return () => setTopDrawer(null);
  }, [on, label, count]);
}

// ── Space ──────────────────────────────────────────────────

/** useSpace: the width left of the sidebar, i.e. what the page's own
 *  panels share. Panels collapse by this, not by breakpoint alone
 *  (LAYOUT.md §0): a page docks a panel only when the content keeps 480. */
export function useSpace(): number {
  const measure = () => {
    const nav = document.querySelector(".navpanel:not(.over)") as HTMLElement | null;
    const left = nav ? nav.getBoundingClientRect().right : 0;
    return Math.round(innerWidth - left - 8);
  };
  const [w, setW] = useState(measure);
  useEffect(() => {
    const f = () => setW(measure());
    addEventListener("resize", f);
    const ro = new ResizeObserver(f);
    const nav = document.querySelector(".frame");
    if (nav) ro.observe(nav);
    const mo = new MutationObserver(f);
    if (nav) mo.observe(nav, { attributes: true, attributeFilter: ["class", "style"] });
    const id = setTimeout(f, 260); // after the sidebar's own transition
    return () => { removeEventListener("resize", f); ro.disconnect(); mo.disconnect(); clearTimeout(id); };
  }, []);
  return w;
}

/** The content area's minimum (LAYOUT.md §0). */
export const contentMin = 480;
export const gap = 8;
