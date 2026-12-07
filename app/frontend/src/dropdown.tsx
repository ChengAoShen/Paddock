// Dropdown: the one glass menu for choosing from a list (CONCEPTS.md §3,
// 按钮布局). Segmented pills are for two to four short options; anything
// longer, or any list that comes from data (projects, machines, vendors,
// models, accounts, sort, group-by, status), is a Dropdown. It searches when
// there are more than eight options, says "已选 3 项" when several are
// chosen, and opens as a bottom sheet on phones.

import { createPortal } from "preact/compat";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { isPhone } from "./lib";
import { Icon } from "./ui";
import { t } from "./i18n";
import "./dropdown.css";

export type Option = { value: string; label: string; icon?: ComponentChildren; hint?: string };

type Props = {
  /** What is chosen: a value, or values when multi. */
  value: string | string[];
  options: Option[];
  onChange: (v: string | string[]) => void;
  /** Shown before the choice in the button, e.g. "项目". */
  label?: string;
  /** The button's text when nothing is chosen (multi) or the value is "". */
  placeholder?: string;
  multi?: boolean;
  /** Menu on the right edge of the button. */
  align?: "start" | "end";
  size?: "sm" | "md";
  disabled?: boolean;
  title?: string;
  class?: string;
  /** An icon before the choice (e.g. a mode's), kept when the text hides. */
  icon?: string;
};

export function Dropdown(p: Props) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const chosen = Array.isArray(p.value) ? p.value : p.value ? [p.value] : [];
  const names = chosen.map((v) => p.options.find((o) => o.value === v)?.label ?? v);
  const text = p.multi
    ? chosen.length === 0 ? (p.placeholder ?? t("All")) : chosen.length === 1 ? names[0] : t("{0} selected", chosen.length)
    : names[0] ?? p.placeholder ?? t("All");
  return <>
    <button ref={btn} type="button" class={"dd frost" + (p.size === "sm" ? " sm" : "") + (open ? " open" : "") + (chosen.length && p.multi ? " set" : "") + (p.class ? " " + p.class : "")}
      aria-haspopup="listbox" aria-expanded={open} disabled={p.disabled} title={p.title ?? (names.length > 1 ? names.join(", ") : undefined)}
      onClick={() => setOpen(!open)}>
      {p.icon && <Icon name={p.icon} size={13} />}
      {p.label && <span class="ddlabel">{p.label}</span>}
      <span class="ddval">{text}</span>
      <Icon name="chevron.down" size={12} />
    </button>
    {open && <Menu {...p} chosen={chosen} anchor={btn.current} close={() => { setOpen(false); btn.current?.focus(); }} />}
  </>;
}

function Menu(p: Props & { chosen: string[]; anchor: HTMLElement | null; close: () => void }) {
  const [q, setQ] = useState("");
  const [at, setAt] = useState(0);
  const [pos, setPos] = useState<{ left: number; top: number; minWidth: number; maxHeight: number } | null>(null);
  const ref = useRef<HTMLDivElement>(null);
  const sheet = isPhone();
  const search = p.options.length > 8;
  const list = q ? p.options.filter((o) => (o.label + " " + o.value + " " + (o.hint ?? "")).toLowerCase().includes(q.toLowerCase())) : p.options;

  useLayoutEffect(() => {
    if (sheet || !p.anchor) return;
    const r = p.anchor.getBoundingClientRect();
    const below = innerHeight - r.bottom - 12;
    const w = Math.max(r.width, 200);
    const left = p.align === "end" ? Math.max(8, r.right - w) : Math.min(r.left, innerWidth - w - 8);
    setPos({ left, top: r.bottom + 6, minWidth: w, maxHeight: Math.max(180, below) });
  }, []);
  useEffect(() => {
    const down = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node) && !p.anchor?.contains(e.target as Node)) p.close();
    };
    addEventListener("mousedown", down);
    return () => removeEventListener("mousedown", down);
  }, []);

  const pick = (v: string) => {
    if (p.multi) {
      const next = p.chosen.includes(v) ? p.chosen.filter((x) => x !== v) : [...p.chosen, v];
      p.onChange(next);
    } else {
      p.onChange(v);
      p.close();
    }
  };
  const key = (e: KeyboardEvent) => {
    if (e.key === "Escape") { e.preventDefault(); p.close(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); setAt(Math.min(list.length - 1, at + 1)); }
    else if (e.key === "ArrowUp") { e.preventDefault(); setAt(Math.max(0, at - 1)); }
    else if (e.key === "Enter" && list[at]) { e.preventDefault(); pick(list[at].value); }
  };
  useEffect(() => { ref.current?.querySelector<HTMLElement>(search ? "input" : "[role=option]")?.focus(); }, [pos]);

  const body = <div ref={ref} class={"ddmenu glass" + (sheet ? " sheet" : "")} role="listbox" aria-multiselectable={p.multi} onKeyDown={key}
    style={sheet ? undefined : pos ? { left: pos.left, top: pos.top, minWidth: pos.minWidth, maxHeight: pos.maxHeight } : { visibility: "hidden" }}>
    {sheet && <div class="ddgrab" />}
    {sheet && p.label && <div class="ddtitle">{p.label}</div>}
    {search && <div class="ddsearch"><Icon name="search" size={13} />
      <input value={q} placeholder={t("Search")} aria-label={t("Search")} onInput={(e) => { setQ(e.currentTarget.value); setAt(0); }} /></div>}
    <div class="ddlist">
      {list.length === 0 && <div class="ddempty">{t("No matches")}</div>}
      {list.map((o, i) => {
        const on = p.chosen.includes(o.value) || (!p.multi && !p.chosen.length && o.value === "");
        return <div key={o.value} role="option" tabIndex={-1} aria-selected={on} class={"ddopt" + (i === at ? " at" : "") + (on ? " on" : "")}
          onMouseEnter={() => setAt(i)} onClick={() => pick(o.value)} title={o.hint}>
          {p.multi ? <span class={"ddbox" + (on ? " on" : "")}>{on && <Icon name="check" size={11} />}</span> : <span class="ddcheck">{on && <Icon name="check" size={13} />}</span>}
          {o.icon}
          <span class="ddname">{o.label}</span>
        </div>;
      })}
    </div>
    {p.multi && p.chosen.length > 0 && <div class="ddfoot"><button class="btn xs" onClick={() => p.onChange([])}>{t("Clear")}</button>{sheet && <button class="btn xs primary" onClick={p.close}>{t("Done")}</button>}</div>}
  </div>;
  return createPortal(sheet ? <div class="ddscrim" onClick={(e) => { if (e.target === e.currentTarget) p.close(); }}>{body}</div> : body, document.body);
}
