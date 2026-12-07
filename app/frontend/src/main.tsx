import { render } from "preact";
import { useEffect, useState } from "preact/hooks";
import "./theme.css";
import "./styles.css";
import { Shell, events } from "./mygo";
import {
  inShell, loadPlatform, platform, isPhone, wireEvents, useRoute, navigate, tellShell, back,
  useWorkspace, workspace, useSettings, workspaceError, goBack, goForward,
} from "./lib";
import { Icon } from "./ui";
import { Frame, toggleNav } from "./frame";
import "./audit";
import { t } from "./i18n";
import { applyTheme } from "./theme";
import { Board } from "./pages/board";
import { Session } from "./pages/session";
import { NewTaskPage } from "./pages/newtask";
import { Deliverables } from "./pages/deliverables";
import { Quotas } from "./pages/quotas";
import { Routing } from "./pages/routing";
import { Agents, Devices, Library } from "./pages/resources";
import { SettingsPage } from "./pages/settings";
import { Onboarding } from "./pages/onboarding";
import { Sessions, Me } from "./pages/phone";
import { Palette } from "./pages/palette";
import { SplitHost, SplitGallery } from "./split";
import { NodeGallery } from "./pages/canvas_gallery";

const titles: Record<string, string> = {
  board: "Team board", session: "Session", new: "Start agents in a project", deliverables: "Deliverables", terminal: "Terminal",
  quotas: "Subscriptions & quotas", routing: "Routing & groups", agents: "Agent programs", devices: "Devices",
  library: "Library", settings: "Settings", onboarding: "Welcome", sessions: "Conversations", me: "Me",
};

/** Pages that lay out their own glass panels on the desktop stage (as
 *  the mockups draw them); the others sit in one glass panel. */
const ownStage = new Set(["board", "session", "quotas", "onboarding"]);

const phoneRoots = new Set(["board", "sessions", "quotas", "me", "session", "onboarding", "new", "deliverables"]);

function Page() {
  const r = useRoute();
  const head0 = r.parts[0] ?? "board";
  if (isPhone() && !phoneRoots.has(head0)) {
    return <div style={{ display: "flex", flexDirection: "column", height: "100%" }}>
      <div class="backbar"><button class="btn ghost" style={{ color: "var(--accent-ink)", fontSize: 16 }} onClick={() => back("/me")}><Icon name="chevron.left" size={18} />{t("Back")}</button></div>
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
    let title = t(titles[head] ?? "Paddock");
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
    case "approvals": navigate("/board", true); return null; // approvals live in the board's panel
    case "sessions": return <Sessions />;
    case "me": return <Me />;
    case "gallery": return r.parts[1] === "split" ? <SplitGallery /> : r.parts[1] === "nodes" ? <NodeGallery /> : null; // pieces for the screenshot set
    case "terminal": return <TerminalFallback />;
    default: return <Board view="graph" task="" />;
  }
}

/** The terminal is native (MyGo's terminal plugin); the page only shows
 *  where it went when the shell has none. */
function TerminalFallback() {
  return <div class="scroll"><div class="page">
    <h1>{t("Terminal")}</h1>
    <p class="muted">{platform.terminal
      ? t("The terminal opens in its own window. Open a session and choose Terminal to watch its agent's own TUI.")
      : t("This device has no local terminal. Open the session on a desktop, or follow it here in Sessions.")}</p>
    {platform.terminal && <button class="btn primary" onClick={() => Shell.openTerminal("").catch(() => {})}>{t("Open a shell")}</button>}
  </div></div>;
}

function App() {
  const s = useSettings();
  const [palette, setPalette] = useState(false);
  const [toast, setToast] = useState("");
  const w = useWorkspace();
  const r = useRoute();
  applyTheme(s ?? null);
  // A phone tab's window takes its name from the page's title: keep it the
  // tab's name, in the pages' language, whatever page the tab shows.
  if (isPhone() && s) document.title = t(phoneTab.name);

  useEffect(() => {
    if (!inShell) return;
    // One toast timer: a new toast restarts it, closing clears it.
    let timer = 0;
    const offs = [events.palette?.on(() => setPalette(true)), events.toast?.on((m: string) => {
      setToast(m); clearTimeout(timer); timer = window.setTimeout(() => setToast(""), 5000);
    })];
    return () => { clearTimeout(timer); offs.forEach((o) => typeof o === "function" && o()); };
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette((v) => !v);
      } else if (mod && e.key.toLowerCase() === "n" && !isPhone()) {
        e.preventDefault();
        navigate("/new");
      } else if (mod && e.key === "[" && !isPhone()) { e.preventDefault(); goBack(); }
      else if (mod && e.key === "]" && !isPhone()) { e.preventDefault(); goForward(); }
      else if (mod && e.altKey && e.code === "KeyS" && !isPhone()) { e.preventDefault(); toggleNav(); }
      else if (e.key === "Escape") setPalette(false);
    };
    // Mouse back and forward buttons.
    const onMouse = (e: MouseEvent) => { if (e.button === 3) { e.preventDefault(); goBack(); } else if (e.button === 4) { e.preventDefault(); goForward(); } };
    window.addEventListener("keydown", onKey);
    window.addEventListener("mouseup", onMouse);
    return () => { window.removeEventListener("keydown", onKey); window.removeEventListener("mouseup", onMouse); };
  }, []);

  // First run: the welcome flow, once.
  useEffect(() => {
    if (s && !s.onboarded && !location.hash.startsWith("#/onboarding") && !isPhone()) navigate("/onboarding", true);
  }, [s?.onboarded]);

  const head = r.parts[0] ?? "board";
  // Every page, even the error, renders inside the one frame: the sidebar
  // and the top bar never go away.
  const failed = !w && workspaceError() ? <div class="empty" style={{ paddingTop: 80 }}>
    <h2>{t("Paddock could not read the workspace")}</h2>
    <p class="muted">{workspaceError()}</p>
    <button class="btn" onClick={() => workspace.refresh()}>{t("Try again")}</button>
  </div> : null;
  const overlays = <>
    {palette && <Palette onClose={() => setPalette(false)} />}
    {toast && <div class="toast glass" role="status">{toast}</div>}
    <SplitHost />
  </>;
  if (isPhone()) {
    return <div class="shell"><main class="main">{failed ?? <Page />}</main>{overlays}</div>;
  }
  return <Frame head={head} onSearch={() => setPalette(true)}>
    {ownStage.has(head) && !failed ? <Page /> : <div class="stage"><section class="panel glass">{failed ?? <Page />}</section></div>}
    {overlays}
  </Frame>;
}

/** The phone tab this window is: the route it opened on. */
const phoneTab = (() => {
  const tab = location.hash.replace(/^#\//, "").split(/[/?]/)[0] || "board";
  const names: Record<string, string> = { board: "Board", onboarding: "Board", sessions: "Conversations", quotas: "Quotas", me: "Me" };
  return { tab, name: names[tab] ?? "Paddock" };
})();

async function start() {
  // A test bundle built with PAGES_BROKEN=1 fails here, before it can
  // report ready: the shell must roll it back.
  if (__PAGES_BROKEN__) throw new Error("paddock: this page bundle is broken on purpose");

  await loadPlatform();
  const root = document.documentElement;
  root.classList.add(isPhone() ? "phone" : "desktop");
  if (!inShell) root.classList.add("browser");
  root.classList.add("os-" + platform.os);
  if (platform.vibrancy) root.classList.add("vibrancy");
  // the native bar shows the page's title: the large one in the page would repeat it
  if (platform.native_chrome) root.classList.add("native-chrome");
  root.dataset.pages = __PAGES_VERSION__;
  wireEvents();
  if (inShell) {
    events.navigate.on((to) => navigate(to));
    workspace.refresh();
  }
  render(<App />, document.getElementById("app")!);
  // the launch icon fades once the first page is drawn
  const boot = document.getElementById("boot");
  if (boot) setTimeout(() => { boot.classList.add("gone"); setTimeout(() => boot.remove(), 250); }, 60);

  // Rendered (render is synchronous): end the bundle's trial. Not tied to
  // an animation frame, which a hidden window never gets.
  if (inShell) {
    setTimeout(() => {
      Shell.ready(__PAGES_VERSION__).catch((e) => console.warn("ready:", e));
    }, 0);
  }
}

start();
