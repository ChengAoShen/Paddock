// The docs (made by site/tools/docgen): the search over search.json, the
// sidebar as a drawer on a narrow screen, a copy button on code, and the
// current heading in "On this page".
{
  const docs = document.body.dataset.docs || "";
  const zh = document.body.dataset.lang === "zh";

  // Search: "/" or ⌘K (Ctrl+K) to type; every word must be in the section.
  const box = document.querySelector(".dsearch");
  const input = box?.querySelector("input");
  const list = box?.querySelector(".dresults");
  let index = null, hits = [], sel = 0;
  const load = () => index || (index = fetch(docs + "search.json").then((r) => r.json()).catch(() => []));
  const esc = (s) => s.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const mark = (s, words) => {
    let h = esc(s);
    for (const w of words) h = h.replace(new RegExp(esc(w).replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "gi"), (m) => `<mark>${m}</mark>`);
    return h;
  };
  const snippet = (text, w) => {
    const i = text.toLowerCase().indexOf(w);
    if (i < 0) return text.slice(0, 110);
    const a = Math.max(0, i - 40);
    return (a > 0 ? "…" : "") + text.slice(a, a + 120) + (a + 120 < text.length ? "…" : "");
  };
  const show = () => {
    sel = Math.min(sel, Math.max(0, hits.length - 1));
    const words = input.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    list.innerHTML = hits.length
      ? hits.map((e, i) => `<a role="option" href="${docs}${e.u}" aria-selected="${i === sel}"><b>${mark(e.h || e.p, words)}</b>${e.h ? `<small>${esc(e.p)}</small> · ` : ""}${mark(snippet(e.t, words[0] || ""), words)}</a>`).join("")
      : `<div class="empty">${zh ? "没有找到" : "Nothing found"}</div>`;
    list.hidden = !input.value.trim();
  };
  const search = async () => {
    const all = await load();
    const words = input.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) { list.hidden = true; return; }
    hits = all.map((e) => {
      const p = e.p.toLowerCase(), h = (e.h || "").toLowerCase(), t = e.t.toLowerCase();
      let score = 0;
      for (const w of words) {
        if (!(p + " " + h + " " + t).includes(w)) return null;
        score += (h.includes(w) ? 4 : 0) + (p.includes(w) ? 2 : 0) + (t.includes(w) ? 1 : 0);
      }
      return { e, score };
    }).filter(Boolean).sort((a, b) => b.score - a.score).slice(0, 8).map((x) => x.e);
    sel = 0;
    show();
  };
  if (input) {
    input.addEventListener("focus", load);
    input.addEventListener("input", search);
    input.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown" && hits.length) { e.preventDefault(); sel = (sel + 1) % hits.length; show(); }
      else if (e.key === "ArrowUp" && hits.length) { e.preventDefault(); sel = (sel - 1 + hits.length) % hits.length; show(); }
      else if (e.key === "Enter" && hits[sel] && !list.hidden) { e.preventDefault(); location.href = docs + hits[sel].u; }
      else if (e.key === "Escape") { input.value = ""; list.hidden = true; input.blur(); }
    });
    document.addEventListener("click", (e) => { if (!box.contains(e.target)) list.hidden = true; });
    document.addEventListener("keydown", (e) => {
      const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName);
      if ((e.key === "/" && !typing) || (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey))) {
        e.preventDefault();
        side?.classList.add("open"); menu?.setAttribute("aria-expanded", "true");
        input.focus(); input.select();
      }
    });
  }

  // The sidebar is a drawer on a narrow screen.
  const side = document.querySelector(".dside");
  const menu = document.querySelector(".dmenu");
  menu?.addEventListener("click", (e) => {
    e.stopPropagation();
    const open = side.classList.toggle("open");
    menu.setAttribute("aria-expanded", String(open));
  });
  document.addEventListener("click", (e) => {
    if (side?.classList.contains("open") && !side.contains(e.target)) { side.classList.remove("open"); menu?.setAttribute("aria-expanded", "false"); }
  });

  // Copy on every code block.
  for (const pre of document.querySelectorAll(".prose pre")) {
    const b = document.createElement("button");
    b.type = "button"; b.className = "copy"; b.textContent = zh ? "复制" : "Copy";
    b.addEventListener("click", () => navigator.clipboard?.writeText(pre.querySelector("code").innerText).then(() => {
      b.textContent = zh ? "已复制" : "Copied";
      setTimeout(() => (b.textContent = zh ? "复制" : "Copy"), 1400);
    }));
    pre.appendChild(b);
  }

  // "On this page": the heading last scrolled past is the current one.
  const toc = [...document.querySelectorAll(".dtoc a")];
  const heads = toc.map((a) => document.getElementById(decodeURIComponent(a.hash.slice(1)))).filter(Boolean);
  if (heads.length) {
    const mark = () => {
      let cur = 0;
      heads.forEach((h, i) => { if (h.getBoundingClientRect().top < 120) cur = i; });
      toc.forEach((a, i) => a.classList.toggle("on", i === cur));
    };
    addEventListener("scroll", mark, { passive: true });
    mark();
  }
}
