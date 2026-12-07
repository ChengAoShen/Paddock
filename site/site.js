// Tabs for the three views, and the download button named for this OS.
for (const tabs of document.querySelectorAll("[role=tablist]")) {
  const buttons = [...tabs.querySelectorAll("button[role=tab]")];
  const show = (b) => {
    for (const x of buttons) {
      const on = x === b;
      x.setAttribute("aria-selected", String(on));
      document.getElementById(x.getAttribute("aria-controls")).hidden = !on;
    }
  };
  for (const b of buttons) b.addEventListener("click", () => show(b));
}

const ua = navigator.userAgent;
const os = /Windows/i.test(ua) ? "windows" : /Android/i.test(ua) ? "android" : /iPhone|iPad/i.test(ua) ? "ios" : /Linux/i.test(ua) ? "linux" : "mac";
for (const el of document.querySelectorAll("[data-os-label]")) {
  const labels = JSON.parse(el.getAttribute("data-os-label"));
  if (labels[os]) el.textContent = labels[os];
}
