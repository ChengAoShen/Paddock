// dl.paddock.ing
//
//   /latest.json                 {version, tag, assets: [{name}]} of the latest release
//   /latest/<name>               a file of the latest release
//   /v<version>/<name>           a file of that release
//   /f/<name>                    a file by its name alone: the release is the version in the
//                                name (paddock-0.0.5-…), or the latest one for a name without
//                                (install.sh, update-darwin-arm64.json, SHA256SUMS)
//
// A release's files never change, so one fetched from GitHub is kept in the
// bucket (v<version>/<name>) and served from there afterwards. What "latest"
// is, is asked of GitHub at most once every five minutes.

const REPO = "ChengAoShen/Paddock";
const GH = `https://github.com/${REPO}/releases`;
const NAME = /^[A-Za-z0-9][A-Za-z0-9._+-]{0,199}$/;
const TAG = /^v\d+\.\d+\.\d+(-[A-Za-z0-9.]+)?$/;
const UA = { "User-Agent": "paddock-dl" };

export default {
  async fetch(req, env, ctx) {
    if (req.method !== "GET" && req.method !== "HEAD") return text("method not allowed", 405);
    const parts = new URL(req.url).pathname.split("/").filter(Boolean);
    try {
      if (parts.length === 0) return Response.redirect("https://paddock.ing/", 302);
      if (parts.length === 1 && parts[0] === "latest.json") return json(await latest(env, ctx), 300);
      if (parts.length !== 2 || !NAME.test(parts[1])) return text("not found", 404);
      const [where, name] = parts;
      let tag, fixed = true; // fixed: the address names its release, so the file never changes
      if (where === "latest") { tag = (await latest(env, ctx)).tag; fixed = false; }
      else if (where === "f") {
        const m = name.match(/(?:^|[-_])(\d+\.\d+\.\d+)(?=[-_.]|$)/);
        if (m) tag = "v" + m[1];
        else { tag = (await latest(env, ctx)).tag; fixed = false; }
      } else if (TAG.test(where)) tag = where;
      else return text("not found", 404);
      return await file(req, env, ctx, tag, name, fixed);
    } catch (e) {
      return text("upstream error: " + e.message, 502);
    }
  },
};

// latest is the latest release: from the bucket's note of it while that is
// fresh, else from GitHub (its API, or the redirect of /releases/latest
// when the API refuses).
async function latest(env, ctx) {
  const kept = await env.FILES.get("latest.json");
  let old = null;
  if (kept) {
    old = await kept.json();
    if (Date.now() - old.at < 5 * 60 * 1000) return old;
  }
  try {
    // The redirect of /releases/latest names the tag. (GitHub's API refuses
    // shared addresses.)
    const r = await fetch(`${GH}/latest`, { headers: UA, redirect: "manual" });
    const m = (r.headers.get("Location") || "").match(/\/releases\/tag\/([^/?#]+)$/);
    if (!m || !TAG.test(m[1])) throw new Error("GitHub " + r.status);
    const tag = m[1];
    // The release page's list of files names them all (SHA256SUMS leaves
    // out what was uploaded after it, the APK for one).
    const page = await fetch(`${GH}/expanded_assets/${tag}`, { headers: UA });
    if (!page.ok) throw new Error("GitHub " + page.status);
    const names = new Set();
    for (const m of (await page.text()).matchAll(/\/releases\/download\/[^/"]+\/([^"?#]+)"/g)) {
      const n = decodeURIComponent(m[1]);
      if (NAME.test(n)) names.add(n);
    }
    if (names.size === 0) throw new Error("GitHub listed no files");
    const assets = [...names].sort().map((name) => ({ name }));
    const now = { at: Date.now(), tag, version: tag.replace(/^v/, ""), assets };
    ctx.waitUntil(env.FILES.put("latest.json", JSON.stringify(now), { httpMetadata: { contentType: "application/json" } }));
    return now;
  } catch (e) {
    if (old) return old; // GitHub is not answering: what was latest is
    throw e;
  }
}

// file serves tag's file name from the bucket, fetching it from GitHub the
// first time. A file of a named release never changes (immutable); one
// asked for as "latest" is not cached by browsers for long.
async function file(req, env, ctx, tag, name, immutable) {
  if (!TAG.test(tag)) return text("not found", 404);
  const key = `${tag}/${name}`;
  const cache = immutable ? "public, max-age=31536000, immutable" : "public, max-age=300";
  const range = req.headers.get("Range");
  const obj = await env.FILES.get(key, range ? { range: req.headers } : undefined);
  if (obj) {
    const h = headers(name, cache);
    h.set("ETag", obj.httpEtag);
    h.set("Accept-Ranges", "bytes");
    if (obj.range && range) {
      const end = obj.range.offset + obj.range.length - 1;
      h.set("Content-Range", `bytes ${obj.range.offset}-${end}/${obj.size}`);
      h.set("Content-Length", String(obj.range.length));
      return new Response(req.method === "HEAD" ? null : obj.body, { status: 206, headers: h });
    }
    h.set("Content-Length", String(obj.size));
    return new Response(req.method === "HEAD" ? null : obj.body, { headers: h });
  }
  const up = await fetch(`${GH}/download/${tag}/${encodeURIComponent(name)}`, { headers: UA, redirect: "follow" });
  if (up.status === 404) return text("not found", 404);
  if (!up.ok || !up.body) throw new Error("GitHub " + up.status);
  const len = up.headers.get("Content-Length");
  const [a, b] = up.body.tee();
  // Kept for the next one who asks, while this one is answered.
  if (len) ctx.waitUntil(env.FILES.put(key, pipe(a, +len), { httpMetadata: { contentType: type(name) } }).catch(() => {}));
  else a.cancel().catch(() => {});
  const h = headers(name, cache);
  if (len) h.set("Content-Length", len);
  return new Response(req.method === "HEAD" ? null : b, { headers: h });
}

// pipe gives R2 a stream of a known length, which it needs.
function pipe(stream, len) {
  const f = new FixedLengthStream(len);
  stream.pipeTo(f.writable).catch(() => {});
  return f.readable;
}

function type(name) {
  const ext = name.slice(name.lastIndexOf(".") + 1).toLowerCase();
  return { json: "application/json", sh: "text/x-shellscript; charset=utf-8", ps1: "text/plain; charset=utf-8", apk: "application/vnd.android.package-archive", dmg: "application/x-apple-diskimage", zip: "application/zip", exe: "application/vnd.microsoft.portable-executable", deb: "application/vnd.debian.binary-package", rpm: "application/x-rpm" }[ext] || (name === "SHA256SUMS" ? "text/plain; charset=utf-8" : "application/octet-stream");
}

function headers(name, cache) {
  const h = new Headers({ "Content-Type": type(name), "Cache-Control": cache, "Access-Control-Allow-Origin": "*", "X-Content-Type-Options": "nosniff" });
  if (!/\.(json|sh|ps1)$/.test(name) && name !== "SHA256SUMS") h.set("Content-Disposition", `attachment; filename="${name}"`);
  return h;
}

const text = (s, status = 200) => new Response(s + "\n", { status, headers: { "Content-Type": "text/plain; charset=utf-8", "Access-Control-Allow-Origin": "*" } });
const json = (v, age) => new Response(JSON.stringify({ version: v.version, tag: v.tag, assets: v.assets }), { headers: { "Content-Type": "application/json", "Cache-Control": `public, max-age=${age}`, "Access-Control-Allow-Origin": "*" } });
