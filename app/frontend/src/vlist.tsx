// Virtualized lists and released media (CONCEPTS.md §13.5): a long list
// renders only the rows near the viewport, and images, PDFs and frames
// let go of their memory when they scroll far away or the window hides.
//
//   <VList items={rows} rowHeight={56} getKey={(r) => r.id} render={(r) => <Row r={r} />} />
//
// VList scrolls with the nearest scrolling ancestor (the page's .scroll),
// so it drops into an existing page without changing its layout; rows
// sit between two spacers, which also works inside a <table> (as="tbody").

import { Fragment, type ComponentChildren, type JSX } from "preact";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";

type Height<T> = number | ((item: T, index: number) => number);

export interface VListProps<T> {
  items: readonly T[];
  /** Row height in px: one for all rows, or per row. Rows should keep it
   *  (fixed heights, nowrap text); the list does not measure them. */
  rowHeight: Height<T>;
  render: (item: T, index: number) => ComponentChildren;
  getKey: (item: T, index: number) => string | number;
  /** Rows rendered beyond the viewport on each side. */
  overscan?: number;
  /** "div" (default) or "tbody" for table rows. */
  as?: "div" | "tbody";
  class?: string;
  style?: JSX.CSSProperties;
}

/** scrollParent is the nearest ancestor that scrolls vertically (one
 *  with overflow: auto that only scrolls sideways, as a table's card,
 *  is passed over), or null for the document. */
function scrollParent(el: HTMLElement | null): HTMLElement | null {
  let first: HTMLElement | null = null;
  for (let e = el?.parentElement; e; e = e.parentElement) {
    const o = getComputedStyle(e).overflowY;
    if (o === "auto" || o === "scroll" || o === "overlay") {
      if (e.scrollHeight > e.clientHeight + 1) return e;
      first ??= e;
    }
  }
  return first;
}

/** visibleRange finds the rows [start, end) overlapping [top, bottom). */
export function visibleRange(offsets: number[], top: number, bottom: number, overscan: number) {
  const n = offsets.length - 1;
  let lo = 0, hi = n;
  while (lo < hi) { const mid = (lo + hi) >> 1; if (offsets[mid + 1] <= top) lo = mid + 1; else hi = mid; }
  let end = lo;
  while (end < n && offsets[end] < bottom) end++;
  return [Math.max(0, lo - overscan), Math.min(n, end + overscan)] as const;
}

export function VList<T>({ items, rowHeight, render, getKey, overscan = 6, as = "div", class: cls, style }: VListProps<T>) {
  const ref = useRef<HTMLElement>(null);
  const [view, setView] = useState({ top: 0, height: typeof innerHeight === "number" ? innerHeight : 800 });

  // offsets[i] is where row i starts; offsets[n] is the total height.
  const offsets = useMemo(() => {
    const o = new Array<number>(items.length + 1);
    o[0] = 0;
    for (let i = 0; i < items.length; i++) o[i + 1] = o[i] + (typeof rowHeight === "number" ? rowHeight : rowHeight(items[i], i));
    return o;
  }, [items, rowHeight]);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const sp = scrollParent(el);
    const target: HTMLElement | Window = sp ?? window;
    let frame = 0;
    const measure = () => {
      frame = 0;
      const box = el.getBoundingClientRect();
      const port = sp ? sp.getBoundingClientRect() : { top: 0, height: innerHeight };
      // The list's own coordinates: how far its top is above the viewport.
      const top = port.top - box.top;
      setView((v) => (Math.abs(v.top - top) < 1 && v.height === port.height ? v : { top, height: port.height }));
    };
    const onScroll = () => { if (!frame) frame = requestAnimationFrame(measure); };
    measure();
    target.addEventListener("scroll", onScroll, { passive: true });
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(onScroll) : null;
    ro?.observe(sp ?? document.documentElement);
    return () => {
      target.removeEventListener("scroll", onScroll);
      ro?.disconnect();
      if (frame) cancelAnimationFrame(frame);
    };
    // Look for the scroller again once the list outgrows the window: a
    // short list may not make its page scroll yet.
  }, [offsets[items.length] > innerHeight]);

  const [start, end] = visibleRange(offsets, view.top, view.top + view.height, overscan);
  const before = offsets[start], after = offsets[items.length] - offsets[end];
  const rows: ComponentChildren[] = [];
  for (let i = start; i < end; i++) rows.push(<Fragment key={getKey(items[i], i)}>{render(items[i], i)}</Fragment>);

  if (as === "tbody") {
    return <tbody ref={ref as preact.Ref<HTMLTableSectionElement>} class={cls} style={style}>
      {before > 0 && <tr aria-hidden="true" style={{ height: before + "px" }}><td colSpan={99} style={{ padding: 0, border: 0 }} /></tr>}
      {rows}
      {after > 0 && <tr aria-hidden="true" style={{ height: after + "px" }}><td colSpan={99} style={{ padding: 0, border: 0 }} /></tr>}
    </tbody>;
  }
  return <div ref={ref as preact.Ref<HTMLDivElement>} class={cls} style={style}>
    {before > 0 && <div aria-hidden="true" style={{ height: before + "px" }} />}
    {rows}
    {after > 0 && <div aria-hidden="true" style={{ height: after + "px" }} />}
  </div>;
}

// ── Visibility ─────────────────────────────────────────────

let hiddenNow = typeof document !== "undefined" && document.visibilityState === "hidden";
const hiddenSubs = new Set<(h: boolean) => void>();
if (typeof document !== "undefined") {
  // One listener for the app, however many components ask.
  document.addEventListener("visibilitychange", () => {
    hiddenNow = document.visibilityState === "hidden";
    hiddenSubs.forEach((f) => f(hiddenNow));
  });
}

// Away: the window hidden or not in front. WebKit then runs no rendering
// updates, and its animation timeline lets go of what it animated only in
// one: every element that ran an animation while the window was away is
// kept, even after it left the page (measured in a background window, each
// visit to the board kept its whole canvas, about 3 MB). So animations
// stop while away (html.away, styles.css), as nobody sees them then.
let awayNow = false;
const awaySubs = new Set<(a: boolean) => void>();
if (typeof document !== "undefined") {
  const sync = () => {
    const a = document.visibilityState === "hidden" || !document.hasFocus();
    if (a === awayNow) return;
    awayNow = a;
    document.documentElement.classList.toggle("away", a);
    awaySubs.forEach((f) => f(a));
  };
  addEventListener("focus", sync);
  addEventListener("blur", sync);
  document.addEventListener("visibilitychange", sync);
  awayNow = !(document.visibilityState === "hidden" || !document.hasFocus()); // the opposite: sync applies it
  sync();
}

/** useAway is true while the window is hidden or not in front. */
/** isAway: the window is hidden or not focused, right now. */
export const isAway = () => awayNow;

export function useAway() {
  const [away, setAway] = useState(awayNow);
  useEffect(() => { awaySubs.add(setAway); return () => { awaySubs.delete(setAway); }; }, []);
  return away;
}

/** usePageHidden is true while the window is hidden (minimized, another
 *  tab, the phone app in the background). */
export function usePageHidden() {
  const [hidden, setHidden] = useState(hiddenNow);
  useEffect(() => { hiddenSubs.add(setHidden); return () => { hiddenSubs.delete(setHidden); }; }, []);
  return hidden;
}

/** useNear reports whether the element is within margin of the viewport
 *  of its scroller. Before the first observation it says false. */
export function useNear<E extends Element>(margin = "600px") {
  const ref = useRef<E>(null);
  const [near, setNear] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof IntersectionObserver !== "function") { setNear(true); return; }
    const io = new IntersectionObserver((es) => setNear(es[es.length - 1].isIntersecting), { rootMargin: margin });
    io.observe(el);
    return () => io.disconnect();
  }, [margin]);
  return [ref, near] as const;
}

/** LazyImg loads its image only near the viewport and while the window
 *  shows, and drops it (src removed, so WebKit can free the decoded
 *  bitmap) when it moves far away. The box keeps its size meanwhile. */
export function LazyImg({ src, alt = "", class: cls, style, margin }: { src: string; alt?: string; class?: string; style?: JSX.CSSProperties; margin?: string }) {
  const [ref, near] = useNear<HTMLSpanElement>(margin);
  const hidden = usePageHidden();
  const on = near && !hidden;
  return <span ref={ref} class={cls} style={{ display: "block", width: "100%", height: "100%", ...style }}>
    {on && <img src={src} alt={alt} style={{ width: "100%", height: "100%", objectFit: "cover" }} />}
  </span>;
}

/** releaseCanvas frees a canvas's backing store now rather than at GC
 *  (WebKit keeps it while the element lives). */
export function releaseCanvas(c: HTMLCanvasElement) {
  c.width = 0;
  c.height = 0;
}
