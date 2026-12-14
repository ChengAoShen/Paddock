// Paddock's tap on Claude Code's stream (tap.go), ported from magpie's
// internal/claudetui/tap.js (github.com/yetone/magpie, MIT). Claude Code,
// a Bun program, loads this before itself (BUN_OPTIONS --preload). Its
// requests to Anthropic go through Bun.FetchSession: this makes that a
// FetchSession whose fetch is the real one's, the request, connection and
// TLS untouched, and copies the reply of each of the main turn's requests
// (x-claude-code-request-class: main), as it streams, to the file
// PADDOCK_CLAUDE_TAP names: a JSON line an event, and the reply's
// anthropic-ratelimit-unified-* headers as it opens. Claude Code reads its
// own copy of the stream as before.
//
// PADDOCK_CLAUDE_GUARD names a file of the bridge's holding the effort the
// run was told since it started ({"effort":"high"}; magpie's guard file):
// each main request asks it in output_config.effort, in place of the
// --effort Claude Code started with. The interactive mode takes another
// level only from a person typing /effort, which saves it as the
// account's default for new sessions.
(() => {
  const file = process.env.PADDOCK_CLAUDE_TAP;
  const guard = process.env.PADDOCK_CLAUDE_GUARD;
  delete process.env.PADDOCK_CLAUDE_GUARD;
  if (!file) return;
  // none of it is handed on to what Claude Code runs
  delete process.env.PADDOCK_CLAUDE_TAP;
  const ours = /(^|\s)--preload(=|\s+)\S*paddock-claude-tap-\S*/;
  const opts = (process.env.BUN_OPTIONS || "").replace(ours, "").trim();
  if (opts) process.env.BUN_OPTIONS = opts;
  else delete process.env.BUN_OPTIONS;
  const argv = process.execArgv;
  for (let i = argv.length - 1; i >= 0; i--) {
    if (!/paddock-claude-tap-/.test(argv[i])) continue;
    if (argv[i].startsWith("--preload=")) argv.splice(i, 1);
    else if (argv[i - 1] === "--preload") argv.splice(--i, 2);
  }

  const fs = require("fs");
  let fd;
  try {
    fd = fs.openSync(file, "a");
  } catch {
    return;
  }
  const put = (v) => {
    try {
      fs.writeSync(fd, JSON.stringify(v) + "\n");
    } catch {}
  };
  const Real = globalThis.Bun && Bun.FetchSession;
  if (typeof Real !== "function") {
    put({ tap: "none" });
    return;
  }
  let streams = 0;
  // guarded is a main request's body asking the guard file's effort; the
  // same bytes when there is none, or it asks that already
  const guarded = (body) => {
    if (!guard || typeof body !== "string") return body;
    let level;
    try {
      level = JSON.parse(fs.readFileSync(guard, "utf8")).effort;
    } catch {
      return body;
    }
    if (typeof level !== "string" || !level) return body;
    let req;
    try {
      req = JSON.parse(body);
    } catch {
      return body;
    }
    if (!req || typeof req !== "object" || (req.output_config && req.output_config.effort === level)) return body;
    req.output_config = { ...(req.output_config || {}), effort: level };
    return JSON.stringify(req);
  };
  // read tells each event of stream s, then its end: cut when it broke off
  const read = async (s, body) => {
    const dec = new TextDecoder();
    let buf = "";
    const event = (text) => {
      const data = text
        .split("\n")
        .filter((l) => l.startsWith("data:"))
        .map((l) => l.slice(5).replace(/^ /, ""))
        .join("\n");
      if (!data) return;
      let e;
      try {
        e = JSON.parse(data);
      } catch {
        return;
      }
      if (e && e.type !== "ping") put({ s, e });
    };
    try {
      for await (const chunk of body) {
        buf = (buf + dec.decode(chunk, { stream: true })).replace(/\r\n?/g, "\n");
        let i;
        while ((i = buf.indexOf("\n\n")) >= 0) {
          event(buf.slice(0, i));
          buf = buf.slice(i + 2);
        }
      }
      if (buf.trim()) event(buf);
      put({ s, end: "done" });
    } catch (err) {
      put({ s, end: "cut" });
    }
  };
  class FetchSession extends Real {
    async fetch(input, init) {
      try {
        const url = String((input && input.url) || input);
        const headers = new Headers((init && init.headers) || (input && input.headers) || undefined);
        if (init && headers.get("x-claude-code-request-class") === "main" && /\/v1\/messages(\?|$)/.test(url)) {
          const body = guarded(init.body);
          if (body !== init.body) init = { ...init, body };
        }
      } catch {}
      const res = await super.fetch(input, init);
      try {
        const url = String((input && input.url) || input);
        const headers = new Headers((init && init.headers) || (input && input.headers) || undefined);
        if (
          headers.get("x-claude-code-request-class") === "main" &&
          /\/v1\/messages(\?|$)/.test(url) &&
          res.body &&
          /^text\/event-stream/.test(res.headers.get("content-type") || "")
        ) {
          const [theirs, mine] = res.body.tee();
          Object.defineProperty(res, "body", { value: theirs, configurable: true });
          const s = ++streams;
          const h = {};
          res.headers.forEach((v, k) => {
            if (/^anthropic-ratelimit-unified-/i.test(k)) h[k.toLowerCase()] = v;
          });
          put(Object.keys(h).length ? { s, open: true, h } : { s, open: true });
          read(s, mine);
        }
      } catch {}
      return res;
    }
  }
  try {
    Bun.FetchSession = FetchSession;
  } catch {}
  put({ tap: Bun.FetchSession === FetchSession ? "on" : "none" });
})();
