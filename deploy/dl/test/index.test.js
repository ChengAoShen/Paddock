// The worker of dl.paddock.ing against a fake GitHub and bucket:
//
//   node --test deploy/dl/test/
//
// (Node 22 or later: fetch, Response and web streams are global.)

import { test } from "node:test";
import assert from "node:assert/strict";
import worker from "../src/index.js";

// Workers have FixedLengthStream; here a stream that passes its bytes on.
globalThis.FixedLengthStream ??= class extends TransformStream {
  constructor() { super(); }
};

const GH = "https://github.com/ChengAoShen/Paddock/releases";

// fakeGitHub answers as GitHub does for the releases listed: the redirect
// of /releases/latest, the list of a release's files, and the files.
function fakeGitHub(releases, latestTag) {
  const asked = [];
  globalThis.fetch = async (url) => {
    url = String(url);
    asked.push(url);
    if (url === `${GH}/latest`) return new Response(null, { status: 302, headers: { Location: `${GH}/tag/${latestTag}` } });
    let m = url.match(/\/releases\/expanded_assets\/(.+)$/);
    if (m) {
      const files = releases[m[1]] || {};
      return new Response(Object.keys(files).map((n) => `<a href="/ChengAoShen/Paddock/releases/download/${m[1]}/${n}" rel="nofollow">`).join("\n"));
    }
    m = url.match(/\/releases\/download\/([^/]+)\/(.+)$/);
    if (m) {
      const body = (releases[m[1]] || {})[decodeURIComponent(m[2])];
      if (body === undefined) return new Response("Not Found", { status: 404 });
      return new Response(body, { headers: { "Content-Length": String(new TextEncoder().encode(body).length) } });
    }
    return new Response("unexpected " + url, { status: 500 });
  };
  return asked;
}

// fakeBucket is an R2 bucket in memory.
function fakeBucket() {
  const objects = new Map();
  return {
    objects,
    async get(key) {
      if (!objects.has(key)) return null;
      const bytes = objects.get(key);
      return {
        size: bytes.length,
        httpEtag: '"x"',
        body: new Response(bytes).body,
        json: async () => JSON.parse(new TextDecoder().decode(bytes)),
      };
    },
    async put(key, value) {
      objects.set(key, new Uint8Array(await new Response(value).arrayBuffer()));
    },
  };
}

async function get(env, path) {
  const waits = [];
  const res = await worker.fetch(new Request("https://dl.paddock.ing" + path), env, { waitUntil: (p) => waits.push(p) });
  await Promise.all(waits);
  return res;
}

const releases = {
  "v0.0.5": {
    "paddock-0.0.5-darwin-arm64.tar.gz": "archive 0.0.5",
    "paddock-0.0.4-to-0.0.5-darwin-arm64.delta": "delta 0.0.4 to 0.0.5",
    "update-darwin-arm64.json": '{"version":"0.0.5"}',
    "paddock-cli-0.0.5-linux-amd64": "cli 0.0.5",
    "paddock_0.0.5_amd64.deb": "deb 0.0.5",
    "paddock-0.0.5-1.aarch64.rpm": "rpm 0.0.5",
    "SHA256SUMS": "sums 0.0.5",
  },
  "v0.0.6": {
    "paddock-0.0.6-darwin-arm64.tar.gz": "archive 0.0.6",
    "paddock-0.0.5-to-0.0.6-darwin-arm64.delta": "delta 0.0.5 to 0.0.6",
    "update-darwin-arm64.json": '{"version":"0.0.6"}',
    "paddock-cli-0.0.6-linux-amd64": "cli 0.0.6",
    "paddock-cli-0.0.6-windows-arm64.exe": "cli 0.0.6 windows",
    "paddock-setup-0.0.6-arm64.exe": "setup 0.0.6",
    "install.sh": "#!/bin/sh 0.0.6",
    "SHA256SUMS": "sums 0.0.6",
  },
  "v0.1.0-beta.1": {
    "paddock-0.1.0-beta.1-darwin-arm64.tar.gz": "archive beta",
  },
};

test("/f/ finds the release of a name", async () => {
  fakeGitHub(releases, "v0.0.6");
  const env = { FILES: fakeBucket() };
  const cases = [
    ["paddock-0.0.6-darwin-arm64.tar.gz", "archive 0.0.6", "v0.0.6", true],
    // A delta belongs to the version it goes to, not the first in its name.
    ["paddock-0.0.5-to-0.0.6-darwin-arm64.delta", "delta 0.0.5 to 0.0.6", "v0.0.6", true],
    ["paddock-0.0.4-to-0.0.5-darwin-arm64.delta", "delta 0.0.4 to 0.0.5", "v0.0.5", true],
    ["paddock_0.0.5_amd64.deb", "deb 0.0.5", "v0.0.5", true],
    ["paddock-0.0.5-1.aarch64.rpm", "rpm 0.0.5", "v0.0.5", true],
    ["paddock-setup-0.0.6-arm64.exe", "setup 0.0.6", "v0.0.6", true],
    ["paddock-cli-0.0.5-linux-amd64", "cli 0.0.5", "v0.0.5", true],
    ["paddock-0.1.0-beta.1-darwin-arm64.tar.gz", "archive beta", "v0.1.0-beta.1", true],
    // Names without a version are the latest release's, not for long.
    ["update-darwin-arm64.json", '{"version":"0.0.6"}', "v0.0.6", false],
    ["install.sh", "#!/bin/sh 0.0.6", "v0.0.6", false],
    ["SHA256SUMS", "sums 0.0.6", "v0.0.6", false],
    ["paddock-cli-linux-amd64", "cli 0.0.6", "v0.0.6", false],
  ];
  for (const [name, body, tag, immutable] of cases) {
    const res = await get(env, "/f/" + name);
    assert.equal(res.status, 200, name);
    assert.equal(await res.text(), body, name);
    const cache = res.headers.get("Cache-Control");
    assert.equal(cache, immutable ? "public, max-age=31536000, immutable" : "public, max-age=300", name);
    assert.ok([...env.FILES.objects.keys()].some((k) => k.startsWith(tag + "/")), `${name}: kept under ${tag}`);
  }
});

test("the CLI by a name without its version", async () => {
  fakeGitHub(releases, "v0.0.6");
  const env = { FILES: fakeBucket() };
  let res = await get(env, "/latest/paddock-cli-linux-amd64");
  assert.equal(await res.text(), "cli 0.0.6");
  assert.match(res.headers.get("Content-Disposition"), /paddock-cli-0\.0\.6-linux-amd64/);
  res = await get(env, "/latest/paddock-cli-windows-arm64.exe");
  assert.equal(await res.text(), "cli 0.0.6 windows");
  res = await get(env, "/v0.0.5/paddock-cli-linux-amd64");
  assert.equal(await res.text(), "cli 0.0.5");
  assert.equal(res.headers.get("Cache-Control"), "public, max-age=31536000, immutable");
  res = await get(env, "/latest/paddock-cli-plan9-amd64");
  assert.equal(res.status, 404);
});

test("latest moves with the release, kept for five minutes", async () => {
  const asked = fakeGitHub(releases, "v0.0.5");
  const env = { FILES: fakeBucket() };
  let res = await get(env, "/f/update-darwin-arm64.json");
  assert.equal(await res.text(), '{"version":"0.0.5"}');
  assert.ok(env.FILES.objects.has("v0.0.5/update-darwin-arm64.json"));

  // 0.0.6 is published: within five minutes the note of latest stands...
  fakeGitHub(releases, "v0.0.6");
  res = await get(env, "/f/update-darwin-arm64.json");
  assert.equal(await res.text(), '{"version":"0.0.5"}');

  // ...after them, latest is asked again, and the manifest is 0.0.6's,
  // kept under its own release rather than over 0.0.5's.
  const note = JSON.parse(new TextDecoder().decode(env.FILES.objects.get("latest.json")));
  note.at -= 6 * 60 * 1000;
  env.FILES.objects.set("latest.json", new TextEncoder().encode(JSON.stringify(note)));
  res = await get(env, "/f/update-darwin-arm64.json");
  assert.equal(await res.text(), '{"version":"0.0.6"}');
  assert.equal(res.headers.get("Cache-Control"), "public, max-age=300");
  assert.ok(env.FILES.objects.has("v0.0.6/update-darwin-arm64.json"));
  assert.ok(env.FILES.objects.has("v0.0.5/update-darwin-arm64.json"));

  res = await get(env, "/latest.json");
  const body = await res.json();
  assert.equal(body.version, "0.0.6");
  assert.ok(body.assets.some((a) => a.name === "paddock-0.0.5-to-0.0.6-darwin-arm64.delta"));
  assert.equal(res.headers.get("Cache-Control"), "public, max-age=300");
  assert.ok(asked.length > 0);
});

test("missing files and odd addresses", async () => {
  fakeGitHub(releases, "v0.0.6");
  const env = { FILES: fakeBucket() };
  assert.equal((await get(env, "/f/paddock-9.9.9-darwin-arm64.tar.gz")).status, 404);
  assert.equal((await get(env, "/v0.0.6/nope")).status, 404);
  assert.equal((await get(env, "/x/install.sh")).status, 404);
  assert.equal((await get(env, "/f/a/b")).status, 404);
  assert.equal((await get(env, "/")).status, 302);
});
