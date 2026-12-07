import { render } from "preact";
import { useEffect, useState } from "preact/hooks";
import "./styles.css";
import { Shell, events } from "./mygo";
import {
  inShell, loadPlatform, platform, isPhone, nativeChrome, wireEvents, useRoute, navigate, tellShell, back,
  useWorkspace, workspace, useSettings, workspaceError,
} from "./lib";
import { Icon } from "./ui";
import { Board } from "./pages/board";
import { Session } from "./pages/session";
import { NewTaskPage } from "./pages/newtask";
import { Deliverables } from "./pages/deliverables";
import { Quotas } from "./pages/quotas";
import { Routing } from "./pages/routing";
import { Agents, Devices, Library } from "./pages/resources";
import { SettingsPage } from "./pages/settings";
import { Onboarding } from "./pages/onboarding";
import { Approvals, Sessions, Me } from "./pages/phone";
import { Palette } from "./pages/palette";

const titles: Record<string, string> = {
  board: "Team board", session: "Session", new: "New task", deliverables: "Deliverables", terminal: "Terminal",
  quotas: "Subscriptions & quotas", routing: "Routing & groups", agents: "Agent programs", devices: "Devices",
  library: "Library", settings: "Settings", onboarding: "Welcome", approvals: "Approvals", sessions: "Sessions", me: "Me",
};

const phoneRoots = new Set(["board", "approvals", "sessions", "quotas", "me", "session", "onboarding", "new", "deliverables"]);

function Page() {
  const r = useRoute();
  const head0 = r.parts[0] ?? "board";
  if (isPhone() && !phoneRoots.has(head0)) {
    return <div style={{ display: "flex", flexDirection: "column", height: "100%" }}>
      <div class="backbar"><button class="btn ghost" style={{ color: "var(--accent)", fontSize: 16 }} onClick={() => back("/me")}><Icon name="chevron.left" size={18} />Back</button></div>
      <div style={{ flex: 1, minHeight: 0, display: "flex", flexDirection: "column" }}><PageBody /></div>
    </div>;
  }
  return <PageBody />;
}

function PageBody() {
  const r = useRoute();
  const w = useWorkspace();
  const head = r.parts[0] ?? "board";

  useEffect(() => {
    let title = titles[head] ?? "Paddock";
    if (head === "session" && w) {
      const a = w.agents.find((x) => x.id === r.parts[1]);
      const t = a && w.tasks.find((x) => x.id === a.task_id);
      if (t) title = t.title;
    }
    tellShell(r.path, title, head === "board" ? r.query.get("view") ?? "graph" : "");
  }, [r.path, r.query.toString(), head, !!w]);

  switch (head) {
    case "onboarding": return <Onboarding />;
    case "board": return <Board view={r.query.get("view") ?? "graph"} task={r.query.get("task") ?? ""} />;
    case "session": return <Session id={r.parts[1]} />;
    case "task": {
      const t = w?.tasks.find((x) => x.id === r.parts[1]);
      if (t?.lead) navigate("/session/" + t.lead, true);
      return null;
    }
    case "new": return <NewTaskPage />;
    case "deliverables": return <Deliverables id={r.parts[1]} />;
    case "quotas": return <Quotas />;
    case "routing": return <Routing />;
    case "agents": return <Agents />;
    case "devices": return <Devices />;
    case "library": return <Library />;
    case "settings": return <SettingsPage />;
    case "approvals": return <Approvals />;
    case "sessions": return <Sessions />;
    case "me": return <Me />;
    case "terminal": return <TerminalFallback />;
    default: return <Board view="graph" task="" />;
  }
}

/** The terminal is native (MyGo's terminal plugin); the page only shows
 *  where it went when the shell has none. */
function TerminalFallback() {
  return <div class="scroll"><div class="page">
    <h1>Terminal</h1>
    <p class="muted">{platform.terminal
      ? "The terminal opens in the shell. Pick a session in the command palette (⌘K) to watch its agent's own TUI."
      : "This device has no local terminal. Open the session on a desktop, or follow it here in Sessions."}</p>
  </div></div>;
}

function WebSidebar() {
  const r = useRoute();
  const items: [string, string, string][] = [
    ["/board", "square.grid.2x2", "Team board"], ["/deliverables", "photo.on.rectangle", "Deliverables"],
    ["/quotas", "gauge", "Quotas"], ["/routing", "arrow.triangle.branch", "Routing"], ["/agents", "cpu", "Agents"],
    ["/devices", "laptopcomputer.and.iphone", "Devices"], ["/library", "books.vertical", "Library"], ["/settings", "gearshape", "Settings"],
  ];
  return <nav class="websidebar">
    <div class="brand">Paddock</div>
    {items.map(([p, ic, l]) => <a key={p} class={"row" + (r.path === p ? " selected" : "")} href={"#" + p}
      style={{ textDecoration: "none", height: 30, padding: "0 8px", borderRadius: 7, background: r.path === p ? "var(--selected)" : undefined }}>
      <Icon name={ic} />{l}</a>)}
  </nav>;
}

function App() {
  const s = useSettings();
  const [palette, setPalette] = useState(false);
  const w = useWorkspace();

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.key.toLowerCase() === "k") {
        e.preventDefault();
        if (nativeChrome()) Shell.openPalette().catch(() => {});
        else setPalette((v) => !v);
      } else if (mod && e.key.toLowerCase() === "n" && !isPhone()) {
        e.preventDefault();
        navigate("/new");
      } else if (e.key === "Escape") setPalette(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // First run: the welcome flow, once.
  useEffect(() => {
    if (s && !s.onboarded && !location.hash.startsWith("#/onboarding") && !isPhone()) navigate("/onboarding", true);
  }, [s?.onboarded]);

  if (!w && workspaceError()) {
    return <div class="empty" style={{ paddingTop: 120 }}>
      <h2>Paddock could not read the workspace</h2>
      <p class="muted">{workspaceError()}</p>
      <button class="btn" onClick={() => workspace.refresh()}>Try again</button>
    </div>;
  }

  return <div class="shell">
    {!nativeChrome() && !isPhone() && <WebSidebar />}
    <main class="main"><Page /></main>
    {palette && <Palette onClose={() => setPalette(false)} />}
  </div>;
}

async function start() {
  // A test bundle built with PAGES_BROKEN=1 fails here, before it can
  // report ready: the shell must roll it back.
  if (__PAGES_BROKEN__) throw new Error("paddock: this page bundle is broken on purpose");

  await loadPlatform();
  const root = document.documentElement;
  root.classList.add(isPhone() ? "phone" : "desktop");
  if (!inShell) root.classList.add("browser");
  root.classList.add("os-" + platform.os);
  root.dataset.pages = __PAGES_VERSION__;
  wireEvents();
  if (inShell) {
    events.navigate.on((to) => navigate(to));
    workspace.refresh();
  }
  render(<App />, document.getElementById("app")!);

  // Rendered (render is synchronous): end the bundle's trial. Not tied to
  // an animation frame, which a hidden window never gets.
  if (inShell) {
    setTimeout(() => {
      Shell.ready(__PAGES_VERSION__).catch((e) => console.warn("ready:", e));
    }, 0);
  }
}

start();
