// Shared pieces: icons, vendor logos, status, meters.

import type { ComponentChildren } from "preact";
import { iconMap } from "./icons";
import { drawings } from "./icons.gen";
import { statusLabel } from "./lib";
import { t } from "./i18n";
import { useState, useMemo } from "preact/hooks";
import type { ModelInfo, QuotaWindow } from "./mygo";

// Official vendor and agent logos (LobeHub icons, the colored variant
// where one exists), the same files the native shell draws.
const logoFiles = import.meta.glob("../../shellicons/logos/*.svg", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const logos: Record<string, string> = {};
for (const [path, svg] of Object.entries(logoFiles)) {
  const key = path.split("/").pop()!.replace(/\.svg$/, "");
  logos[key] = svg.replace(/<title>.*?<\/title>/, "").replace(/ (width|height)="1em"/g, "");
}

// Logos with gradients carry ids; the same logo many times on a page would
// share them, and WebKit then draws some blank. Each copy gets its own.
let logoSeq = 0;
function ownIds(svg: string, n: number) {
  if (!svg.includes(' id="')) return svg;
  return svg.replace(/ id="([^"]+)"/g, ` id="$1-${n}"`).replace(/url\(#([^)]+)\)/g, `url(#$1-${n})`).replace(/href="#([^"]+)"/g, `href="#$1-${n}"`);
}

export function Logo({ icon, name, size = 18, boxed }: { icon?: string; name?: string; size?: number; boxed?: boolean }) {
  const n = useMemo(() => ++logoSeq, []);
  const raw = icon ? logos[icon] : undefined;
  const svg = useMemo(() => raw && ownIds(raw, n), [raw, n]);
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

/** Icon draws a Material Symbol (Rounded) by its meaning (icons.ts).
 *  Weight 400 by default, 300 at small sizes (next to small text), the
 *  filled variant when on. */
export function Icon({ name, size = 15, class: cls = "", weight }: { name: string; size?: number; class?: string; weight?: "regular" | "light" | "fill" }) {
  const d = drawings[iconMap[name] ?? name];
  const w = weight ?? (size <= 13 ? "light" : "regular");
  const svg = d ? d[w] : "";
  // Material Symbols leave a margin inside their box, so the box is larger
  // than the size asked for, which callers give as the glyph's size: the
  // default 15 shows at 18px, 16 at 20px.
  const px = Math.round(size * 1.22);
  return <span class={"ico " + cls} style={{ width: px, height: px, margin: (size - px) / 2 + "px" }} aria-hidden="true" dangerouslySetInnerHTML={{ __html: svg }} />;
}

/** Status: a dot and its word, never color alone (CONCEPTS §4). */
export function Status({ status, label }: { status: string; label?: string }) {
  return <span class={"status " + status}><span class="dot" />{label ?? t(statusLabel[status] ?? status)}</span>;
}

/** Bar is a meter: for a quota, high is a warning (orange, then red); for
 *  progress, full is done (green). */
export function Bar({ pct, class: cls = "", progress }: { pct: number; class?: string; progress?: boolean }) {
  const p = Math.max(0, Math.min(100, pct));
  const tone = progress ? (p >= 100 ? " done" : "") : p >= 95 ? " full" : p >= 80 ? " warn" : "";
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
    {cut > 0 && <div class="hunk">{t("… {0} more lines", cut)}</div>}
  </div>;
}

/** ModelPicker chooses a model the gateway serves, or a group, with the
 *  vendor's logo. */
export function ModelPicker({ value, models, onChange, width = 220, none }: { value: string; models: ModelInfo[]; onChange: (v: string) => void; width?: number; none?: string }) {
  const noneLabel = none ?? t("Agent's own default");
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const cur = models.find((m) => m.id === value);
  const list = models.filter((m) => !q || m.id.toLowerCase().includes(q.toLowerCase()));
  return <div style={{ position: "relative", width }}>
    <button class="input row" style={{ textAlign: "left", gap: 6 }} onClick={() => setOpen(!open)}>
      {value.startsWith("group/") ? <Icon name="arrow.triangle.branch" size={13} /> : <Logo icon={cur?.icon} name={value} size={14} />}
      <span class="mono nowrap grow" style={{ fontSize: 12 }}>{value || noneLabel}</span>
      <Icon name="chevron.down" size={11} />
    </button>
    {open && <>
      <div style={{ position: "fixed", inset: 0, zIndex: 30 }} onClick={() => setOpen(false)} />
      <div class="card" style={{ position: "absolute", top: "calc(100% + 4px)", left: 0, width: Math.max(width, 260), zIndex: 31, padding: 4, boxShadow: "0 8px 30px rgba(0,0,0,.14)" }}>
        <input class="input" autoFocus placeholder={t("Search models")} value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} style={{ marginBottom: 4 }} />
        <div style={{ maxHeight: 260, overflow: "auto" }}>
          <div class="row small" style={{ padding: "5px 8px", borderRadius: 6 }} onClick={() => { onChange(""); setOpen(false); }}><span class="faint">{noneLabel}</span></div>
          {list.map((m) => <div key={m.id} class="row small" style={{ padding: "5px 8px", borderRadius: 6, background: m.id === value ? "var(--selected)" : undefined }}
            onClick={() => { onChange(m.id); setOpen(false); setQ(""); }}>
            {m.group ? <Icon name="arrow.triangle.branch" size={13} /> : <Logo icon={m.icon} name={m.id} size={14} />}
            <span class="mono nowrap">{m.id}</span>
          </div>)}
          {q && !list.some((m) => m.id === q) && <div class="row small" style={{ padding: "5px 8px" }} onClick={() => { onChange(q); setOpen(false); setQ(""); }}>{tj("Use {0}", <span class="mono">{q}</span>)}</div>}
        </div>
      </div>
    </>}
  </div>;
}

/** tj is t for JSX: it fills {0}, {1}… with elements, so markup can sit
 *  inside a translated sentence. */
export function tj(s: string, ...args: ComponentChildren[]): ComponentChildren[] {
  return t(s).split(/\{(\d+)\}/).map((part, i) => (i % 2 ? args[+part] : part));
}

/** The modes and efforts each agent program takes (labels go through t()
 *  where they are shown). */
export const agentModes: Record<string, [string, string][]> = {
  claude: [["default", "Ask"], ["acceptEdits", "Accept edits"], ["plan", "Plan only"], ["bypassPermissions", "Bypass"]],
  codex: [["read-only", "Read only"], ["auto", "Auto"], ["full-access", "Full access"]],
};
export const agentEfforts: Record<string, string[]> = {
  claude: ["low", "medium", "high"],
  codex: ["minimal", "low", "medium", "high"],
  opencode: ["low", "medium", "high"],
};

/** Vendor colors, for progress and quota bars (the mockups' marks). */
const vendorColors: Record<string, string> = {
  claude: "#d97757", claudecode: "#d97757", anthropic: "#d97757", openai: "#10a37f", codex: "#10a37f", chatgpt: "#10a37f",
  gemini: "#4c7cf3", geminicli: "#4c7cf3", antigravity: "#4c7cf3", google: "#4c7cf3", githubcopilot: "#24292f", copilot: "#24292f",
  zhipu: "#3859ff", zai: "#3859ff", glm: "#3859ff", minimax: "#e8336e", hunyuan: "#0052d9", kimi: "#111111", moonshot: "#111111",
  volcengine: "#3c6df0", doubao: "#3c6df0", deepseek: "#4d6bfe", qwen: "#615ced", bailian: "#615ced", opencode: "#6e6e73",
  xai: "#111111", grok: "#111111", mistral: "#fa520f", openrouter: "#6467f2", ollama: "#111111", stepfun: "#005aff",
};
export function vendorColor(icon?: string, fallback = "var(--accent)") {
  return (icon && vendorColors[icon.toLowerCase()]) || fallback;
}

/** Mark is the mockups' agent mark — a rounded tile — with the vendor's
 *  official logo in it. */
export function Mark({ icon, name, size = 26 }: { icon?: string; name?: string; size?: number }) {
  return <span class="mark" style={{ width: size, height: size, borderRadius: Math.round(size * 0.3) }} title={name}>
    <Logo icon={icon} name={name} size={Math.round(size * 0.62)} />
  </span>;
}
