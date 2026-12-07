// A contrast audit of what the page shows, for design checks: every
// visible piece of text against what is behind it, composited down through
// its ancestors' translucent backgrounds (the glass and chip materials) to
// a backdrop — the desktop seen through the window, which the caller gives
// (black and white are the worst cases). WCAG 2: 4.5:1 for body text, 3:1
// for large text (24px, or 18.66px bold). Disabled controls and inactive
// (translucent) elements are exempt, as WCAG has it.
//
// Run from outside: __paddockAudit("#000000") → [{text, ratio, need, fg, bg, path}].

type RGBA = [number, number, number, number];

function parse(c: string): RGBA | null {
  const m = c.match(/rgba?\(([^)]+)\)/);
  if (m) {
    const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
    return [p[0], p[1], p[2], p.length > 3 ? p[3] : 1];
  }
  const s = c.match(/color\(srgb ([^)]+)\)/);
  if (s) {
    const p = s[1].split(/[ /]+/).filter(Boolean).map(Number);
    return [p[0] * 255, p[1] * 255, p[2] * 255, p.length > 3 ? p[3] : 1];
  }
  return null;
}

function over(top: RGBA, under: RGBA): RGBA {
  const a = top[3] + under[3] * (1 - top[3]);
  if (a === 0) return [0, 0, 0, 0];
  const mix = (i: number) => (top[i] * top[3] + under[i] * under[3] * (1 - top[3])) / a;
  return [mix(0), mix(1), mix(2), a];
}

function lum([r, g, b]: RGBA) {
  const f = (v: number) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

export function ratio(a: RGBA, b: RGBA) {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

const hex = (c: RGBA) => "#" + c.slice(0, 3).map((v) => Math.round(v).toString(16).padStart(2, "0")).join("");

function backgroundOf(el: Element, backdrop: RGBA): RGBA {
  const chain: RGBA[] = [];
  for (let e: Element | null = el; e; e = e.parentElement) {
    const bg = parse(getComputedStyle(e).backgroundColor);
    if (bg && bg[3] > 0) chain.push(bg);
  }
  let acc = backdrop;
  for (let i = chain.length - 1; i >= 0; i--) acc = over(chain[i], acc);
  return acc;
}

function inactive(el: Element) {
  for (let e: Element | null = el; e; e = e.parentElement) {
    if ((e as HTMLButtonElement).disabled) return true;
    if (parseFloat(getComputedStyle(e).opacity) < 0.95) return true;
  }
  return false;
}

function path(el: Element) {
  const parts: string[] = [];
  for (let e: Element | null = el; e && parts.length < 4; e = e.parentElement) {
    const cls = typeof e.className === "string" ? e.className.trim().split(/\s+/).slice(0, 2).join(".") : "";
    parts.unshift(e.tagName.toLowerCase() + (cls ? "." + cls : ""));
  }
  return parts.join(" > ");
}

export function audit(backdropHex = "#000000") {
  const b = backdropHex.replace("#", "");
  const backdrop: RGBA = [parseInt(b.slice(0, 2), 16), parseInt(b.slice(2, 4), 16), parseInt(b.slice(4, 6), 16), 1];
  const out: { text: string; ratio: number; need: number; fg: string; bg: string; path: string }[] = [];
  const seen = new Set<Element>();
  const check = (el: Element, text: string, colorCss: string) => {
    const st = getComputedStyle(el);
    const r = el.getBoundingClientRect();
    if (!r.width || !r.height || st.visibility === "hidden" || r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) return;
    if (inactive(el)) return;
    const bg = backgroundOf(el, backdrop);
    let fg = parse(colorCss);
    if (!fg) return;
    fg = over(fg, bg);
    const size = parseFloat(st.fontSize), bold = parseInt(st.fontWeight) >= 700;
    const need = size >= 24 || (bold && size >= 18.66) ? 3 : 4.5;
    const cr = ratio(fg, bg);
    if (cr < need) out.push({ text: text.slice(0, 60), ratio: Math.round(cr * 100) / 100, need, fg: hex(fg), bg: hex(bg), path: path(el) });
  };
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const text = n.textContent?.trim();
    const el = n.parentElement;
    if (!text || !el || seen.has(el) || el.closest("svg, script, style, .logo, .mark")) continue;
    seen.add(el);
    check(el, text, getComputedStyle(el).color);
  }
  document.querySelectorAll("input[placeholder], textarea[placeholder]").forEach((el) => {
    const i = el as HTMLInputElement;
    if (i.value) return;
    check(i, "placeholder: " + i.placeholder, getComputedStyle(i, "::placeholder").color);
  });
  return out.sort((x, y) => x.ratio - y.ratio);
}

(window as unknown as { __paddockAudit: typeof audit }).__paddockAudit = audit;
