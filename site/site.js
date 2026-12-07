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

const ua = navigator.userAgent;
const os = /Windows/i.test(ua) ? "windows" : /Android/i.test(ua) ? "android" : /iPhone|iPad/i.test(ua) ? "ios" : /Linux/i.test(ua) ? "linux" : "mac";
for (const el of document.querySelectorAll("[data-os-label]")) {
  const labels = JSON.parse(el.getAttribute("data-os-label"));
  const span = el.querySelector("span") || el;
  if (labels[os]) span.textContent = labels[os];
}

const io = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) { e.target.classList.add("in"); io.unobserve(e.target); } }),
  { threshold: 0.15, rootMargin: "0px 0px -60px 0px" });
document.querySelectorAll(".rv").forEach((el) => io.observe(el));
