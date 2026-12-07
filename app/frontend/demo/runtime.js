// The website's live demo: the real pages, run in a browser frame with a
// stand-in for the MyGo bridge. Reads come from a snapshot recorded from
// the sample workspace (data-<lang>.json); a few actions (answering an
// approval, sending a message) change the snapshot so the click shows;
// anything else says it needs the app.
//
// Query: ?lang=en|zh  &phone (phone layout)  &theme=dark|light
(() => {
  const q = new URLSearchParams(location.search);
  const lang = q.get("lang") === "zh" ? "zh" : "en";
  const phone = q.has("phone");
  const theme = q.get("theme") || "dark";
  const zh = lang === "zh";
  const say = {
    app: zh ? "这是网页演示：下载 Paddock 即可真正运行" : "This is a web demo. Download Paddock to do this for real.",
    approved: zh ? "已批准（演示）" : "Approved (demo)",
    denied: zh ? "已拒绝（演示）" : "Denied (demo)",
    sent: zh ? "已发送（演示）" : "Sent (demo)",
    splitOnly: zh ? "演示里可以拆分「主控」这个对话" : "In the demo, split the Coordinator conversation",
  };

  // the deliverables' and attachments' files, recorded beside the snapshot
  // (named by ref, with the extension that gives them their type)
  globalThis.paddockFiles = (ref) => {
    const d = ref.startsWith("dlv:") && data && ws().deliverables.find((x) => "dlv:" + x.id === ref);
    const ext = d ? (d.path.match(/\.\w+$/) || [""])[0] : ref.startsWith("att:") ? ".png" : "";
    return "_files-" + lang + "/" + ref.replace(/[^\w.-]/g, "-") + ext;
  };

  // A browser has no window buttons where the macOS app has its traffic
  // lights: draw them in the space the top bar leaves for them.
  if (!phone) addEventListener("DOMContentLoaded", () => {
    const st = document.createElement("style");
    st.textContent = ".demo-lights{position:fixed;left:20px;top:20px;z-index:60;display:flex;gap:8px;pointer-events:none}" +
      ".demo-lights i{width:12px;height:12px;border-radius:50%;box-shadow:inset 0 0 0 .5px rgba(0,0,0,.25)}" +
      ".demo-lights i:nth-child(1){background:#ff5f57}.demo-lights i:nth-child(2){background:#febc2e}.demo-lights i:nth-child(3){background:#28c840}";
    document.head.appendChild(st);
    const l = document.createElement("div");
    l.className = "demo-lights"; l.innerHTML = "<i></i><i></i><i></i>";
    document.body.appendChild(l);
  });
  let data = null;
  const ready = fetch("data-" + lang + ".json").then((r) => r.json()).then((j) => { data = j; });
  const subs = new Map();
  const emit = (name, payload) => setTimeout(() => (subs.get(name) || []).forEach((f) => f(payload)), 0);
  const toast = (m) => emit("toast", m);
  const clone = (v) => (v == null ? v : JSON.parse(JSON.stringify(v)));
  const get = (m, args) => data[m + " " + JSON.stringify(args)];
  const ws = () => data["Paddock.Workspace []"];
  const now = () => new Date().toISOString();

  // Answering takes the approval off the board, and its session back to work.
  const answer = (ids, decision) => {
    const w = ws();
    const gone = w.approvals.filter((a) => ids.includes(a.id));
    w.approvals = w.approvals.filter((a) => !ids.includes(a.id));
    for (const a of gone) {
      const ag = w.agents.find((x) => x.id === a.session_id);
      if (ag && /wait|approv/.test(ag.status) && !w.approvals.some((x) => x.session_id === ag.id)) ag.status = "running";
      const s = ag && get("Paddock.Session", [ag.id]);
      if (s && s.agent) s.agent.status = ag.status;
    }
    emit("workspace:changed", Date.now());
    gone.forEach((a) => emit("session:changed", a.session_id));
    toast(/deny|reject/i.test(decision) ? say.denied : say.approved);
  };

  // Splitting: one split of the Coordinator's conversation was recorded
  // (suggested lines, their context, and the workspace after it started).
  const sp = () => data.__split || {};
  const splitKey = (id) => "Paddock.SplitState " + JSON.stringify([id]);

  const handlers = {
    "Paddock.SuggestSplit": (id) => { if (id !== "a-lead") { toast(say.splitOnly); return []; } return sp().suggest || []; },
    "Paddock.PreviewSplit": (id, lines) => (id === "a-lead" ? sp().preview || lines : lines),
    "Paddock.StartSplit": (id) => {
      if (id !== "a-lead") { toast(say.splitOnly); return []; }
      Object.assign(data, sp().after || {});
      emit("workspace:changed", Date.now());
      [id, ...(sp().ids || [])].forEach((x) => emit("session:changed", x));
      return sp().ids || [];
    },
    "Paddock.SplitState": (id) => data[splitKey(id)] ?? null,
    "Paddock.DismissSplitHint": (id) => { const st = data[splitKey(id)]; if (st) delete st.hint; emit("session:changed", id); return null; },
    "Shell.Platform": () => ({
      ...get("Shell.Platform", []), os: phone ? "ios" : "darwin", layout: phone ? "phone" : "desktop",
      native_chrome: false, terminal: false, vibrancy: false, language: lang,
    }),
    "Shell.Settings": () => ({ ...get("Shell.Settings", []), theme, language: lang, onboarded: true }),
    "Shell.SaveSettings": (s) => { data["Shell.Settings []"] = s; emit("settings:changed", s); return s; },
    "Shell.SetRoute": () => null,
    "Shell.Ready": () => null,
    "Shell.ShowTab": () => null,
    "Paddock.SetView": () => null,
    "Paddock.OlderItems": () => [],
    "Paddock.Answer": (id, d) => answer([id], d),
    "Paddock.AnswerBatch": (ids, d) => answer(ids, d),
    "Paddock.AnswerWith": (in_) => answer([in_.id], in_.decision || ""),
    "Paddock.ListConversations": (f, query) => {
      let rows = clone(get("Paddock.ListConversations", [{}, ""])) || [];
      for (const [k, v] of Object.entries(f || {})) if (v && k !== "since" && k !== "archived") rows = rows.filter((r) => String(r[k] ?? "") === v);
      if (query) rows = rows.filter((r) => (r.name + " " + r.title).toLowerCase().includes(query.toLowerCase()));
      return rows;
    },
    "Paddock.Prompt": (id, in_) => {
      const s = get("Paddock.Session", [id]);
      if (s && in_?.text) {
        s.items = s.items || [];
        s.items.push({ id: "demo-" + Date.now(), kind: "user", text: in_.text, time: now() });
        emit("session:changed", id);
      }
      toast(say.sent);
      return null;
    },
  };

  const callWith = async (method, args) => {
    await ready;
    if (handlers[method]) return clone(handlers[method](...(args || [])));
    const hit = data[method + " " + JSON.stringify(args || [])];
    if (hit !== undefined) return clone(hit);
    // a read we have no record of: the same method with any arguments, else nothing
    const any = Object.keys(data).find((k) => k.startsWith(method + " "));
    if (any && /^(Paddock\.(Session|Diff|SplitState)|Shell\.)/.test(method)) return null;
    if (any) return clone(data[any]);
    toast(say.app);
    return null;
  };

  const on = (name, f) => {
    if (!subs.has(name)) subs.set(name, new Set());
    subs.get(name).add(f);
    return () => subs.get(name).delete(f);
  };
  const noop = async () => {};
  globalThis.mygo = {
    platform: "darwin", windowId: 1, version: "0.11.1", locale: lang, dir: "ltr", windowActive: true,
    preferences: { accent: "#007aff", reduceMotion: false, reduceTransparency: false, highContrast: false, textScale: 1 },
    call: (m, ...a) => callWith(m, a),
    callWith: (m, a) => callWith(m, a),
    channel: () => ({ close() {} }),
    source: () => ({ close() {} }),
    on,
    once: (n, f) => { const off = on(n, (p) => { off(); f(p); }); return off; },
    window: new Proxy({}, { get: () => noop }),
  };
})();
