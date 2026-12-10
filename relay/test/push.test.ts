import { beforeEach, describe, expect, it, vi } from "vitest";
import { b64urlDecode, b64urlEncode } from "../src/b64";
import type { Env } from "../src/env";
import { resetCache, sendPush, validate } from "../src/push";

function pem(der: ArrayBuffer, label = "PRIVATE KEY") {
  const b64 = btoa(String.fromCharCode(...new Uint8Array(der)));
  return `-----BEGIN ${label}-----\n${b64.match(/.{1,64}/g)!.join("\n")}\n-----END ${label}-----\n`;
}

async function apnsEnv(): Promise<{ env: Env; pub: CryptoKey }> {
  const kp = (await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign", "verify"])) as CryptoKeyPair;
  const der = (await crypto.subtle.exportKey("pkcs8", kp.privateKey)) as ArrayBuffer;
  return {
    env: { APNS_KEY_P8: pem(der), APNS_KEY_ID: "KEY123", APNS_TEAM_ID: "TEAM456", APNS_TOPIC: "com.example.paddock" } as Env,
    pub: kp.publicKey,
  };
}

async function fcmEnv(): Promise<{ env: Env; pub: CryptoKey }> {
  const kp = (await crypto.subtle.generateKey(
    { name: "RSASSA-PKCS1-v1_5", modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256" },
    true,
    ["sign", "verify"],
  )) as CryptoKeyPair;
  const der = (await crypto.subtle.exportKey("pkcs8", kp.privateKey)) as ArrayBuffer;
  const sa = { project_id: "paddock-test", client_email: "relay@paddock-test.iam.gserviceaccount.com", private_key: pem(der) };
  return { env: { FCM_SERVICE_ACCOUNT: JSON.stringify(sa) } as Env, pub: kp.publicKey };
}

async function verifyJWT(jwt: string, key: CryptoKey, alg: any) {
  const [h, c, s] = jwt.split(".");
  const ok = await crypto.subtle.verify(alg, key, b64urlDecode(s), new TextEncoder().encode(h + "." + c));
  return { ok, header: JSON.parse(new TextDecoder().decode(b64urlDecode(h))), claims: JSON.parse(new TextDecoder().decode(b64urlDecode(c))) };
}

beforeEach(() => resetCache());

describe("push validation", () => {
  it("keeps pushes to short summaries for known platforms", () => {
    const ok = { title: "Paddock", body: "3 approvals waiting" };
    expect(validate([{ platform: "apns", token: "abc123" }], ok)).toBeNull();
    expect(validate([], ok)).toMatch(/no targets/);
    expect(validate([{ platform: "apns", token: "abc123", preview: "A".repeat(3001) }], ok)).toMatch(/bad preview/);
    expect(validate([{ platform: "sms", token: "x" }], ok)).toMatch(/platform/);
    expect(validate([{ platform: "apns", token: "not hex!" }], ok)).toMatch(/hex/);
    expect(validate([{ platform: "fcm", token: "t" }], { title: "x", body: "y".repeat(500) })).toMatch(/body/);
    expect(validate(new Array(40).fill({ platform: "fcm", token: "t" }), ok)).toMatch(/too many/);
  });

  it("takes a kind from a short list, and nothing else to open a tab by", () => {
    const to = [{ platform: "apns", token: "abc123" }];
    expect(validate(to, { title: "Paddock", body: "1 task finished", kind: "done" })).toBeNull();
    expect(validate(to, { title: "Paddock", body: "1 task finished", kind: "my secret prompt" })).toMatch(/kind/);
  });
});

describe("APNs", () => {
  it("sends an ES256-signed alert to the right host", async () => {
    const { env, pub } = await apnsEnv();
    const f = vi.fn(async (_u: RequestInfo | URL, _i?: RequestInit) => new Response(null, { status: 200 }));
    const [r] = await sendPush(env, [{ platform: "apns", token: "a1b2c3" }], { title: "Paddock", body: "2 approvals waiting", badge: 2, collapse: "approvals" }, f);
    expect(r).toEqual({ ok: true, status: 200 });
    const [url, init] = f.mock.calls[0];
    expect(String(url)).toBe("https://api.push.apple.com/3/device/a1b2c3");
    const h = init!.headers as Record<string, string>;
    expect(h["apns-topic"]).toBe("com.example.paddock");
    expect(h["apns-push-type"]).toBe("alert");
    expect(h["apns-collapse-id"]).toBe("approvals");
    const jwt = await verifyJWT(h.authorization.replace("bearer ", ""), pub, { name: "ECDSA", hash: "SHA-256" });
    expect(jwt.ok).toBe(true);
    expect(jwt.header).toEqual({ alg: "ES256", kid: "KEY123" });
    expect(jwt.claims.iss).toBe("TEAM456");
    expect(JSON.parse(init!.body as string)).toEqual({ aps: { alert: { title: "Paddock", body: "2 approvals waiting" }, sound: "default", badge: 2 } });
  });

  it("adds an opaque preview and localized fallback to APNs alerts", async () => {
    const { env } = await apnsEnv();
    const f = vi.fn(async (_u: RequestInfo | URL, _i?: RequestInit) => new Response(null, { status: 200 }));
    await sendPush(env, [{ platform: "apns", token: "ff", language: "zh", preview: "YWJj" }],
      { title: "Paddock", body: "1 task finished", kind: "done" }, f);
    expect(JSON.parse(f.mock.calls[0][1]!.body as string)).toEqual({
      aps: { alert: { title: "Paddock", body: "有 Agent 需要你处理" }, sound: "default", "mutable-content": 1 },
      kind: "done", preview: "YWJj",
    });
  });

  it("uses the sandbox when asked and flags dead tokens", async () => {
    const { env } = await apnsEnv();
    const f = vi.fn(async () => Response.json({ reason: "Unregistered" }, { status: 410 }));
    const [r] = await sendPush(env, [{ platform: "apns", token: "ff", sandbox: true }], { title: "", body: "x" }, f);
    expect(String((f.mock.calls[0] as unknown[])[0])).toContain("api.sandbox.push.apple.com");
    expect(r).toMatchObject({ ok: false, status: 410, unregistered: true, error: "Unregistered" });
  });

  it("reports a relay without APNs credentials", async () => {
    const f = vi.fn();
    const [r] = await sendPush({} as Env, [{ platform: "apns", token: "ff" }], { title: "", body: "x" }, f);
    expect(r.ok).toBe(false);
    expect(f).not.toHaveBeenCalled();
  });
});

describe("FCM", () => {
  it("exchanges a service-account JWT for a token, caches it, and sends", async () => {
    const { env, pub } = await fcmEnv();
    const f = vi.fn(async (u: RequestInfo | URL, init?: RequestInit) => {
      if (String(u) === "https://oauth2.googleapis.com/token") {
        const assertion = new URLSearchParams(init!.body as string).get("assertion")!;
        const jwt = await verifyJWT(assertion, pub, { name: "RSASSA-PKCS1-v1_5" });
        expect(jwt.ok).toBe(true);
        expect(jwt.claims.scope).toBe("https://www.googleapis.com/auth/firebase.messaging");
        return Response.json({ access_token: "ya29.test", expires_in: 3600 });
      }
      return Response.json({ name: "projects/paddock-test/messages/1" });
    });
    const msg = { title: "Paddock", body: "1 approval waiting", badge: 1, collapse: "approvals" };
    const rs = await sendPush(env, [{ platform: "fcm", token: "tokA" }], msg, f);
    expect(rs).toEqual([{ ok: true, status: 200 }]);
    await sendPush(env, [{ platform: "fcm", token: "tokB" }], msg, f);
    const urls = f.mock.calls.map((c) => String(c[0]));
    expect(urls.filter((u) => u.includes("oauth2")).length).toBe(1); // cached
    expect(urls[1]).toBe("https://fcm.googleapis.com/v1/projects/paddock-test/messages:send");
    const send = f.mock.calls[1][1]!;
    expect((send.headers as Record<string, string>).authorization).toBe("Bearer ya29.test");
    const body = JSON.parse(send.body as string);
    expect(body.message.token).toBe("tokA");
    expect(body.message.notification).toEqual({ title: "Paddock", body: "1 approval waiting" });
    expect(body.message.android.collapse_key).toBe("approvals");
  });

  it("sends Android previews as data for the native background handler", async () => {
    const { env } = await fcmEnv();
    const f = vi.fn(async (u: RequestInfo | URL, _i?: RequestInit) =>
      String(u) === "https://oauth2.googleapis.com/token"
        ? Response.json({ access_token: "test" }) : new Response(null, { status: 200 }));
    await sendPush(env, [{ platform: "fcm", token: "t", preview: "YWJj" }],
      { title: "Paddock", body: "1 approval waiting", kind: "approvals", badge: 1 }, f);
    const { message } = JSON.parse(f.mock.calls[1][1]!.body as string);
    expect(message.notification).toBeUndefined();
    expect(message.android.notification).toBeUndefined();
    expect(message.android.priority).toBe("high");
    expect(message.data).toEqual({ preview: "YWJj", kind: "approvals", badge: "1" });
  });

  it("flags unregistered tokens", async () => {
    const { env } = await fcmEnv();
    const f = vi.fn(async (u: RequestInfo | URL) =>
      String(u).includes("oauth2")
        ? Response.json({ access_token: "t" })
        : new Response(JSON.stringify({ error: { status: "NOT_FOUND", details: [{ errorCode: "UNREGISTERED" }] } }), { status: 404 }),
    );
    const [r] = await sendPush(env, [{ platform: "fcm", token: "gone" }], { title: "", body: "x" }, f);
    expect(r).toMatchObject({ ok: false, unregistered: true });
  });
});

it("b64url round trip", () => {
  const b = new Uint8Array([0, 251, 255, 1]);
  expect(b64urlDecode(b64urlEncode(b))).toEqual(b);
});
