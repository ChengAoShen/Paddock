// The showcase's tabs (they turn every few seconds until one is clicked,
// with a progress line under the current one), the download button named
// for this OS, and sections fading in as they scroll into view.
for (const sc of document.querySelectorAll(".showcase")) {
  const tabs = [...sc.querySelectorAll(".tabs button")];
  const shots = [...sc.querySelectorAll(".shots img")];
  const note = sc.querySelector(".tabnote");
  const dur = 5200;
  sc.style.setProperty("--dur", dur + "ms");
  let i = 0, timer = 0, auto = true;
  const show = (n) => {
    i = (n + tabs.length) % tabs.length;
    tabs.forEach((t, k) => t.setAttribute("aria-selected", String(k === i)));
    shots.forEach((s, k) => s.classList.toggle("on", k === i));
    if (note && note.textContent !== (tabs[i].dataset.note || "")) { note.style.opacity = 0; setTimeout(() => { note.textContent = tabs[i].dataset.note || ""; note.style.opacity = 1; }, 220); }
    // restart the progress line
    const bar = tabs[i].querySelector("i"); if (bar) { bar.style.animation = "none"; void bar.offsetWidth; bar.style.animation = ""; }
    clearTimeout(timer);
    if (auto) timer = setTimeout(() => show(i + 1), dur);
  };
  tabs.forEach((t, k) => t.addEventListener("click", () => { auto = false; sc.classList.add("paused"); show(k); }));
  // decode every shot up front, so a switch never waits on one
  shots.forEach((s) => s.decode?.().catch(() => {}));
  // turn only while the showcase is in view; coming back resumes the wait
  new IntersectionObserver(([e]) => {
    clearTimeout(timer);
    if (e.isIntersecting && auto) timer = setTimeout(() => show(i + 1), dur);
  }, { threshold: 0.3 }).observe(sc);
}

// Opened from disk, a folder link shows the folder's listing, not its page.
if (location.protocol === "file:")
  for (const a of document.querySelectorAll("a[href]")) {
    const h = a.getAttribute("href");
    if (!/^[a-z]+:|^#/i.test(h) && /(^|\/)\.{0,2}$|\/$/.test(h.split("#")[0])) a.setAttribute("href", h.replace(/\/?(#|$)/, (m, x) => "/index.html" + x).replace(/^\/index/, "index").replace(/^\.\/index/, "./index"));
  }

const ua = navigator.userAgent;
const os = /Windows/i.test(ua) ? "windows" : /Android/i.test(ua) ? "android" : /iPhone|iPad/i.test(ua) ? "ios" : /Linux/i.test(ua) ? "linux" : "mac";
for (const el of document.querySelectorAll("[data-os-label]")) {
  const labels = JSON.parse(el.getAttribute("data-os-label"));
  const span = el.querySelector("span") || el;
  if (labels[os]) span.textContent = labels[os];
}

// The menu beside each download button: every platform's installer.
for (const split of document.querySelectorAll(".dl-split")) {
  const more = split.querySelector(".dl-more"), menu = split.querySelector(".dl-menu");
  const items = () => [...menu.querySelectorAll(".dl-item")];
  const close = (focus) => { if (menu.hidden) return; menu.hidden = true; more.setAttribute("aria-expanded", "false"); if (focus) more.focus(); };
  more.addEventListener("click", () => {
    if (!menu.hidden) return close();
    menu.hidden = false; more.setAttribute("aria-expanded", "true"); items()[0]?.focus();
  });
  menu.addEventListener("keydown", (e) => {
    const l = items(), at = l.indexOf(document.activeElement);
    if (e.key === "ArrowDown") { e.preventDefault(); l[(at + 1) % l.length].focus(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); l[(at - 1 + l.length) % l.length].focus(); }
    else if (e.key === "Escape") { e.preventDefault(); close(true); }
  });
  document.addEventListener("click", (e) => { if (!split.contains(e.target)) close(); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") close(); });
}

// The GitHub buttons show the star count; offline or rate-limited, they stay plain.
fetch("https://api.github.com/repos/ChengAoShen/Paddock", { headers: { Accept: "application/vnd.github+json" } })
  .then((r) => (r.ok ? r.json() : null)).then((j) => {
    const n = j?.stargazers_count; if (typeof n !== "number") return;
    const t = n >= 1000 ? (n / 1000).toFixed(n >= 10000 ? 0 : 1) + "k" : String(n);
    document.querySelectorAll(".star-count").forEach((c) => { c.textContent = t; c.hidden = false; });
  }).catch(() => {});

const io = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) { e.target.classList.add("in"); io.unobserve(e.target); } }),
  { threshold: 0.15, rootMargin: "0px 0px -60px 0px" });
document.querySelectorAll(".rv").forEach((el) => io.observe(el));

// The live demo: on a desktop-sized screen the showcase and the phone run
// the real pages (demo/, sample data, nothing leaves the browser) in place
// of their screenshots, which stay as the poster until the pages are up.
{
  const base = new URL("demo/", document.currentScript?.src || location.href);
  const zh = document.documentElement.lang.startsWith("zh");
  const big = matchMedia("(min-width: 900px) and (pointer: fine)").matches;
  const views = ["graph", "timeline", "columns"];

  // An iframe drawn at the app's own size, scaled to fit its box.
  const live = (box, w, h, query, hash, onReady, fill = false) => {
    const f = document.createElement("iframe");
    let ready = false;
    f.className = "live"; f.title = zh ? "Paddock 实时演示" : "Paddock live demo";
    f.width = w; f.height = h; f.loading = "lazy";
    f.src = base.href + "?lang=" + (zh ? "zh" : "en") + query + hash;
    // the width is the app's; a box with its own height gets the page that tall
    // full screen, the app takes the screen at its own size, unscaled
    const fit = () => {
      if (document.fullscreenElement?.contains(box)) { f.style.setProperty("--s", 1); f.style.width = box.clientWidth + "px"; f.style.height = box.clientHeight + "px"; return; }
      const k = box.clientWidth / w; f.style.setProperty("--s", k); f.style.width = "";
      f.style.height = fill ? box.clientHeight / k + "px" : "";
    };
    new ResizeObserver(fit).observe(box); fit();
    f.addEventListener("load", () => {
      // shown once the app has drawn its first page
      // onReady once; a reload (the demo's reset) only shows it again
      const wait = (n) => f.contentDocument?.querySelector("#app > *") || n > 60 ? (box.classList.add("is-live"), f.style.opacity = "", ready || (ready = true, onReady?.(f)), f.dispatchEvent(new Event("drawn"))) : setTimeout(() => wait(n + 1), 100);
      wait(0);
    });
    box.appendChild(f);
    return f;
  };

  const sc = document.querySelector(".showcase");
  if (big && sc) {
    const box = sc.querySelector(".shots");
    const tabs = [...sc.querySelectorAll(".tabs button")];
    const pill = document.createElement("span");
    pill.className = "live-pill"; pill.textContent = zh ? "实时演示 · 随便点" : "Live demo · click around";
    sc.querySelector(".tabs").after(pill);
    const win = sc.querySelector(".window");
    const full = document.createElement("button");
    full.type = "button"; full.className = "full";
    const fullLabel = () => { const on = !!document.fullscreenElement; full.innerHTML = (on ? '<svg viewBox="0 0 16 16"><path d="M6 2v4H2M10 2v4h4M6 14v-4H2M10 14v-4h4"/></svg>' : '<svg viewBox="0 0 16 16"><path d="M2 6V2h4M14 6V2h-4M2 10v4h4M14 10v4h-4"/></svg>') + (on ? (zh ? "退出全屏" : "Exit full screen") : (zh ? "全屏" : "Full screen")); };
    fullLabel();
    full.addEventListener("click", () => document.fullscreenElement ? document.exitFullscreen() : win.requestFullscreen?.().catch(() => {}));
    document.addEventListener("fullscreenchange", fullLabel);
    // Reset: the demo back as it opened (the sample data is read afresh)
    const reset = document.createElement("button");
    reset.type = "button"; reset.className = "reset";
    reset.innerHTML = '<svg viewBox="0 0 16 16"><path d="M2.5 8a5.5 5.5 0 1 0 1.7-4M2.5 2v3h3"/></svg>' + (zh ? "重置" : "Reset");
    const tools = document.createElement("div");
    tools.className = "demo-tools"; tools.append(reset, full);
    win.appendChild(tools);
    // A few things to try: each opens its page and points at what to click.
    const tries = zh
      ? [["批准一个请求", "#/board?view=graph", ".apcard .primary"], ["看子 Agent 干活", "#/session/a-lead", ".subcard"], ["给 Agent 发消息", "#/session/a-backend", ".cbox"], ["拆分一个对话", "#/session/a-lead", ".sp-hint"], ["订阅与额度", "#/quotas", ""], ["开一个新团队", "#/new", ""]]
      : [["Approve a request", "#/board?view=graph", ".apcard .primary"], ["Watch a sub-agent", "#/session/a-lead", ".subcard"], ["Message an agent", "#/session/a-backend", ".cbox"], ["Split a conversation", "#/session/a-lead", ".sp-hint"], ["Quotas", "#/quotas", ""], ["Start a team", "#/new", ""]];
    const row = document.createElement("div");
    row.className = "try";
    row.innerHTML = `<span>${zh ? "试试：" : "Try:"}</span>` + tries.map(([t]) => `<button type="button">${t}</button>`).join("");
    win.after(row);
    live(box, 1280, 800, "", "#/board?view=graph", (f) => {
      sc.classList.add("is-live");
      // the hint's style goes into each load of the demo
      const hintStyle = () => {
        const st = f.contentDocument.createElement("style");
        st.textContent = ".demo-hint{outline:2px solid #0a84ff!important;outline-offset:3px;border-radius:10px;animation:demohint 1.2s ease-in-out 3}@keyframes demohint{50%{outline-color:rgba(10,132,255,.25);outline-offset:7px}}";
        f.contentDocument.head.appendChild(st);
      };
      hintStyle(); f.addEventListener("drawn", hintStyle);
      // scrollIntoView would scroll the website too: move only the demo's own scroller
      const into = (e) => {
        for (let p = e.parentElement; p; p = p.parentElement) {
          if (p.scrollHeight > p.clientHeight + 4 && /auto|scroll/.test(f.contentWindow.getComputedStyle(p).overflowY)) {
            const r = e.getBoundingClientRect(), pr = p.getBoundingClientRect();
            if (r.top < pr.top || r.bottom > pr.bottom) p.scrollBy({ top: r.top - pr.top - (pr.height - r.height) / 2, behavior: "smooth" });
            return;
          }
        }
      };
      reset.addEventListener("click", () => {
        f.style.opacity = 0;
        f.contentWindow.location.hash = "#/board?view=graph";
        f.contentWindow.location.reload();
      });
      const hold = () => { if (!sc.classList.contains("paused")) sc.querySelector(".tabs button[aria-selected='true']")?.click(); };
      row.querySelectorAll("button").forEach((b, i) => b.addEventListener("click", () => {
        hold();
        const [, hash, sel] = tries[i];
        f.contentWindow.location.hash = hash;
        const d = f.contentDocument;
        d.querySelectorAll(".demo-hint").forEach((e) => e.classList.remove("demo-hint"));
        if (!sel) return;
        // the page draws after the route changes: wait for the element
        let n = 0;
        const find = () => { const e = d.querySelector(sel); if (e) { into(e); e.classList.add("demo-hint"); setTimeout(() => e.classList.remove("demo-hint"), 4000); } else if (n++ < 30) setTimeout(find, 100); };
        setTimeout(find, 150);
      }));
      // the demo has its own view switch: the tabs and their turning are for the screenshots
      hold();
    });
  }

  const scr = document.querySelector(".phone .scr");
  if (big && scr) {
    const tabs = zh ? ["看板", "对话", "额度", "我"] : ["Board", "Chats", "Quotas", "Me"];
    const routes = ["#/board", "#/sessions", "#/quotas", "#/me"];
    const icons = [
      '<rect x="3" y="4" width="7" height="7" rx="1.5"/><rect x="14" y="4" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
      '<path d="M4 5h16v11H9l-5 4z"/>',
      '<path d="M4 18a8 8 0 1 1 16 0"/><path d="M12 18l4-5"/>',
      '<circle cx="12" cy="8" r="4"/><path d="M4 21c1.5-4 4.5-6 8-6s6.5 2 8 6"/>',
    ];
    const bar = document.createElement("nav");
    bar.className = "ptabs";
    bar.innerHTML = tabs.map((t, i) => `<button type="button"${i ? "" : ' class="on"'}><svg viewBox="0 0 24 24">${icons[i]}</svg>${t}</button>`).join("");
    const status = document.createElement("div");
    status.className = "pstatus"; status.innerHTML = "<b>9:41</b><span></span>";
    const holder = document.createElement("div"); holder.className = "pview";
    scr.append(status, holder, bar);
    live(holder, 375, 708, "&phone", "#/board", (f) => {
      bar.querySelectorAll("button").forEach((b, i) => b.addEventListener("click", () => {
        bar.querySelector(".on")?.classList.remove("on"); b.classList.add("on");
        f.contentWindow.location.hash = routes[i];
      }));
    }, true);
  }
}
