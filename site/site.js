// The showcase's screenshots, a carousel wherever the live demo does not
// run (a narrow window, a touch screen): the tabs name the three and show
// which is on, with a progress line; it turns every few seconds while in
// view, stops for good at a click or a swipe, and never turns by itself
// for reduced motion. The box has its size before the pictures load.
// Then the download button named for this OS, and sections fading in as
// they scroll into view.
for (const sc of document.querySelectorAll(".showcase")) {
  const tabs = [...sc.querySelectorAll(".tabs button")];
  const shots = [...sc.querySelectorAll(".shots img")];
  const note = sc.querySelector(".tabnote");
  const dur = 6500;
  sc.style.setProperty("--dur", dur + "ms");
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  let i = 0, timer = 0, auto = !still, held = false;
  if (!auto) sc.classList.add("paused");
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
  const hold = (k) => { held = true; auto = false; sc.classList.add("paused"); show(k); };
  // the live demo stands in for the pictures while it is there; after it,
  // they turn again unless someone chose one
  sc.addEventListener("demo:on", () => { auto = false; clearTimeout(timer); sc.classList.add("paused"); });
  sc.addEventListener("demo:off", () => { if (!held && !still) { auto = true; sc.classList.remove("paused"); show(i); } });
  tabs.forEach((t, k) => t.addEventListener("click", () => hold(k)));
  // a swipe across the pictures turns them (not while the live demo is there)
  const box = sc.querySelector(".shots");
  let x0 = null, y0 = 0;
  box?.addEventListener("touchstart", (e) => { if (!sc.classList.contains("is-live")) { x0 = e.touches[0].clientX; y0 = e.touches[0].clientY; } }, { passive: true });
  box?.addEventListener("touchend", (e) => {
    if (x0 === null) return;
    const dx = e.changedTouches[0].clientX - x0, dy = e.changedTouches[0].clientY - y0;
    x0 = null;
    if (Math.abs(dx) > 40 && Math.abs(dx) > Math.abs(dy)) hold(i + (dx < 0 ? 1 : -1));
  });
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

// The language menu: the globe opens the list of the site's languages.
for (const pick of document.querySelectorAll(".lang-pick")) {
  const btn = pick.querySelector(".lang"), menu = pick.querySelector(".lang-menu");
  const close = (focus) => { if (menu.hidden) return; menu.hidden = true; btn.setAttribute("aria-expanded", "false"); if (focus) btn.focus(); };
  btn.addEventListener("click", () => {
    if (!menu.hidden) return close();
    menu.hidden = false; btn.setAttribute("aria-expanded", "true");
    (menu.querySelector('[aria-checked="true"]') || menu.querySelector("a"))?.focus();
  });
  menu.addEventListener("keydown", (e) => {
    const l = [...menu.querySelectorAll("a")], at = l.indexOf(document.activeElement);
    if (e.key === "ArrowDown") { e.preventDefault(); l[(at + 1) % l.length].focus(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); l[(at - 1 + l.length) % l.length].focus(); }
    else if (e.key === "Escape") { e.preventDefault(); close(true); }
  });
  document.addEventListener("click", (e) => { if (!pick.contains(e.target)) close(); });
}

// The downloads come from Paddock's own domain (dl.paddock.ing keeps a copy
// of every release's files, for people who cannot reach GitHub), which also
// says what the latest release holds; GitHub is asked only if it does not
// answer. Each menu item links straight to its file (the names carry the
// version), and the big button to this device's own: the APK on Android,
// the installer on a desktop (a Mac's Apple silicon build: the browser does
// not say which chip). iOS has no file. Offline, the links keep the release
// page.
const DL = "https://dl.paddock.ing";
const release = () =>
  fetch(DL + "/latest.json").then((r) => (r.ok ? r.json() : Promise.reject()))
    .then((rel) => rel.assets.map((a) => ({ name: a.name, url: `${DL}/${rel.tag}/${a.name}` })))
    .catch(() => fetch("https://api.github.com/repos/ChengAoShen/Paddock/releases/latest", { headers: { Accept: "application/vnd.github+json" } })
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then((rel) => rel.assets.map((a) => ({ name: a.name, url: a.browser_download_url }))));
// An iPhone or iPad gets the App Store's page: there is no file for it.
if (os === "ios") for (const a of document.querySelectorAll(".dl-main")) a.href = "https://apps.apple.com/app/id6844312808";
// (only where there are download links: the docs have none)
if (document.querySelector("[data-asset], .dl-main")) release().then((files) => {
  for (const a of document.querySelectorAll("[data-asset]")) {
    // patterns in order of preference, " || " between them
    for (const p of a.dataset.asset.split(" || ")) {
      const re = new RegExp(p), f = files.find((x) => re.test(x.name));
      if (f) { a.href = f.url; break; }
    }
  }
  const mine = { android: /-android\.apk$/, windows: /^paddock-setup-.*-amd64\.exe$/, linux: /_amd64\.deb$/, mac: /-arm64\.dmg$|^paddock-[0-9.]+\.dmg$/ }[os];
  const file = mine && files.find((x) => mine.test(x.name));
  if (file) for (const a of document.querySelectorAll(".dl-main")) a.href = file.url;
}).catch(() => {});

const io = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) { e.target.classList.add("in"); io.unobserve(e.target); } }),
  { threshold: 0.15, rootMargin: "0px 0px -60px 0px" });
document.querySelectorAll(".rv").forEach((el) => io.observe(el));

// The live demo: on a desktop-sized screen the showcase and the phone run
// the app's own native UI, compiled to WebAssembly (demo/, the sample
// workspace, nothing leaves the browser), in place of their screenshots,
// which stay as the poster until the app has drawn. It takes ?lang=,
// &phone and the route in the fragment, and follows the fragment when it
// changes; it draws its own macOS window buttons. Narrower than 900 (or
// on a touch screen) the screenshots are a carousel instead; a window made
// narrower stops the demo and unloads it, a wider one starts it.
{
  const base = new URL("demo/", document.currentScript?.src || location.href);
  const zh = document.documentElement.lang.startsWith("zh");
  const big = matchMedia("(min-width: 900px) and (pointer: fine)");
  // what start() made, undone by stop()
  let stops = [];
  const undo = (f) => stops.push(f);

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
    const ro = new ResizeObserver(fit);
    ro.observe(box); fit();
    f.addEventListener("load", () => {
      // shown once the app has drawn its first page (it sets data-drawn)
      // onReady once; a reload (the demo's reset) only shows it again
      const wait = (n) => !f.isConnected ? 0 : f.contentDocument?.documentElement.dataset.drawn || n > 300 ? (box.classList.add("is-live"), f.style.opacity = "", ready || (ready = true, onReady?.(f))) : setTimeout(() => wait(n + 1), 100);
      wait(0);
    });
    box.appendChild(f);
    undo(() => { ro.disconnect(); f.remove(); box.classList.remove("is-live"); });
    return f;
  };

  const start = () => {
    const sc = document.querySelector(".showcase");
    if (sc) {
      const box = sc.querySelector(".shots");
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
      // A few things to try: each opens its page in the demo.
      const tries = zh
        ? [["批准一个请求", "#/board?view=graph"], ["看子 Agent 干活", "#/session/a-lead"], ["给 Agent 发消息", "#/session/a-backend"], ["额度", "#/quotas"], ["交付物", "#/deliverables"], ["看汇报", "#/reports"]]
        : [["Approve a request", "#/board?view=graph"], ["Watch a sub-agent", "#/session/a-lead"], ["Message an agent", "#/session/a-backend"], ["Quotas", "#/quotas"], ["Deliverables", "#/deliverables"], ["Read the reports", "#/reports"]];
      const row = document.createElement("div");
      row.className = "try";
      row.innerHTML = `<span>${zh ? "试试：" : "Try:"}</span>` + tries.map(([t]) => `<button type="button">${t}</button>`).join("");
      win.after(row);
      undo(() => { pill.remove(); tools.remove(); row.remove(); sc.classList.remove("is-live"); document.removeEventListener("fullscreenchange", fullLabel); sc.dispatchEvent(new Event("demo:off")); });
      live(box, 1280, 800, "", "#/board?view=graph", (f) => {
        sc.classList.add("is-live");
        reset.addEventListener("click", () => {
          f.style.opacity = 0;
          f.contentWindow.location.hash = "#/board?view=graph";
          f.contentWindow.location.reload();
        });
        row.querySelectorAll("button").forEach((b, i) => b.addEventListener("click", () => {
          f.contentWindow.location.hash = tries[i][1];
        }));
        // the demo has its own view switch: the tabs and their turning are for the screenshots
        sc.dispatchEvent(new Event("demo:on"));
      });
    }

    for (const scr of document.querySelectorAll(".phone .scr")) {
      const tabs = zh ? ["看板", "对话", "订阅", "我的"] : ["Board", "Conversations", "Subscriptions", "Me"];
      const routes = ["#/board", "#/sessions", "#/quotas", "#/me"];
      const first = +(scr.dataset.tab || 0);
      const icons = [
        '<rect x="3" y="4" width="7" height="7" rx="1.5"/><rect x="14" y="4" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
        '<path d="M4 5h16v11H9l-5 4z"/>',
        '<path d="M4 18a8 8 0 1 1 16 0"/><path d="M12 18l4-5"/>',
        '<circle cx="12" cy="8" r="4"/><path d="M4 21c1.5-4 4.5-6 8-6s6.5 2 8 6"/>',
      ];
      const bar = document.createElement("nav");
      bar.className = "ptabs";
      bar.innerHTML = tabs.map((t, i) => `<button type="button"${i === first ? ' class="on"' : ""}><svg viewBox="0 0 24 24">${icons[i]}</svg>${t}</button>`).join("");
      const status = document.createElement("div");
      status.className = "pstatus"; status.innerHTML = "<b>9:41</b><span></span>";
      const holder = document.createElement("div"); holder.className = "pview";
      scr.append(status, holder, bar);
      undo(() => { status.remove(); holder.remove(); bar.remove(); });
      live(holder, 375, 708, "&phone", scr.dataset.route || "#/board", (f) => {
        bar.querySelectorAll("button").forEach((b, i) => b.addEventListener("click", () => {
          bar.querySelector(".on")?.classList.remove("on"); b.classList.add("on");
          f.contentWindow.location.hash = routes[i];
        }));
      }, true);
    }
  };
  const stop = () => { const s = stops; stops = []; s.reverse().forEach((f) => f()); };
  if (big.matches) start();
  big.addEventListener("change", () => (big.matches ? start() : stop()));
}
