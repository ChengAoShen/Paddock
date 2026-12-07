// The pages' plumbing: where they run, the data from Go (kept fresh by
// its events), the hash router and formatting.

import { language, t } from "./i18n";
import { useEffect, useState, useCallback } from "preact/hooks";
import { isMyGo } from "mygo-runtime";
import {
  Paddock, Shell, events,
  type Workspace, type SessionDetail, type PlatformInfo, type Settings, type HotupdateStatus,
  type Agent, type Task,
} from "./mygo";
import { isAway } from "./vlist";

// ── Platform ───────────────────────────────────────────────

export const inShell = isMyGo();

export let platform: PlatformInfo = {
  os: "browser", layout: "desktop", shell_version: "", native_chrome: false, terminal: false, vibrancy: false, sample: false, language: "",
};

export async function loadPlatform(): Promise<PlatformInfo> {
  if (inShell) {
    try { platform = await Shell.platform(); } catch { /* keep defaults */ }
  }
  return platform;
}

export const isPhone = () => platform.layout === "phone";
export const nativeChrome = () => platform.native_chrome;

// ── Store ──────────────────────────────────────────────────

type Listener = () => void;

function store<T>(load: () => Promise<T>) {
  let value: T | undefined;
  let error = "";
  let loading: Promise<void> | null = null;
  // again: a refresh was asked for while one was loading; it runs once
  // that one ends, so bursts of change events cost one read in flight
  // and one queued, and the last change is never missed.
  let again = false;
  const subs = new Set<Listener>();
  const refresh = (): Promise<void> => {
    if (loading) { again = true; return loading; }
    loading = load()
      .then((v) => { value = v; error = ""; })
      .catch((e) => { error = String(e?.message ?? e); })
      .finally(() => {
        loading = null; subs.forEach((f) => f());
        if (again) { again = false; refresh(); }
      });
    return loading;
  };
  return {
    get: () => value,
    error: () => error,
    refresh,
    set: (v: T) => { value = v; subs.forEach((f) => f()); },
    subscribe(fn: Listener) {
      subs.add(fn);
      if (value === undefined && !loading) refresh();
      return () => subs.delete(fn);
    },
  };
}

function useStore<T>(s: ReturnType<typeof store<T>>): T | undefined {
  const [, tick] = useState(0);
  useEffect(() => s.subscribe(() => tick((n) => n + 1)), [s]);
  return s.get();
}

export const workspace = store(async () => (await Paddock.workspace()) as Workspace);
export const settings = store(() => Shell.settings());
export const pagesStatus = store(() => Shell.pagesStatus());

export function useWorkspace() { return useStore(workspace); }
export function useSettings() { return useStore(settings); }
export function usePagesStatus() { return useStore(pagesStatus); }
export const workspaceError = () => workspace.error();

export async function saveSettings(patch: Partial<Settings>) {
  const cur = settings.get() ?? (await Shell.settings());
  const next = await Shell.saveSettings({ ...cur, ...patch });
  settings.set(next);
  return next;
}

/** useSession follows one session: loaded now, again on its event. A
 *  streaming session changes many times a second: one read is in flight
 *  at a time and changes meanwhile coalesce into one more, and nothing
 *  lands after the page closed or moved to another session. */
export function useSession(id: string | undefined) {
  const [detail, setDetail] = useState<SessionDetail | null | undefined>(undefined);
  const [error, setError] = useState("");
  const [loader, setLoader] = useState<{ load: () => void }>({ load: () => {} });
  useEffect(() => {
    setDetail(undefined);
    if (!id || !inShell) return;
    let live = true, busy = false, again = false, last = 0, timer = 0;
    // Each read is the whole in-memory window; a streaming session asks for
    // one many times a second. Reads are spaced (more widely when nobody
    // is looking), so the page keeps up without churning its heap.
    const gap = () => (isAway() ? 3000 : 250);
    const load = () => {
      if (!live || timer) return;
      if (busy) { again = true; return; }
      const wait = last + gap() - Date.now();
      if (wait > 0) { timer = window.setTimeout(() => { timer = 0; load(); }, wait); return; }
      busy = true; last = Date.now();
      Paddock.session(id)
        .then((d) => { if (live) { setDetail(d); setError(""); } })
        .catch((e) => { if (live) setError(String(e?.message ?? e)); })
        .finally(() => { busy = false; if (again && live) { again = false; load(); } });
    };
    setLoader({ load });
    load();
    const off1 = events.sessionChanged.on((sid) => { if (sid === id || sid === "") load(); });
    // The workspace changes every second or so while anything runs: it
    // reloads this session only when its own events have been quiet, so a
    // streaming session is read once per change, not twice.
    const off2 = events.workspaceChanged.on(() => { if (Date.now() - last > 1500) load(); });
    return () => { live = false; clearTimeout(timer); off1(); off2(); };
  }, [id]);
  const reload = useCallback(() => loader.load(), [loader]);
  return { detail, error, reload };
}

/** olderItems reads a session's items that fell out of the in-memory
 *  window (the notice with id "older" stands for them) from the Hub. */
export function olderItems(sessionId: string, before: string, limit = 100) {
  return Paddock.olderItems(sessionId, before, limit);
}

export function wireEvents() {
  if (!inShell) return;
  events.workspaceChanged.on(() => workspace.refresh());
  events.settingsChanged.on((s) => settings.set(s));
  events.pagesStatus.on((s: HotupdateStatus) => pagesStatus.set(s));
}

// ── Router ─────────────────────────────────────────────────

export interface Route { path: string; parts: string[]; query: URLSearchParams; }

function parse(): Route {
  const h = location.hash.replace(/^#/, "") || "/board";
  const [path, q = ""] = h.split("?");
  return { path, parts: path.split("/").filter(Boolean), query: new URLSearchParams(q) };
}

const routeSubs = new Set<Listener>();

// Navigation history, as Finder keeps it: each entry carries its index
// in history.state, so back and forward know where they are.
let navIndex = 0, navMax = 0;
if (typeof history.state?.i !== "number") history.replaceState({ i: 0 }, "", location.href);
else navIndex = navMax = history.state.i;
window.addEventListener("popstate", (e) => {
  if (typeof e.state?.i === "number") navIndex = e.state.i;
  routeSubs.forEach((f) => f());
});
window.addEventListener("hashchange", () => {
  if (typeof history.state?.i !== "number") { navIndex = navMax = navIndex + 1; history.replaceState({ i: navIndex }, "", location.href); }
  routeSubs.forEach((f) => f());
});

export const canGoBack = () => navIndex > 0;
export const canGoForward = () => navIndex < navMax;
export function goBack() { if (canGoBack()) history.back(); }
export function goForward() { if (canGoForward()) history.forward(); }

export function navigate(to: string, replace = false) {
  const h = "#" + to;
  if (location.hash === h) return;
  if (replace) history.replaceState({ i: navIndex }, "", h);
  else { navIndex = navMax = navIndex + 1; history.pushState({ i: navIndex }, "", h); }
  routeSubs.forEach((f) => f());
}

export function back(fallback = "/board") {
  if (canGoBack()) history.back();
  else navigate(fallback);
}

export function useRoute(): Route {
  const [r, setR] = useState(parse);
  useEffect(() => {
    const fn = () => setR(parse());
    routeSubs.add(fn);
    return () => { routeSubs.delete(fn); };
  }, []);
  return r;
}

/** tellShell reports the page shown, for the native sidebar and toolbar. */
export function tellShell(path: string, title: string, view = "") {
  if (inShell) Shell.setRoute({ path, title, view }).catch(() => {});
}

// ── Lookups ────────────────────────────────────────────────

export const agentById = (w: Workspace | undefined, id: string | undefined) => w?.agents.find((a) => a.id === id);
export const taskById = (w: Workspace | undefined, id: string | undefined) => w?.tasks.find((t) => t.id === id);
export const teamOf = (w: Workspace, t: Task) => w.agents.filter((a) => a.task_id === t.id);
export const kidsOf = (team: Agent[], id: string) => team.filter((a) => a.parent_id === id);

export const statusOrder: Record<string, number> = { waiting: 0, error: 1, running: 2, starting: 2, queued: 3, idle: 4, done: 5, stopped: 6 };
// statusLabel and windowName hold English; pages show them through t().
export const statusLabel: Record<string, string> = {
  running: "Running", starting: "Starting", waiting: "Waiting", error: "Error", done: "Done",
  idle: "Idle", queued: "Queued", stopped: "Stopped",
};

// ── Formatting ─────────────────────────────────────────────

const zhUnits = () => language() === "zh";

export function ago(iso: string | undefined, now = Date.now()) {
  if (!iso) return "";
  const s = Math.max(0, (now - Date.parse(iso)) / 1000);
  const zh = zhUnits();
  if (s < 45) return zh ? "刚刚" : "now";
  if (s < 3600) return Math.round(s / 60) + (zh ? " 分钟" : "m");
  if (s < 86400) return Math.round(s / 3600) + (zh ? " 小时" : "h");
  return Math.round(s / 86400) + (zh ? " 天" : "d");
}

/** agoText is ago() as a phrase: "5m ago", or "now" when just now. */
export function agoText(iso: string | undefined, now = Date.now()) {
  if (!iso) return "";
  return (now - Date.parse(iso)) / 1000 < 45 ? ago(iso, now) : t("{0} ago", ago(iso, now));
}

/** resetText says when a quota window resets, as the mockups do: the
 *  time of day within a day, else the date. */
export function resetText(iso: string | undefined, verb = "reset") {
  if (!iso) return "";
  const d = new Date(iso), zh = zhUnits();
  const soon = d.getTime() - Date.now() < 86400e3;
  const hm = d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit", hour12: false });
  if (zh) return soon ? `${hm} ${verb === "recover" ? "恢复" : "重置"}` : `${d.getMonth() + 1} 月 ${d.getDate()} 日${verb === "recover" ? "恢复" : "重置"}`;
  return soon ? `${verb === "recover" ? "back" : "resets"} ${hm}` : `${verb === "recover" ? "back" : "resets"} ${d.toLocaleDateString([], { month: "short", day: "numeric" })}`;
}

export function until(iso: string | undefined, now = Date.now()) {
  if (!iso) return "";
  const s = (Date.parse(iso) - now) / 1000;
  const zh = zhUnits();
  if (s <= 0) return zh ? "现在" : "now";
  const mins = Math.ceil(s / 60);
  if (mins < 60) return mins + (zh ? " 分钟" : "m");
  if (s < 86400) { const h = Math.floor(mins / 60), m = mins % 60; return zh ? (m ? `${h} 小时 ${m} 分` : `${h} 小时`) : m ? `${h}h ${m}m` : `${h}h`; }
  return Math.round(s / 86400) + (zh ? " 天" : "d");
}

export function clock(iso: string) {
  return new Date(iso).toLocaleTimeString(language() === "zh" ? "zh-CN" : [], { hour: "2-digit", minute: "2-digit", hourCycle: language() === "zh" ? "h23" : undefined });
}

export function tokens(n: number) {
  if (n >= 1e6) return (n / 1e6).toFixed(n >= 1e7 ? 0 : 1) + "M";
  if (n >= 1e3) return (n / 1e3).toFixed(n >= 1e4 ? 0 : 1) + "k";
  return String(n);
}

export function money(usd: number, cny?: number) {
  if (usd === 0 && cny) return "¥" + cny.toFixed(2);
  return "$" + usd.toFixed(usd >= 100 ? 0 : 2);
}

export function bytes(n: number) {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  if (n >= 1 << 10) return Math.round(n / (1 << 10)) + " KB";
  return n + " B";
}

export function duration(sec: number) {
  if (sec < 60) return Math.round(sec) + "s";
  if (sec < 3600) return Math.floor(sec / 60) + "m " + Math.round(sec % 60) + "s";
  return Math.floor(sec / 3600) + "h " + Math.round((sec % 3600) / 60) + "m";
}

export const windowName: Record<string, string> = {
  "5h": "5h", weekly: "Week", week: "Week", daily: "Day", day: "Day", monthly: "Month", month: "Month",
  balance: "Balance", requests: "Requests", "": "Usage",
};

export function errText(e: unknown) {
  return String((e as Error)?.message ?? e);
}

/** fileToImage reads a pasted or picked image as base64 for a prompt. */
export function fileToImage(f: File): Promise<{ data: string; mime: string; url: string }> {
  return new Promise((ok, fail) => {
    const r = new FileReader();
    r.onload = () => {
      const url = String(r.result);
      ok({ data: url.slice(url.indexOf(",") + 1), mime: f.type || "image/png", url });
    };
    r.onerror = () => fail(r.error);
    r.readAsDataURL(f);
  });
}

// ── Permissions ────────────────────────────────────────────
// A paired device may only view, also approve, or do everything; pages
// hide what it may not do (the Hub enforces it regardless).

const permRank: Record<string, number> = { view: 1, approve: 2, full: 3 };

export function can(w: Workspace | undefined, need: "view" | "approve" | "full") {
  const p = w?.hub.perm || "full";
  return (permRank[p] ?? 0) >= permRank[need];
}

/** shortPaths: a one-line status with its paths and links cut to what
 *  tells them apart: internal/auth/passkey.go → passkey.go, and
 *  https://stripe.com/docs/api → stripe.com/…/api. The full text goes in a
 *  title. */
export function shortPaths(s: string): string {
  return s.replace(/\b(?:https?:\/\/)?[\w@.~+-]+(?:\/[\w@.~%+=-]*){2,}/g, (m) => {
    const url = /^https?:\/\//.test(m) ? m.replace(/^https?:\/\//, "") : "";
    const parts = (url || m).split("/").filter(Boolean);
    if (url) return parts.length > 2 ? `${parts[0]}/…/${parts[parts.length - 1]}` : parts.join("/");
    return parts[parts.length - 1] ?? m;
  });
}
