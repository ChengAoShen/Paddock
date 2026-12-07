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
fetch("https://api.github.com/repos/CatVinci-Studio/Paddock", { headers: { Accept: "application/vnd.github+json" } })
  .then((r) => (r.ok ? r.json() : null)).then((j) => {
    const n = j?.stargazers_count; if (typeof n !== "number") return;
    const t = n >= 1000 ? (n / 1000).toFixed(n >= 10000 ? 0 : 1) + "k" : String(n);
    document.querySelectorAll(".star-count").forEach((c) => { c.textContent = t; c.hidden = false; });
  }).catch(() => {});

const io = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) { e.target.classList.add("in"); io.unobserve(e.target); } }),
  { threshold: 0.15, rootMargin: "0px 0px -60px 0px" });
document.querySelectorAll(".rv").forEach((el) => io.observe(el));
