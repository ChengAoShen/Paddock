// Shared pieces: icons, vendor logos, status, meters.

import type { ComponentChildren } from "preact";
import { lines } from "./lines";
import { statusLabel } from "./lib";
import { useState } from "preact/hooks";
import type { ModelInfo, QuotaWindow } from "./mygo";

// Official vendor and agent logos (LobeHub icons, the colored variant
// where one exists), the same files the native shell draws.
const logoFiles = import.meta.glob("../../shellicons/logos/*.svg", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const logos: Record<string, string> = {};
for (const [path, svg] of Object.entries(logoFiles)) {
  const key = path.split("/").pop()!.replace(/\.svg$/, "");
  logos[key] = svg.replace(/<title>.*?<\/title>/, "").replace(/ (width|height)="1em"/g, "");
}

export function Logo({ icon, name, size = 18, boxed }: { icon?: string; name?: string; size?: number; boxed?: boolean }) {
  const svg = icon ? logos[icon] : undefined;
  const style = { width: size, height: size, fontSize: size };
  if (!svg) {
    const letter = (name || icon || "?").trim().charAt(0).toUpperCase();
    return <span class="logo tile" style={style} title={name}>{letter}</span>;
  }
  const mono = svg.includes('fill="currentColor"');
  const inner = <span class={"logo" + (mono ? " mono-icon" : "")} style={{ ...style, display: "block" }} title={boxed ? undefined : name} dangerouslySetInnerHTML={{ __html: svg }} />;
  if (!boxed) return inner;
  const box = size + 14;
  return <span class="logo boxed" title={name} style={{ width: box, height: box, display: "inline-flex", alignItems: "center", justifyContent: "center", padding: 0, boxSizing: "border-box", flex: "none" }}>{inner}</span>;
}

const extra: Record<string, string> = {
  "chevron.right": `<path d="M9 5l7 7-7 7"/>`,
  "chevron.left": `<path d="M15 5l-7 7 7 7"/>`,
  "chevron.down": `<path d="M5 9l7 7 7-7"/>`,
  paperclip: `<path d="M20 11.5l-7.8 7.8a5 5 0 0 1-7-7L13 4.5a3.3 3.3 0 0 1 4.7 4.7l-7.8 7.8a1.7 1.7 0 0 1-2.4-2.4L14.8 7.3"/>`,
  "arrow.up": `<path d="M12 19V5M6 11l6-6 6 6"/>`,
  stop: `<rect x="6" y="6" width="12" height="12" rx="2"/>`,
  play: `<path d="M8 5.5v13l10-6.5z"/>`,
  check: `<path d="M5 12.5l4.5 4.5L19 7.5"/>`,
  wrench: `<path d="M14.5 6.5a4 4 0 0 0 5 5L12 19a2.1 2.1 0 0 1-3-3l7.5-7.5"/><path d="M14.5 6.5L17 4a4 4 0 0 1 3 3l-2.5 2.5"/>`,
  brain: `<path d="M9 4.5a3 3 0 0 0-3 3 3 3 0 0 0-2 5 3 3 0 0 0 2 5 3 3 0 0 0 6 .5V6a2 2 0 0 0-3-1.5zM15 4.5a3 3 0 0 1 3 3 3 3 0 0 1 2 5 3 3 0 0 1-2 5 3 3 0 0 1-6 .5"/>`,
  doc: `<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 16h6"/>`,
  image: `<rect x="3" y="5" width="18" height="14" rx="2"/><circle cx="8.5" cy="10" r="1.5"/><path d="M21 16l-5-5-9 8"/>`,
  code: `<path d="M8 7l-5 5 5 5M16 7l5 5-5 5"/>`,
  globe: `<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3.5 3 14.5 0 18M12 3c-3 3.5-3 14.5 0 18"/>`,
  qrcode: `<rect x="3.5" y="3.5" width="6" height="6" rx="1"/><rect x="14.5" y="3.5" width="6" height="6" rx="1"/><rect x="3.5" y="14.5" width="6" height="6" rx="1"/><path d="M14.5 14.5h2v2h-2zM18.5 18.5h2v2h-2zM18.5 14.5h2M14.5 18.5v2"/>`,
  folder: `<path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H9l2 2h8.5A1.5 1.5 0 0 1 21 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z"/>`,
  clock: `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`,
  sparkle: `<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"/>`,
  people: `<circle cx="9" cy="8" r="3"/><path d="M3.5 19a5.5 5.5 0 0 1 11 0"/><circle cx="17" cy="9" r="2.5"/><path d="M15.5 14.2A4.5 4.5 0 0 1 21 18.5"/>`,
  restore: `<path d="M4 12a8 8 0 1 0 2.4-5.7L4 8.5"/><path d="M4 4v4.5h4.5"/>`,
  bell: `<path d="M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15z"/><path d="M10 20.5a2 2 0 0 0 4 0"/>`,
  lock: `<rect x="5" y="10.5" width="14" height="10" rx="2"/><path d="M8 10.5V7.5a4 4 0 0 1 8 0v3"/>`,
  moon: `<path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"/>`,
  link: `<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>`,
};

export function Icon({ name, size = 15, class: cls = "" }: { name: string; size?: number; class?: string }) {
  const body = lines[name] ?? extra[name] ?? "";
  return <svg class={"ico " + cls} width={size} height={size} viewBox="0 0 24 24" dangerouslySetInnerHTML={{ __html: body }} />;
}

/** Status: a dot and its word, never color alone (CONCEPTS §4). */
export function Status({ status, label }: { status: string; label?: string }) {
  return <span class={"status " + status}><span class="dot" />{label ?? statusLabel[status] ?? status}</span>;
}

export function Bar({ pct, class: cls = "" }: { pct: number; class?: string }) {
  const p = Math.max(0, Math.min(100, pct));
  const tone = p >= 95 ? " full" : p >= 80 ? " warn" : "";
  return <div class={"bar " + cls + tone}><i style={{ width: p + "%" }} /></div>;
}

/** quotaPct is how much of an account's tightest window is used. */
export function tightest(ws: QuotaWindow[]): QuotaWindow | undefined {
  return ws.filter((w) => w.kind !== "balance").sort((a, b) => b.used_percent - a.used_percent)[0] ?? ws[0];
}

export function Empty({ title, children }: { title: string; children?: ComponentChildren }) {
  return <div class="empty"><div style={{ fontWeight: 600, color: "var(--text)", marginBottom: 4 }}>{title}</div>{children}</div>;
}

export function PageHead({ title, sub, children }: { title: string; sub?: ComponentChildren; children?: ComponentChildren }) {
  return <div class="pagehead">
    <div class="grow"><h1>{title}</h1>{sub && <div class="sub">{sub}</div>}</div>
    {children}
  </div>;
}

export function Notices({ list }: { list?: string[] }) {
  if (!list?.length) return null;
  return <div class="col gap4" style={{ marginBottom: 14 }}>
    {list.map((n) => <div class="notice" key={n}><Icon name="bolt" size={13} /><span>{n}</span></div>)}
  </div>;
}

export function Seg<T extends string>({ value, options, onChange }: { value: T; options: [T, string][]; onChange: (v: T) => void }) {
  return <div class="seg">{options.map(([v, l]) => <button key={v} class={v === value ? "on" : ""} onClick={() => onChange(v)}>{l}</button>)}</div>;
}

export function Toggle({ on, onChange }: { on: boolean; onChange: (v: boolean) => void }) {
  return <button role="switch" aria-checked={on} onClick={() => onChange(!on)}
    style={{ width: 34, height: 20, borderRadius: 10, border: 0, padding: 2, background: on ? "var(--accent)" : "var(--border-strong)", display: "inline-flex", justifyContent: on ? "flex-end" : "flex-start", flex: "none" }}>
    <span style={{ width: 16, height: 16, borderRadius: 8, background: on ? "var(--accent-fg)" : "#fff", boxShadow: "0 1px 2px rgba(0,0,0,.2)" }} />
  </button>;
}

/** Diff renders a unified diff. */
export function Diff({ text, max }: { text: string; max?: number }) {
  let rows = text.split("\n");
  if (rows.length && rows[rows.length - 1] === "") rows.pop();
  const cut = max && rows.length > max ? rows.length - max : 0;
  if (cut) rows = rows.slice(0, max);
  return <div class="diff">
    {rows.map((l, i) => {
      const c = l.startsWith("+++") || l.startsWith("---") || l.startsWith("diff ") || l.startsWith("index ") ? "file"
        : l.startsWith("@@") ? "hunk" : l.startsWith("+") ? "add" : l.startsWith("-") ? "del" : "";
      return <div key={i} class={c}>{l || " "}</div>;
    })}
    {cut > 0 && <div class="hunk">… {cut} more lines</div>}
  </div>;
}

/** ModelPicker chooses a model the gateway serves, or a group, with the
 *  vendor's logo. */
export function ModelPicker({ value, models, onChange, width = 220 }: { value: string; models: ModelInfo[]; onChange: (v: string) => void; width?: number }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const cur = models.find((m) => m.id === value);
  const list = models.filter((m) => !q || m.id.toLowerCase().includes(q.toLowerCase()));
  return <div style={{ position: "relative", width }}>
    <button class="input row" style={{ textAlign: "left", gap: 6 }} onClick={() => setOpen(!open)}>
      {value.startsWith("group/") ? <Icon name="arrow.triangle.branch" size={13} /> : <Logo icon={cur?.icon} name={value} size={14} />}
      <span class="mono nowrap grow" style={{ fontSize: 12 }}>{value || "Agent's own default"}</span>
      <Icon name="chevron.down" size={11} />
    </button>
    {open && <>
      <div style={{ position: "fixed", inset: 0, zIndex: 30 }} onClick={() => setOpen(false)} />
      <div class="card" style={{ position: "absolute", top: "calc(100% + 4px)", left: 0, width: Math.max(width, 260), zIndex: 31, padding: 4, boxShadow: "0 8px 30px rgba(0,0,0,.14)" }}>
        <input class="input" autoFocus placeholder="Search models" value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} style={{ marginBottom: 4 }} />
        <div style={{ maxHeight: 260, overflow: "auto" }}>
          <div class="row small" style={{ padding: "5px 8px", borderRadius: 6 }} onClick={() => { onChange(""); setOpen(false); }}><span class="faint">Agent's own default</span></div>
          {list.map((m) => <div key={m.id} class="row small" style={{ padding: "5px 8px", borderRadius: 6, background: m.id === value ? "var(--selected)" : undefined }}
            onClick={() => { onChange(m.id); setOpen(false); setQ(""); }}>
            {m.group ? <Icon name="arrow.triangle.branch" size={13} /> : <Logo icon={m.icon} name={m.id} size={14} />}
            <span class="mono nowrap">{m.id}</span>
          </div>)}
          {q && !list.some((m) => m.id === q) && <div class="row small" style={{ padding: "5px 8px" }} onClick={() => { onChange(q); setOpen(false); setQ(""); }}>Use <span class="mono">{q}</span></div>}
        </div>
      </div>
    </>}
  </div>;
}

/** The modes and efforts each agent program takes. */
export const agentModes: Record<string, [string, string][]> = {
  claude: [["default", "Ask"], ["acceptEdits", "Accept edits"], ["plan", "Plan only"], ["bypassPermissions", "Bypass"]],
  codex: [["read-only", "Read only"], ["auto", "Auto"], ["full-access", "Full access"]],
};
export const agentEfforts: Record<string, string[]> = {
  claude: ["low", "medium", "high"],
  codex: ["minimal", "low", "medium", "high"],
  opencode: ["low", "medium", "high"],
};
