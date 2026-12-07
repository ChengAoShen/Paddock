// Deliverables (CONCEPTS §5.5): what agents produced, viewed in place —
// images, PDFs (pdf.js), markdown, code, diffs, and HTML prototypes in a
// sandboxed frame that can run its own scripts but reach nothing else.

import { useEffect, useRef, useState } from "preact/hooks";
import type { Deliverable } from "../mygo";
import { useWorkspace, navigate, ago, bytes, nativeChrome, isPhone, back } from "../lib";
import { Logo, Icon, Diff, Empty } from "../ui";
import { Loading } from "./board";
import { fileSrc, md, kindIcon } from "./session";

export function Deliverables({ id }: { id?: string }) {
  const w = useWorkspace();
  const [filter, setFilter] = useState("all");
  if (!w) return <Loading />;
  const list = [...w.deliverables].sort((a, b) => b.created.localeCompare(a.created)).filter((d) => filter === "all" || d.task_id === filter);
  const sel = w.deliverables.find((d) => d.id === id);

  if (isPhone() && sel) return <div class="viewer" style={{ height: "100%" }}>
    <div class="backbar"><button class="btn ghost" style={{ color: "var(--accent)" }} onClick={() => back("/deliverables")}><Icon name="chevron.left" size={16} />Back</button></div>
    <Viewer d={sel} />
  </div>;

  const grid = <div class="scroll">
    {nativeChrome() && <div class="edge" style={{ right: sel ? "58%" : 0 }} />}
    <div class="page wide">
      <div class="pagehead"><div class="grow"><h1>Deliverables</h1><div class="sub">Screenshots, documents, prototypes and patches the agents shared.</div></div></div>
      <div class="row" style={{ marginBottom: 12 }}>
        <select class="input" style={{ width: 280 }} value={filter} onChange={(e) => setFilter((e.target as HTMLSelectElement).value)}>
          <option value="all">All tasks</option>
          {w.tasks.filter((t) => w.deliverables.some((d) => d.task_id === t.id)).map((t) => <option key={t.id} value={t.id}>{t.title}</option>)}
        </select>
        <span class="faint small">{list.length} item{list.length === 1 ? "" : "s"}</span>
      </div>
      {list.length === 0 ? <Empty title="Nothing delivered yet">Agents share files with the paddock_deliver tool; they appear here and in the conversation.</Empty>
        : <div class="dgrid">{list.map((d) => {
          const t = w.tasks.find((x) => x.id === d.task_id);
          return <div key={d.id} class={"card dcard click" + (d.id === id ? " on" : "")} onClick={() => navigate("/deliverables/" + d.id, !!id)}>
            <div class="thumb">{d.kind === "image" ? <img src={fileSrc("dlv:" + d.id)} alt="" loading="lazy" /> : <span class="kind"><Icon name={kindIcon[d.kind] ?? "doc"} size={34} /></span>}</div>
            <div style={{ padding: "9px 11px" }}>
              <div class="nowrap" style={{ fontWeight: 600 }}>{d.title}</div>
              <div class="row" style={{ marginTop: 4 }}><Logo icon={d.icon} name={d.agent} size={12} /><span class="faint tiny nowrap grow">{d.agent} · {t?.title}</span></div>
              <div class="row faint tiny" style={{ marginTop: 3 }}><span class="toolk">{d.kind}</span><span>v{d.version}</span><span class="spacer" /><span>{ago(d.created)}</span></div>
            </div>
          </div>;
        })}</div>}
    </div>
  </div>;

  if (!sel) return grid;
  return <div style={{ display: "grid", gridTemplateColumns: "42% 58%", height: "100%" }}>
    <div style={{ minWidth: 0, display: "flex", flexDirection: "column", minHeight: 0 }}>{grid}</div>
    <div style={{ borderLeft: "1px solid var(--border)", minHeight: 0, display: "flex", flexDirection: "column", paddingTop: nativeChrome() ? "var(--toolbar)" : 0 }}>
      <Viewer d={sel} onClose={() => navigate("/deliverables", true)} />
    </div>
  </div>;
}

function Viewer({ d, onClose }: { d: Deliverable; onClose?: () => void }) {
  const src = fileSrc("dlv:" + d.id);
  return <div class="viewer">
    <div class="row" style={{ padding: "10px 14px" }}>
      <Logo icon={d.icon} name={d.agent} size={18} />
      <div class="grow" style={{ minWidth: 0 }}>
        <div class="nowrap" style={{ fontWeight: 600 }}>{d.title}</div>
        <div class="faint tiny mono nowrap">{d.path} · v{d.version} · {bytes(d.size)}</div>
      </div>
      <a class="btn sm" href={src} download={d.path.split("/").pop()}>Save</a>
      {onClose && <button class="btn sm ghost" onClick={onClose}><Icon name="xmark" size={12} /></button>}
    </div>
    <div class="vbody">
      {d.kind === "image" ? <img class="full" src={src} alt={d.title} />
        : d.kind === "pdf" ? <Pdf src={src} />
        : d.kind === "html" ? <Sandbox src={src} />
        : <TextView src={src} kind={d.kind} path={d.path} />}
    </div>
  </div>;
}

function useText(src: string) {
  const [text, setText] = useState<string | null>(null);
  useEffect(() => { setText(null); fetch(src).then((r) => r.text()).then(setText).catch((e) => setText("Could not load: " + e)); }, [src]);
  return text;
}

function TextView({ src, kind, path }: { src: string; kind: string; path: string }) {
  const text = useText(src);
  if (text === null) return <Loading />;
  if (kind === "markdown") return <div class="md" dangerouslySetInnerHTML={{ __html: md(text) }} />;
  if (kind === "diff") return <div style={{ padding: 14 }}><Diff text={text} /></div>;
  return <Code text={text} lang={path.split(".").pop() ?? ""} />;
}

// A small highlighter: keywords, strings, comments, numbers. Enough to
// read code; not a parser.
const kw = /\b(func|package|import|return|if|else|for|range|var|const|type|struct|interface|map|chan|go|defer|select|case|switch|default|break|continue|nil|true|false|let|function|export|async|await|class|new|this|from|def|in|of|while|try|catch|throw)\b/;
const tokenRe = /(\/\/[^\n]*|#[^\n]*|\/\*[\s\S]*?\*\/)|("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`[^`]*`)|\b(\d+(?:\.\d+)?)\b|\b([A-Za-z_]\w*)\b/g;

function Code({ text, lang }: { text: string; lang: string }) {
  const hash = lang === "py" || lang === "sh" || lang === "yaml" || lang === "yml";
  const rows = text.replace(/\n$/, "").split("\n");
  const hl = (line: string) => {
    const out: (string | preact.JSX.Element)[] = [];
    let last = 0;
    line.replace(tokenRe, (m, c, s, n, word, off: number) => {
      if (off > last) out.push(line.slice(last, off));
      if (c && (hash || !c.startsWith("#"))) out.push(<span class="tok-c">{m}</span>);
      else if (s) out.push(<span class="tok-s">{m}</span>);
      else if (n) out.push(<span class="tok-n">{m}</span>);
      else if (word && kw.test(word)) out.push(<span class="tok-k">{m}</span>);
      else if (word && /^[A-Z]/.test(word)) out.push(<span class="tok-t">{m}</span>);
      else out.push(m);
      last = off + m.length;
      return m;
    });
    out.push(line.slice(last));
    return out;
  };
  return <div class="codeview">{rows.map((l, i) => <div key={i}><span class="ln">{i + 1}</span><span>{hl(l)}</span></div>)}</div>;
}

const csp = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data: blob:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; font-src data:; media-src data: blob:">`;

/** Sandbox shows an agent's HTML with scripts allowed but no same-origin
 *  access (it cannot reach the app or its IPC) and no network (CSP). */
function Sandbox({ src }: { src: string }) {
  const text = useText(src);
  if (text === null) return <Loading />;
  const doc = /<head[^>]*>/i.test(text) ? text.replace(/<head[^>]*>/i, (h) => h + csp) : csp + text;
  return <iframe class="sandbox" sandbox="allow-scripts" srcdoc={doc} referrerpolicy="no-referrer" title="Prototype" />;
}

function Pdf({ src }: { src: string }) {
  const box = useRef<HTMLDivElement>(null);
  const [err, setErr] = useState("");
  const [pages, setPages] = useState(0);
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const pdfjs = await import("pdfjs-dist");
        const worker = await import("pdfjs-dist/build/pdf.worker.min.mjs?url");
        pdfjs.GlobalWorkerOptions.workerSrc = worker.default;
        const data = new Uint8Array(await (await fetch(src)).arrayBuffer());
        const doc = await pdfjs.getDocument({ data, standardFontDataUrl: new URL("pdfjs/standard_fonts/", document.baseURI).href, useWorkerFetch: false }).promise;
        if (cancelled) return;
        setPages(doc.numPages);
        const el = box.current!;
        el.innerHTML = "";
        const width = Math.min(el.clientWidth - 32, 820);
        for (let i = 1; i <= doc.numPages && !cancelled; i++) {
          const page = await doc.getPage(i);
          const v1 = page.getViewport({ scale: 1 });
          const scale = width / v1.width;
          const vp = page.getViewport({ scale: scale * devicePixelRatio });
          const c = document.createElement("canvas");
          c.className = "pdfpage";
          c.width = vp.width; c.height = vp.height;
          c.style.width = vp.width / devicePixelRatio + "px";
          el.appendChild(c);
          // A hidden page gets no animation frames, which pdf.js waits on for
          // display rendering; the print intent draws without them.
          await page.render({ canvas: c, canvasContext: c.getContext("2d")!, viewport: vp, intent: document.hidden ? "print" : "display" }).promise;
        }
      } catch (e) {
        if (!cancelled) setErr(String(e));
      }
    })();
    return () => { cancelled = true; };
  }, [src]);
  return <div>
    {err && <div class="empty">Could not open the PDF: {err}</div>}
    {!err && !pages && <Loading />}
    <div ref={box} />
  </div>;
}
