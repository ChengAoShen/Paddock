// The command palette for phones and plain browsers; desktops use the
// shell's native one (⌘K).

import { useMemo, useState } from "preact/hooks";
import { useWorkspace, navigate } from "../lib";
import { Icon, Logo } from "../ui";
import { t as tr } from "../i18n";

interface Entry { group: string; title: string; hint?: string; icon?: string; sym?: string; run: () => void; }

export function Palette({ onClose }: { onClose: () => void }) {
  const w = useWorkspace();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const all = useMemo<Entry[]>(() => {
    const go = (p: string) => () => { navigate(p); onClose(); };
    const out: Entry[] = [
      { group: tr("Actions"), title: tr("New task"), sym: "plus", run: go("/new") },
      ...([["/board", "Team board", "square.grid.2x2"], ["/deliverables", "Deliverables", "photo.on.rectangle"], ["/quotas", "Subscriptions & quotas", "gauge"],
        ["/routing", "Routing & groups", "arrow.triangle.branch"], ["/agents", "Agent programs", "cpu"], ["/devices", "Devices", "laptopcomputer.and.iphone"],
        ["/library", "Library", "books.vertical"], ["/settings", "Settings", "gearshape"]] as const).map(([p, title, s]) => ({ group: tr("Go to"), title: tr(title), sym: s, run: go(p) })),
    ];
    for (const task of w?.tasks ?? []) if (task.lead) out.push({ group: tr("Tasks"), title: task.title, sym: "list.bullet", run: go("/session/" + task.lead) });
    for (const a of w?.agents ?? []) if (a.role !== "subagent") out.push({ group: tr("Sessions"), title: `${a.name} · ${a.program_name}`, hint: a.model, icon: a.icon, run: go("/session/" + a.id) });
    return out;
  }, [w]);
  const list = all.filter((e) => !q || (e.title + " " + (e.hint ?? "")).toLowerCase().includes(q.toLowerCase())).slice(0, 40);
  let last = "";
  return <>
    <div class="palette-back" onClick={onClose} />
    <div class="palette">
      <div class="row" style={{ padding: "4px 8px 8px", borderBottom: "1px solid var(--border)" }}>
        <Icon name="magnifyingglass" size={16} />
        <input autoFocus class="grow" style={{ border: 0, outline: 0, background: "transparent", fontSize: 15, height: 32 }} placeholder={tr("Search tasks, sessions and pages")} value={q}
          onInput={(e) => { setQ((e.target as HTMLInputElement).value); setSel(0); }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") { e.preventDefault(); setSel(Math.min(sel + 1, list.length - 1)); }
            else if (e.key === "ArrowUp") { e.preventDefault(); setSel(Math.max(sel - 1, 0)); }
            else if (e.key === "Enter") list[sel]?.run();
            else if (e.key === "Escape") onClose();
          }} />
      </div>
      <div style={{ maxHeight: "50vh", overflow: "auto", paddingTop: 4 }}>
        {list.map((e, i) => {
          const head = e.group !== last ? (last = e.group) : null;
          return <div key={i}>
            {head && <div class="label" style={{ padding: "8px 10px 4px" }}>{head}</div>}
            <div class="row" style={{ height: 32, padding: "0 10px", borderRadius: 8, background: i === sel ? "var(--selected)" : undefined }} onMouseEnter={() => setSel(i)} onClick={e.run}>
              {e.icon ? <Logo icon={e.icon} size={15} /> : <Icon name={e.sym ?? "chevron.right"} size={15} />}
              <span class="grow nowrap">{e.title}</span>{e.hint && <span class="faint tiny">{e.hint}</span>}
            </div>
          </div>;
        })}
        {list.length === 0 && <div class="empty">{tr("No matches")}</div>}
      </div>
    </div>
  </>;
}
