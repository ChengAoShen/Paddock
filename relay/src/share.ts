import { DurableObject } from "cloudflare:workers";
import type { Env } from "./env";
import { isHubId, verifyToken } from "./token";

const MAX_BYTES = 2 * 1024 * 1024;
const DEFAULT_TTL = 7 * 86400;
const MAX_TTL = 30 * 86400;
const MANAGEMENT = /^\/v1\/shares\/([^/]+)(?:\/([a-f0-9]{32}))?$/;
const PUBLIC = /^\/s\/([a-f0-9]{32})$/;
const MIME = /^[\w!#$&^.+-]+\/[\w!#$&^.+-]+(?:; charset=[\w-]+)?$/i;

type StoredShare = {
  hub: string;
  contentType: string;
  body: Uint8Array<ArrayBuffer>;
  expires: number;
  salt?: Uint8Array<ArrayBuffer>;
  hash?: ArrayBuffer;
};

const headers = {
  "X-Content-Type-Options": "nosniff",
  "Content-Security-Policy": "sandbox; default-src 'none'; base-uri 'none'",
  "Cache-Control": "no-store",
  "Referrer-Policy": "no-referrer",
};

function reply(body: string, status: number): Response {
  return new Response(body, { status, headers });
}

async function limitedText(req: Request, max: number): Promise<string | null> {
  if (!req.body) return "";
  const reader = req.body.getReader();
  const decoder = new TextDecoder();
  let size = 0;
  let text = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return text + decoder.decode();
    size += value.byteLength;
    if (size > max) {
      await reader.cancel();
      return null;
    }
    text += decoder.decode(value, { stream: true });
  }
}

async function hashPasscode(salt: Uint8Array, passcode: string): Promise<ArrayBuffer> {
  const code = new TextEncoder().encode(passcode);
  const data = new Uint8Array(salt.length + code.length);
  data.set(salt);
  data.set(code, salt.length);
  return crypto.subtle.digest("SHA-256", data);
}

// Each public ID names one SQLite-backed object and one expiration alarm.
export class Share extends DurableObject<Env> {
  async create(req: Request, hub: string, id: string): Promise<Response> {
    const text = await limitedText(req, 4 * Math.ceil(MAX_BYTES / 3) + 8192);
    if (text === null) return reply("share too large", 413);
    let input;
    try {
      input = JSON.parse(text);
    } catch {
      return reply("invalid share", 400);
    }
    if (!input || typeof input.title !== "string" || input.title.length > 1024 ||
        typeof input.content_type !== "string" || !MIME.test(input.content_type) ||
        typeof input.body_b64 !== "string" ||
        (input.passcode !== undefined && (typeof input.passcode !== "string" || input.passcode.length > 1024))) {
      return reply("invalid share", 400);
    }
    const ttl = input.ttl_seconds === undefined ? DEFAULT_TTL : input.ttl_seconds;
    if (!Number.isInteger(ttl) || ttl < 1 || ttl > MAX_TTL) return reply("invalid ttl_seconds", 400);
    if (input.body_b64.length > 4 * Math.ceil(MAX_BYTES / 3)) return reply("share too large", 413);
    let body;
    try {
      body = Uint8Array.from(atob(input.body_b64), (c) => c.charCodeAt(0));
    } catch {
      return reply("invalid base64", 400);
    }
    if (body.length > MAX_BYTES) return reply("share too large", 413);
    const expires = Date.now() + ttl * 1000;
    const share: StoredShare = { hub, contentType: input.content_type, body, expires };
    if (input.passcode) {
      share.salt = crypto.getRandomValues(new Uint8Array(32));
      share.hash = await hashPasscode(share.salt, input.passcode);
    }
    await this.ctx.storage.transaction(async (tx) => {
      await tx.put("share", share);
      await tx.setAlarm(expires);
    });
    return Response.json({ id, url: new URL("/s/" + id, req.url).href, expires_at: new Date(expires).toISOString() }, { status: 201, headers });
  }

  async revoke(hub: string): Promise<Response> {
    const share = await this.ctx.storage.get<StoredShare>("share");
    if (!share) return reply("not found", 404);
    if (share.hub !== hub) return reply("forbidden", 403);
    await this.ctx.storage.deleteAll();
    return new Response(null, { status: 204, headers });
  }

  async alarm(): Promise<void> {
    await this.ctx.storage.deleteAll();
  }

  async fetch(req: Request): Promise<Response> {
    const share = await this.ctx.storage.get<StoredShare>("share");
    if (!share || share.expires <= Date.now()) return reply("not found", 404);
    if (share.salt && share.hash) {
      let code = req.headers.get("X-Paddock-Passcode") ?? new URL(req.url).searchParams.get("passcode");
      if (req.method === "POST") {
        const form = await limitedText(req, 4096);
        if (form === null) return reply("invalid passcode", 403);
        code = new URLSearchParams(form).get("passcode");
      }
      if (!code) {
        return new Response('<!doctype html><meta charset="utf-8"><title>Access code</title><form method="post"><label>Access code <input type="password" name="passcode" required></label> <button>Open</button></form>', {
          status: 401,
          headers: { ...headers, "Content-Type": "text/html; charset=utf-8",
            "Content-Security-Policy": "sandbox allow-forms; default-src 'none'; form-action 'self'; base-uri 'none'" },
        });
      }
      if (code.length > 1024 || !crypto.subtle.timingSafeEqual(share.hash, await hashPasscode(share.salt, code))) {
        return reply("invalid passcode", 403);
      }
      // Hashing yields to other requests, including revocation.
      if (share.expires <= Date.now() || !await this.ctx.storage.get("share")) return reply("not found", 404);
    }
    return new Response(share.body, { headers: { ...headers, "Content-Type": share.contentType } });
  }
}

export async function shareRoute(req: Request, env: Env, url: URL): Promise<Response | undefined> {
  const manage = MANAGEMENT.exec(url.pathname);
  const open = PUBLIC.exec(url.pathname);
  if (!manage && !open) return undefined;
  if (!env.SHARES) return reply("not found", 404);
  if (open) {
    if (req.method !== "GET" && req.method !== "POST") return reply("method not allowed", 405);
    return env.SHARES.getByName(open[1]).fetch(req);
  }
  if (!manage) return undefined;
  const [, hub, id] = manage;
  if (!isHubId(hub)) return reply("bad hub", 400);
  if (req.method !== (id ? "DELETE" : "POST")) return reply("method not allowed", 405);
  const auth = req.headers.get("Authorization") ?? "";
  try {
    await verifyToken(auth.startsWith("Bearer ") ? auth.slice(7) : "", hub, "hub");
  } catch {
    return reply("unauthorized", 401);
  }
  if (id) return env.SHARES.getByName(id).revoke(hub);
  const shareId = crypto.randomUUID().replaceAll("-", "");
  return env.SHARES.getByName(shareId).create(req, hub, shareId);
}
