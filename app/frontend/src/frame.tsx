// The desktop frame of the mockups (design/mockups/Main.dc.html): a glass
// top bar with the window's controls, a search field and New task; a glass
// navigation panel inset from the window's edges; and the stage where each
// page lays out its own glass panels.

import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Shell } from "./mygo";
import { useWorkspace, useRoute, navigate, usePagesStatus, inShell, platform, errText, canGoBack, canGoForward, goBack, goForward, can } from "./lib";
import { t } from "./i18n";
import { roleName } from "./pages/board";
import { Icon, Mark } from "./ui";
import { TreeBadges } from "./workflows";
import { NodeMenuButton, SplitLink, RoleName, useHoverCard } from "./treeops";
import type { Agent, Workspace } from "./mygo";
import { useBreakpoint, atLeast, usePanelWidth, Grip, Floating, useTopDrawer, type BP } from "./layout";

/** Every desktop page has the navigation panel (CONCEPTS.md §3, LAYOUT.md
 *  §0): expanded at W and S (the person may collapse it to the rail, ⌘⌥S),
 *  the icon rail at C, hidden at N with the toggle showing it over the
 *  content. Its width is dragged between 180 and 320 and kept. */
export function hasNav(_head: string) { return true; }

const navKey = "paddock.nav";
let collapsed = localStorage.getItem(navKey) === "rail";
let overlay = false; // the sidebar shown over the content (N), or expanded over it (C)
const navSubs = new Set<() => void>();
const bumpNav = () => navSubs.forEach((f) => f());

export function toggleNav() {
  const bp = document.documentElement.dataset.bp as BP;
  if (bp === "C" || bp === "N") overlay = !overlay;
  else { collapsed = !collapsed; localStorage.setItem(navKey, collapsed ? "rail" : "full"); }
  bumpNav();
}

/** CrumbFold: at C only the last level shows; the earlier ones sit behind
 *  "…", a menu. */
function CrumbFold({ parts }: { parts: { label: string; to?: string; icon?: ComponentChildren }[] }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const last = parts[parts.length - 1];
  return <nav class="crumbs" aria-label={t("Location")}>
    <span class="crumb"><button ref={btn} class="crumbmore" aria-label={t("Location")} aria-expanded={open} onClick={() => setOpen(!open)}>…</button></span>
    <span class="crumb"><Icon name="chevron.right" size={12} class="sep" /><span class="cur" title={last.label}>{last.icon}{mid(last.label, 32)}</span></span>
    {open && <Floating anchor={btn.current} close={() => setOpen(false)} width={260}>
      {parts.slice(0, -1).map((p, i) => <button key={i} class="ddopt" onClick={() => { setOpen(false); p.to && navigate(p.to); }}><span class="ddname">{p.label}</span></button>)}
    </Floating>}
  </nav>;
}

function BackButton() {
  useRoute();
  return <div class="navbtns frost"><button disabled={!canGoBack()} onClick={goBack} title={t("Back") + " (⌘[)"} aria-label={t("Back")}><Icon name="chevron.left" size={15} /></button></div>;
}

type NavState = { collapsed: boolean; narrow: boolean; rail: boolean; hidden: boolean; overlay: boolean; bp: BP };

function useNavState(): NavState {
  const [, bump] = useState(0);
  const bp = useBreakpoint();
  useEffect(() => {
    const f = () => bump((n) => n + 1);
    navSubs.add(f);
    return () => { navSubs.delete(f); };
  }, []);
  useEffect(() => { overlay = false; bumpNav(); }, [bp]);
  const hidden = bp === "N" && !overlay;
  const rail = !overlay && (bp === "C" || (atLeast(bp, "S") && collapsed));
  return { collapsed, narrow: !atLeast(bp, "S"), rail, hidden, overlay, bp };
}

export function Frame({ head, onSearch, children }: { head: string; onSearch: () => void; children: ComponentChildren }) {
  const nav = useNavState();
  const [navW, setNavW] = usePanelWidth("nav", 220, 180, 320);
  // Over the content (C expanded, N shown) the stage keeps its place.
  const cls = nav.hidden || (nav.overlay && nav.bp === "N") ? " navhidden" : nav.rail || (nav.overlay && nav.bp === "C") ? " rail" : "";
  return <div class={"frame withnav" + cls} style={{ "--nav-w": navW + "px" } as preact.JSX.CSSProperties}>
    <TopBar head={head} onSearch={onSearch} nav={nav} />
    {!nav.hidden && <NavPanel head={head} rail={nav.rail} over={nav.overlay} grip={!nav.rail ? <Grip width={navW} set={setNavW} side="right" /> : null} />}
    {nav.overlay && <div class="navscrim" onClick={toggleNav} />}
    {children}
  </div>;
}

/** The menu button of Windows and Linux, whose hidden title bar leaves no
 *  room for a menu bar: it pops the app's menu up under itself. */
function MenuButton() {
  if (!inShell || (platform.os !== "windows" && platform.os !== "linux")) return null;
  return <button class="menubtn" aria-label={t("Menu")} title={t("Menu") + " (Alt)"} aria-haspopup="menu"
    onClick={(e) => { const r = (e.currentTarget as HTMLElement).getBoundingClientRect(); Shell.showAppMenu(Math.round(r.left), Math.round(r.bottom + 4)); }}>
    <Icon name="line.3.horizontal" size={16} /></button>;
}

/** The sidebar button: collapse to the rail, or expand. */
function NavToggle({ nav }: { nav: NavState }) {
  const shown = !nav.rail && !nav.hidden;
  const label = shown ? t("Hide sidebar") : t("Show sidebar");
  return <button class="navtoggle frost" onClick={toggleNav} title={label + " (⌥⌘S)"} aria-label={label} aria-pressed={shown}>
    <Icon name="sidebar.left" size={16} />
  </button>;
}

const pageTitles: Record<string, string> = {
  board: "Team board", sessions: "Conversations", quotas: "Subscriptions & quotas", routing: "Routing & groups",
  deliverables: "Deliverables", agents: "Agent programs", library: "Library", devices: "Devices", settings: "Settings", new: "Start agents in a project",
  terminal: "Terminal", onboarding: "Welcome", session: "Session",
};

/** NavButtons: back and forward, one capsule of glass, as Finder's. */
function NavButtons() {
  useRoute(); // re-render as the history moves
  return <div class="navbtns frost" role="group" aria-label={t("Navigation")}>
    <button disabled={!canGoBack()} onClick={goBack} title={t("Back") + " (⌘[)"} aria-label={t("Back")}><Icon name="chevron.left" size={15} /></button>
    <button disabled={!canGoForward()} onClick={goForward} title={t("Forward") + " (⌘])"} aria-label={t("Forward")}><Icon name="chevron.right" size={15} /></button>
  </div>;
}

/** The title: where you are, as a breadcrumb. */
// mid shortens a long label in the middle, keeping both ends readable.
function mid(s: string, max = 28) {
  const cs = [...s];
  if (cs.length <= max) return s;
  const head = Math.ceil((max - 1) * 0.6);
  return cs.slice(0, head).join("") + "…" + cs.slice(cs.length - (max - 1 - head)).join("");
}

function Crumb({ parts }: { parts: { label: string; to?: string; icon?: ComponentChildren }[] }) {
  return <nav class="crumbs" aria-label={t("Location")}>
    {parts.map((p, i) => {
      const last = i === parts.length - 1;
      const label = mid(p.label, last ? 32 : 22);
      return <span key={i} class="crumb">
        {i > 0 && <Icon name="chevron.right" size={12} class="sep" />}
        {p.to && !last ? <a href={"#" + p.to} title={p.label} onClick={(e) => { e.preventDefault(); navigate(p.to!); }}>{p.icon}{label}</a>
          : <span class="cur" title={p.label} aria-current="location">{p.icon}{label}</span>}
      </span>;
    })}
  </nav>;
}


// TopBar: navigation and location only (CONCEPTS.md §3 窗口结构). Back
// and forward, where you are, and one search entry at the far right; the
// rest is empty space that drags the window. Controls that act on content
// live in the panel they act on.
function TopBar({ head, onSearch, nav }: { head: string; onSearch: () => void; nav: NavState }) {
  const w = useWorkspace();
  const r = useRoute();
  const base = { label: t(pageTitles[head] ?? "Paddock"), to: "/" + head };
  let crumbs: { label: string; to?: string; icon?: ComponentChildren }[] = [base];
  let scope = w?.agents ?? [];
  let machine = "";
  if (head === "session" && w) {
    const a = w.agents.find((x) => x.id === r.parts[1]);
    const task = a && w.tasks.find((x) => x.id === a.task_id);
    const proj = task && w.projects.find((p) => p.id === task.project_id);
    crumbs = [
      ...(proj ? [{ label: proj.name, to: "/board?project=" + proj.id }] : [{ label: t("Team board"), to: "/board" }]),
      ...(task ? [{ label: task.title, to: task.lead && task.lead !== a?.id ? "/session/" + task.lead : "/board?task=" + task.id }] : []),
      ...(a ? [{ label: roleName(a) || a.program_name, icon: <Mark icon={a.icon} name={a.program_name} size={16} /> }] : []),
    ];
    scope = task ? w.agents.filter((x) => x.task_id === task.id) : [];
    machine = a ? (a.device && a.device !== w.hub.name ? a.device : t("This machine")) : "";
  } else if (head === "board" && w) {
    const ids = (r.query.get("project") ?? "").split(",").filter(Boolean);
    if (ids.length === 1) crumbs.push({ label: w.projects.find((p) => p.id === ids[0])?.name ?? ids[0] });
    else if (ids.length > 1) crumbs.push({ label: t("{0} projects", ids.length) });
    if (ids.length) scope = w.agents.filter((a) => ids.includes(projectOf(w, a)));
  } else if (head === "deliverables" && r.parts[1]) {
    const d = w?.deliverables.find((x) => x.id === r.parts[1]);
    if (d) crumbs.push({ label: d.title });
  }
  const bp = nav.bp;
  const drawer = useTopDrawer();
  const showCounts = (head === "board" || head === "session") && atLeast(bp, "C");
  // C: only the last level, the rest behind "…"; N: the page's name.
  if (bp === "N") crumbs = [crumbs[crumbs.length - 1]];
  const running = scope.filter((a) => a.status === "running").length;
  const waiting = scope.filter((a) => a.status === "waiting" || w?.approvals.some((p) => p.session_id === a.id)).length;
  return <header class="topbar glass">
    <MenuButton /><NavToggle nav={nav} />{bp === "N" ? <BackButton /> : <NavButtons />}
    {bp === "C" && crumbs.length > 1 ? <CrumbFold parts={crumbs} /> : <Crumb parts={crumbs} />}
    {w?.source === "mock" && head !== "onboarding" && <button class={"tpill sample" + (atLeast(bp, "S") ? "" : " dotonly")} onClick={() => navigate("/settings")} title={t("This is the sample workspace; nothing runs. Switch to this machine in Settings.")}>{atLeast(bp, "S") ? t("Sample workspace") : ""}</button>}
    {showCounts && (running > 0 || waiting > 0 || machine) && <div class="topstat">
      {running > 0 && atLeast(bp, "S") && <span class="tpill" title={t("{0} running", running)}><span class="dot" style={{ background: "var(--green)" }} />{bp === "W" ? t("{0} running", running) : running}</span>}
      {waiting > 0 && <span class="tpill" title={t("{0} waiting", waiting)}><span class="dot" style={{ background: "var(--orange)" }} />{bp === "W" ? t("{0} waiting", waiting) : waiting}</span>}
      {machine && bp === "W" && <span class="tmeta"><Icon name="device" size={13} />{machine}</span>}
    </div>}
    <div class="spacer" />
    {drawer && <button class="iconbtn lg drawerbtn" onClick={drawer.open} aria-label={drawer.label} title={drawer.label}>
      <Icon name="sidebar.right" size={16} />{drawer.count ? <span class="badge">{drawer.count}</span> : null}</button>}
    {head !== "onboarding" && (atLeast(bp, "S") ? <button class="search" style={{ width: bp === "W" ? 220 : 180 }} onClick={onSearch} aria-label={t("Search")} title={t("Search agents, sessions, messages…") + " (⌘K)"}>
      <Icon name="magnifyingglass" size={15} />
      <span class="grow">{t("Search")}</span>
      <span class="kbd">⌘K</span>
    </button> : <button class="iconbtn lg" onClick={onSearch} aria-label={t("Search")} title={t("Search agents, sessions, messages…") + " (⌘K)"}><Icon name="magnifyingglass" size={16} /></button>)}
  </header>;
}

function NavPanel({ head, rail, over, grip }: { head: string; rail: boolean; over?: boolean; grip?: ComponentChildren }) {
  const w = useWorkspace();
  const item = (path: string, icon: string, label: string, trail?: ComponentChildren) => {
    const on = head === path.slice(1).split(/[/?]/)[0];
    return <a class={"nav" + (on ? " on" : "")} href={"#" + path} onClick={(e) => { e.preventDefault(); if (over) toggleNav(); navigate(path); }} aria-current={on ? "page" : undefined} title={rail ? label : undefined} aria-label={label}>
      <Icon name={icon} size={16} weight={on ? "fill" : undefined} /><span class="lbl">{label}</span>{trail}
    </a>;
  };
  const sessions = w?.agents.filter((a) => a.role !== "subagent").length ?? 0;
  const approvals = w?.approvals.length ?? 0;
  const machines = (w?.devices ?? []).filter((d) => !d.perm && d.kind !== "phone");
  const machineRows = machines.map((d) => {
    const dot = d.status === "connecting" ? "var(--orange)" : d.online ? "var(--green)" : d.error ? "var(--red)" : "var(--orange)";
    const sub = [d.kind === "hub" ? (d.os || "").split("/")[0] : "SSH", d.agentd ? "agentd " + d.agentd.slice(0, 7) : "", !d.online ? t("disconnected, agents keep running") : ""].filter(Boolean).join(" · ");
    return <a key={d.id} class="machine" href="#/devices" onClick={(e) => { e.preventDefault(); navigate("/devices"); }} title={[d.name, sub, d.error].filter(Boolean).join(" · ")}>
      <span class="dot" style={{ width: 8, height: 8, background: dot }} />
      <span class="two"><b>{d.this ? t("This machine") + " " + d.name : d.name}</b></span>
      <span class="count">{d.agents || ""}</span>
      {platform.terminal && d.online && can(w!, "full") && <button class="machine-term" title={t("Open a terminal on this machine")} aria-label={t("Open a terminal on this machine")}
        onClick={(e) => { e.preventDefault(); e.stopPropagation(); Shell.openMachineShell(d.this ? "" : d.id.replace(/^node:/, ""), d.name).catch(() => {}); }}>
        <Icon name="terminal" size={13} /></button>}
    </a>;
  });
  const machineWarn = machines.filter((d) => !d.online || d.error).length;
  return <nav class={"navpanel glass" + (rail ? " railed" : "") + (over ? " over" : "")} aria-label={t("Main navigation")}>
    <div class="scrollable">
      {item("/board", "board", t("Team board"), approvals ? <span class="badge" title={t("Awaiting approval · {0}", approvals)}>{approvals}</span> : null)}
      {item("/sessions", "bubble", t("Conversations"), sessions ? <span class="count">{sessions}</span> : null)}
      {item("/quotas", "chart", t("Subscriptions & quotas"))}
      {item("/routing", "routes", t("Routing & groups"))}
      {item("/deliverables", "photo.on.rectangle", t("Deliverables"))}
      {item("/agents", "cpu", t("Agent programs"))}
      {item("/library", "books.vertical", t("Library"))}

      {w && (rail ? <>
        <div class="railsep" />
        <RailFlyout icon="folder" label={t("Projects")} badge={w.approvals.length + w.agents.filter((a) => a.status === "error").length}>
          <ProjectTree w={w} head={head} />
        </RailFlyout>
        <RailFlyout icon="device" label={t("Machines")} badge={machineWarn}>
          <div class="col" style={{ gap: 2 }}>{machineRows}</div>
        </RailFlyout>
      </> : <>
        <ProjectTree w={w} head={head} />
        <SectionHead k="s:machines" label={t("Machines")} hidden={false} badge={machineWarn} />
        {!closedSet.has("s:machines") && machineRows}
        <button class="dashed" onClick={() => navigate("/devices?add=ssh")} title={t("Add a machine over SSH")}>＋<span class="lbl"> {t("Add a machine over SSH")}</span></button>
      </>)}
    </div>
    <div class="navfoot">
      {item("/settings", "gearshape", t("Settings"))}
      <NavStatus rail={rail} />
    </div>
    {grip}
  </nav>;
}

/** RailFlyout: on the icon rail, the project tree and the machines are an
 *  icon each that opens them beside the rail (LAYOUT.md §0). */
function RailFlyout({ icon, label, badge, children }: { icon: string; label: string; badge: number; children: ComponentChildren }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  return <>
    <button ref={btn} class={"nav" + (open ? " on" : "")} title={label} aria-label={label} aria-expanded={open} onClick={() => setOpen(!open)}>
      <Icon name={icon} size={16} weight={open ? "fill" : undefined} />{badge > 0 && <span class="badge">{badge}</span>}
    </button>
    {open && <SideFly anchor={btn.current} close={() => setOpen(false)} label={label}>{children}</SideFly>}
  </>;
}

function SideFly({ anchor, close, label, children }: { anchor: HTMLElement | null; close: () => void; label: string; children: ComponentChildren }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const down = (e: MouseEvent) => { const n = e.target as HTMLElement; if (!ref.current?.contains(n) && !anchor?.contains(n) && !n.closest?.(".ddmenu, .hc-at, .nm-menu")) close(); };
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") close(); };
    addEventListener("mousedown", down); addEventListener("keydown", key);
    return () => { removeEventListener("mousedown", down); removeEventListener("keydown", key); };
  }, []);
  const r = anchor?.getBoundingClientRect();
  return <div ref={ref} class="sidefly glass" role="dialog" aria-label={label} style={{ top: Math.min(r ? r.top - 8 : 80, innerHeight - 420) }}>
    <div class="sectlabel" style={{ padding: "0 6px 6px" }}>{label}</div>
    <div class="scrollable">{children}</div>
  </div>;
}

// NavStatus: the Hub's gateway as a dot, and a waiting pages update; both
// moved out of the top bar, which holds no controls.
function NavStatus({ rail }: { rail: boolean }) {
  const w = useWorkspace();
  const ps = usePagesStatus();
  const gw = w?.hub;
  return <>
    {ps?.pending && inShell && <button class="btn sm navupd" onClick={() => Shell.updatePagesNow().catch((e) => alert(errText(e)))} title={t("Update pages {0}", ps.pending)}>
      <Icon name="arrow.down.circle" size={16} />{!rail && t("Update pages {0}", ps.pending)}</button>}
    {gw && <button class="gw" onClick={() => navigate("/devices")} title={(gw.gateway ? t("Gateway running") : gw.online ? t("Gateway not answering") : t("Hub offline")) + (gw.address ? " · " + gw.address : "")}
      aria-label={gw.gateway ? t("Gateway running") : gw.online ? t("Gateway not answering") : t("Hub offline")}>
      <span class="dot" style={{ width: 8, height: 8, background: gw.gateway ? "var(--green)" : gw.online ? "var(--orange)" : "var(--gray)" }} /></button>}
  </>;
}

// ── The project tree ───────────────────────────────────────
// Project → its agent forest: one tree per agent or workflow started in
// it (a team's lead or a lone session), with workers, sub-agents and forks
// under the agent they came from. A project opens the board filtered to
// it; an agent opens its session.

const openKey = "paddock.tree";
const openSet = new Set<string>(JSON.parse(localStorage.getItem(openKey) ?? "null") ?? []);
const closedKey = "paddock.tree.closed";
const closedSet = new Set<string>(JSON.parse(localStorage.getItem(closedKey) ?? "[]"));

/** projectOf: the project an agent works in (through its task). */
export function projectOf(w: Workspace, a: Agent) {
  return w.tasks.find((x) => x.id === a.task_id)?.project_id ?? "";
}

function ProjectTree({ w, head }: { w: Workspace; head: string }) {
  const r = useRoute();
  const hc = useHoverCard(w);
  const [, bump] = useState(0);
  const toggle = (k: string, open: boolean) => {
    // Projects are open unless closed; agents closed unless opened, except
    // the ones that have something going on.
    const set = k.startsWith("p:") ? closedSet : openSet;
    if (k.startsWith("p:") ? open : !open) set.delete(k); else set.add(k);
    localStorage.setItem(openKey, JSON.stringify([...openSet]));
    localStorage.setItem(closedKey, JSON.stringify([...closedSet]));
    bump((n) => n + 1);
  };
  const filter = new Set((r.query.get("project") ?? "").split(",").filter(Boolean));
  const cur = head === "session" ? r.parts[1] : "";
  const pending = (id: string) => w.approvals.filter((p) => p.session_id === id).length;
  const kids = (id: string) => w.agents.filter((a) => (a.parent_id || a.origin) === id && a.id !== id);
  const busy = (a: Agent): boolean => a.status === "running" || a.status === "waiting" || pending(a.id) > 0 || kids(a.id).some(busy);
  const row = (a: Agent, depth: number): preact.JSX.Element => {
    const ch = kids(a.id);
    const k = "a:" + a.id;
    const open = openSet.has(k) || (!closedSet.has(k) && busy(a) && ch.some(busy));
    const n = pending(a.id);
    const dot = a.status === "running" ? "var(--green)" : a.status === "waiting" ? "var(--orange)" : a.status === "error" ? "var(--red)" : "var(--gray)";
    return <div key={a.id}>
      <a class={"treeitem" + (cur === a.id ? " on" : "")} style={{ paddingLeft: 6 + depth * 14 }} href={"#/session/" + a.id}
        onClick={(e) => { e.preventDefault(); navigate("/session/" + a.id); }} {...hc.bind(a)}>
        {ch.length ? <button class="tw" aria-label={open ? t("Collapse") : t("Expand")} aria-expanded={open} onClick={(e) => { e.preventDefault(); e.stopPropagation(); open ? (openSet.delete(k), closedSet.add(k), toggle(k, false)) : (closedSet.delete(k), toggle(k, true)); }}>
          <Icon name={open ? "chevron.down" : "chevron.right"} size={10} /></button> : <span class="tw" />}
        <Mark icon={a.icon} name={a.program_name} size={16} />
        <span class="nm">{a.origin ? "⑂ " : ""}{depth === 1 && !a.origin ? (w.tasks.find((x) => x.id === a.task_id)?.title ?? a.name) : <RoleName a={a} w={w} editable={false} max={16} />}</span>
        {depth === 1 && !a.origin && (() => { const tk = w.tasks.find((x) => x.id === a.task_id); return tk ? <TreeBadges w={w} task={tk} align="end" /> : null; })()}
        {a.mode === "bypass" && <span class="bp" title="bypass" />}
        <NodeMenuButton a={a} w={w} size={18} />
        {n > 0 ? <span class="badge" title={t("Awaiting approval · {0}", n)}>{n}</span> : <span class="dot" style={{ width: 7, height: 7, background: dot }} />}
      </a>
      <SplitLink a={a} w={w} indent={6 + (depth + 1) * 14} />
      {open && ch.map((c) => row(c, depth + 1))}
    </div>;
  };
  const projects = [...w.projects];
  const orphans = w.agents.some((a) => !a.parent_id && !a.origin && !projects.some((p) => p.id === projectOf(w, a)));
  if (orphans) projects.push({ id: "", name: t("Other"), path: "" });
  return <>
    <SectionHead k="s:projects" label={t("Projects")} badge={w.agents.filter((a) => a.status === "waiting" || a.status === "error").length}
      extra={<button class="tw" title={t("Start agents in a project")} aria-label={t("Start agents in a project")} onClick={() => navigate("/new")}>＋</button>} />
    {!closedSet.has("s:projects") && projects.map((p) => {
      const roots = w.agents.filter((a) => !a.parent_id && !a.origin && projectOf(w, a) === p.id)
        .sort((x, y) => (busy(y) ? 1 : 0) - (busy(x) ? 1 : 0) || y.updated.localeCompare(x.updated));
      const k = "p:" + p.id;
      const open = !closedSet.has(k);
      const all = w.agents.filter((a) => projectOf(w, a) === p.id);
      const n = all.reduce((s, a) => s + pending(a.id), 0);
      return <div key={p.id} class="treeproj">
        <a class={"treeitem proj" + (head === "board" && filter.size === 1 && filter.has(p.id) ? " on" : "")} href={"#/board?project=" + p.id}
          onClick={(e) => { e.preventDefault(); navigate(p.id ? "/board?project=" + p.id : "/board"); }} title={p.path}>
          <button class="tw" aria-label={open ? t("Collapse") : t("Expand")} aria-expanded={open} onClick={(e) => { e.preventDefault(); e.stopPropagation(); toggle(k, !open); }}>
            <Icon name={open ? "chevron.down" : "chevron.right"} size={10} /></button>
          <Icon name="folder" size={15} />
          <span class="nm">{p.name}</span>
          {(() => {
            const hot = all.filter((a) => a.status === "waiting" || a.status === "error").length;
            return n > 0 ? <span class="badge" title={t("Awaiting approval · {0}", n)}>{n}</span>
              : !open && hot > 0 ? <span class="badge warn" title={t("{0} waiting or in error", hot)}>{hot}</span>
              : <span class="count">{all.length || ""}</span>;
          })()}
          {p.id && <button class="tw add" title={t("Start agents in this project")} aria-label={t("Start agents in this project")} onClick={(e) => { e.preventDefault(); e.stopPropagation(); navigate("/new?project=" + p.id); }}>＋</button>}
        </a>
        {open && roots.map((a) => row(a, 1))}
        {open && roots.length === 0 && <div class="treeempty">{t("No agents yet")}</div>}
      </div>;
    })}
    {hc.card}
  </>;
}

/** A collapsible section of the sidebar (projects, machines); collapsed it
 *  shows how many need a look. */
function SectionHead({ k, label, badge, extra, hidden }: { k: string; label: string; badge?: number; extra?: preact.ComponentChildren; hidden?: boolean }) {
  const [, bump] = useState(0);
  if (hidden) return null;
  const open = !closedSet.has(k);
  const flip = () => {
    if (open) closedSet.add(k); else closedSet.delete(k);
    localStorage.setItem(closedKey, JSON.stringify([...closedSet]));
    bump((n) => n + 1);
    navSubs.forEach((f) => f());
  };
  return <div class="navhead row sect" style={{ gap: 4 }}>
    <button class="sectbtn" aria-expanded={open} onClick={flip}><Icon name={open ? "chevron.down" : "chevron.right"} size={10} />{label}</button>
    {!open && !!badge && <span class="badge warn">{badge}</span>}
    <span class="spacer" />{extra}
  </div>;
}
