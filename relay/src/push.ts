import { b64urlEncode, utf8 } from "./b64";
import type { Env } from "./env";

// Pushes contain a public summary and optional per-target ciphertext.
// Provider credentials live in Worker secrets.

export interface PushTarget {
  platform: "apns" | "fcm";
  token: string;
  topic?: string;
  sandbox?: boolean;
  preview?: string;
  language?: string;
}

export interface PushMessage {
  title: string;
  body: string;
  badge?: number | null;
  collapse?: string;
  // What the push is about; the app opens the right tab for it when tapped.
  kind?: string;
}

export interface Outcome {
  ok: boolean;
  status?: number;
  error?: string;
  unregistered?: boolean;
}

export type Fetch = typeof fetch;

export const KINDS = ["approvals", "done", "errors", "quota", "mentions"];

export const LIMITS = { targets: 32, title: 64, body: 180, collapse: 64, token: 512 };

export function validate(to: unknown, msg: PushMessage): string | null {
  if (!Array.isArray(to) || to.length === 0) return "no targets";
  if (to.length > LIMITS.targets) return "too many targets";
  for (const t of to as PushTarget[]) {
    if (!t || (t.platform !== "apns" && t.platform !== "fcm")) return "platform must be apns or fcm";
    if (typeof t.token !== "string" || !t.token || t.token.length > LIMITS.token) return "bad token";
    if (t.preview !== undefined && (typeof t.preview !== "string" || !/^[A-Za-z0-9+/=]{1,3000}$/.test(t.preview))) return "bad preview";
    if (t.platform === "apns" && !/^[0-9a-fA-F]+$/.test(t.token)) return "APNs tokens are hex";
  }
  if (typeof msg.title !== "string" || msg.title.length > LIMITS.title) return "title too long";
  if (typeof msg.body !== "string" || !msg.body || msg.body.length > LIMITS.body) return "body missing or too long";
  if (msg.collapse !== undefined && msg.collapse !== null && (typeof msg.collapse !== "string" || msg.collapse.length > LIMITS.collapse)) {
    return "bad collapse key";
  }
  if (msg.kind !== undefined && msg.kind !== null && !KINDS.includes(msg.kind)) return "bad kind";
  if (msg.badge !== undefined && msg.badge !== null && (!Number.isInteger(msg.badge) || msg.badge < 0 || msg.badge > 9999)) {
    return "bad badge";
  }
  return null;
}

// --- keys and JWTs ---

function pemToDer(pem: string): ArrayBuffer {
  const b64 = pem.replace(/-----[^-]+-----/g, "").replace(/\\n/g, "").replace(/\s+/g, "");
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out.buffer;
}

async function signJWT(header: object, claims: object, key: CryptoKey, alg: Parameters<SubtleCrypto["sign"]>[0]): Promise<string> {
  const input = b64urlEncode(utf8(JSON.stringify(header))) + "." + b64urlEncode(utf8(JSON.stringify(claims)));
  const sig = await crypto.subtle.sign(alg, key, utf8(input));
  return input + "." + b64urlEncode(sig);
}

// Tokens are cached per isolate: APNs wants a new JWT at most every 20
// minutes and at least every hour; Google's access tokens last an hour.
const cache: { apns?: { jwt: string; at: number; kid: string }; fcm?: { token: string; until: number; email: string } } = {};

export function resetCache() {
  delete cache.apns;
  delete cache.fcm;
}

async function apnsJWT(env: Env, now: number): Promise<string> {
  const c = cache.apns;
  if (c && c.kid === env.APNS_KEY_ID && now - c.at < 40 * 60) return c.jwt;
  const key = await crypto.subtle.importKey("pkcs8", pemToDer(env.APNS_KEY_P8!), { name: "ECDSA", namedCurve: "P-256" }, false, ["sign"]);
  const jwt = await signJWT({ alg: "ES256", kid: env.APNS_KEY_ID }, { iss: env.APNS_TEAM_ID, iat: now }, key, { name: "ECDSA", hash: "SHA-256" });
  cache.apns = { jwt, at: now, kid: env.APNS_KEY_ID! };
  return jwt;
}

interface ServiceAccount {
  project_id: string;
  client_email: string;
  private_key: string;
  token_uri?: string;
}

async function fcmAccessToken(sa: ServiceAccount, now: number, f: Fetch): Promise<string> {
  const c = cache.fcm;
  if (c && c.email === sa.client_email && now < c.until - 300) return c.token;
  const aud = sa.token_uri || "https://oauth2.googleapis.com/token";
  const key = await crypto.subtle.importKey("pkcs8", pemToDer(sa.private_key), { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" }, false, ["sign"]);
  const assertion = await signJWT(
    { alg: "RS256", typ: "JWT" },
    { iss: sa.client_email, scope: "https://www.googleapis.com/auth/firebase.messaging", aud, iat: now, exp: now + 3600 },
    key,
    { name: "RSASSA-PKCS1-v1_5" },
  );
  const r = await f(aud, {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: "grant_type=" + encodeURIComponent("urn:ietf:params:oauth:grant-type:jwt-bearer") + "&assertion=" + assertion,
  });
  if (!r.ok) throw new Error(`FCM auth failed: ${r.status}`);
  const j = (await r.json()) as { access_token: string; expires_in?: number };
  cache.fcm = { token: j.access_token, until: now + (j.expires_in ?? 3600), email: sa.client_email };
  return j.access_token;
}

// --- senders ---

async function sendAPNs(env: Env, t: PushTarget, m: PushMessage, f: Fetch, now: number): Promise<Outcome> {
  if (!env.APNS_KEY_P8 || !env.APNS_KEY_ID || !env.APNS_TEAM_ID) return { ok: false, error: "APNs is not configured on this relay" };
  const topic = t.topic || env.APNS_TOPIC;
  if (!topic) return { ok: false, error: "no APNs topic" };
  const host = t.sandbox ? "https://api.sandbox.push.apple.com" : "https://api.push.apple.com";
  const body = t.preview || t.language === "zh" ? fallback(t) : m.body;
  const aps: Record<string, unknown> = { alert: { title: m.title, body }, sound: "default" };
  if (t.preview) aps["mutable-content"] = 1;
  if (m.badge !== undefined && m.badge !== null) aps.badge = m.badge;
  const headers: Record<string, string> = {
    authorization: "bearer " + (await apnsJWT(env, now)),
    "apns-topic": topic,
    "apns-push-type": "alert",
    "apns-priority": "10",
    "apns-expiration": String(now + 3600),
  };
  if (m.collapse) headers["apns-collapse-id"] = m.collapse;
  const r = await f(`${host}/3/device/${t.token}`, { method: "POST", headers, body: JSON.stringify({ aps, kind: m.kind, preview: t.preview }) });
  if (r.ok) return { ok: true, status: r.status };
  let reason = "";
  try {
    reason = ((await r.json()) as { reason?: string }).reason ?? "";
  } catch {}
  return {
    ok: false,
    status: r.status,
    error: reason || `APNs ${r.status}`,
    unregistered: r.status === 410 || reason === "BadDeviceToken" || reason === "Unregistered",
  };
}

function fallback(t: PushTarget): string {
  return t.language === "zh" ? "有 Agent 需要你处理" : "An agent needs you";
}

async function sendFCM(env: Env, t: PushTarget, m: PushMessage, f: Fetch, now: number): Promise<Outcome> {
  if (!env.FCM_SERVICE_ACCOUNT) return { ok: false, error: "FCM is not configured on this relay" };
  let sa: ServiceAccount;
  try {
    sa = JSON.parse(env.FCM_SERVICE_ACCOUNT);
  } catch {
    return { ok: false, error: "FCM_SERVICE_ACCOUNT is not valid JSON" };
  }
  const token = await fcmAccessToken(sa, now, f);
  const android: Record<string, unknown> = { priority: "high", ttl: "3600s" };
  if (m.collapse) android.collapse_key = m.collapse;
  if (m.badge !== undefined && m.badge !== null) android.notification = { notification_count: m.badge };
  const apns: Record<string, unknown> = { headers: { "apns-priority": "10" } };
  if (m.badge !== undefined && m.badge !== null) apns.payload = { aps: { badge: m.badge } };
  if (m.collapse) (apns.headers as Record<string, string>)["apns-collapse-id"] = m.collapse;
  const message: Record<string, unknown> = { token: t.token, notification: { title: m.title, body: m.body }, android, apns };
  if (t.preview) {
    delete message.notification;
    delete android.notification;
    message.data = { preview: t.preview, kind: m.kind ?? "", badge: String(m.badge ?? "") };
  } else {
    if (t.language === "zh") message.notification = { title: m.title, body: fallback(t) };
    if (m.kind) message.data = { kind: m.kind };
  }
  const body = { message };
  const r = await f(`https://fcm.googleapis.com/v1/projects/${encodeURIComponent(sa.project_id)}/messages:send`, {
    method: "POST",
    headers: { authorization: "Bearer " + token, "content-type": "application/json" },
    body: JSON.stringify(body),
  });
  if (r.ok) return { ok: true, status: r.status };
  const text = await r.text();
  return {
    ok: false,
    status: r.status,
    error: `FCM ${r.status}`,
    unregistered: r.status === 404 || text.includes("UNREGISTERED"),
  };
}

export async function sendPush(env: Env, to: PushTarget[], m: PushMessage, f: Fetch = fetch): Promise<Outcome[]> {
  const now = Math.floor(Date.now() / 1000);
  return Promise.all(
    to.map(async (t) => {
      try {
        return t.platform === "apns" ? await sendAPNs(env, t, m, f, now) : await sendFCM(env, t, m, f, now);
      } catch (e) {
        return { ok: false, error: String((e as Error).message ?? e) };
      }
    }),
  );
}
