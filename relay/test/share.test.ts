import { SELF } from "cloudflare:test";
import { describe, expect, it } from "vitest";
import { newHub } from "./helpers";

const base = "http://relay.test";
const defaultInput = { title: "Report", content_type: "text/plain", body_b64: btoa("hello") };
type Hub = Awaited<ReturnType<typeof newHub>>;

async function auth(hub: Hub) {
  return { Authorization: "Bearer " + await hub.sign("hub") };
}

async function create(hub: Hub, extra: Record<string, unknown> = {}) {
  return SELF.fetch(base + "/v1/shares/" + hub.id, {
    method: "POST", headers: await auth(hub), body: JSON.stringify({ ...defaultInput, ...extra }),
  });
}

async function created(res: Response) {
  expect(res.status).toBe(201);
  return res.json<{ id: string; url: string; expires_at: string }>();
}

describe("shares", () => {
  it("creates, serves and revokes an unprotected share", async () => {
    const hub = await newHub();
    const other = await newHub();
    const share = await created(await create(hub));
    expect(Date.parse(share.expires_at) - Date.now()).toBeGreaterThan(6 * 86400_000);
    const res = await SELF.fetch(share.url);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe("hello");
    expect(res.headers.get("content-type")).toBe("text/plain");
    expect(res.headers.get("x-content-type-options")).toBe("nosniff");
    expect(res.headers.get("content-security-policy")).toContain("sandbox");
    expect(res.headers.get("cache-control")).toBe("no-store");
    const revoke = async (owner: Hub) => SELF.fetch(base + "/v1/shares/" + owner.id + "/" + share.id, {
      method: "DELETE", headers: await auth(owner),
    });
    expect((await revoke(other)).status).toBe(403);
    expect((await SELF.fetch(share.url)).status).toBe(200);
    expect((await revoke(hub)).status).toBe(204);
    expect((await SELF.fetch(share.url)).status).toBe(404);
  });

  it("accepts the correct access code via query, header and form", async () => {
    const share = await created(await create(await newHub(), { passcode: "open me" }));
    const prompt = await SELF.fetch(share.url);
    expect(prompt.status).toBe(401);
    expect(await prompt.text()).toContain('method="post"');
    expect((await SELF.fetch(share.url + "?passcode=wrong")).status).toBe(403);
    expect(await (await SELF.fetch(share.url + "?passcode=open+me")).text()).toBe("hello");
    expect(await (await SELF.fetch(share.url, { headers: { "X-Paddock-Passcode": "open me" } })).text()).toBe("hello");
    expect(await (await SELF.fetch(share.url, { method: "POST", body: new URLSearchParams({ passcode: "open me" }) })).text()).toBe("hello");
  });

  it("expires and rejects TTLs above thirty days", async () => {
    const hub = await newHub();
    const share = await created(await create(hub, { ttl_seconds: 1 }));
    await expect.poll(async () => (await SELF.fetch(share.url)).status, { timeout: 3000 }).toBe(404);
    expect((await create(hub, { ttl_seconds: 30 * 86400 + 1 })).status).toBe(400);
  });

  it("accepts exactly 2 MiB and rejects larger content", async () => {
    const hub = await newHub();
    const max = 2 * 1024 * 1024;
    const share = await created(await create(hub, { body_b64: btoa("a".repeat(max)) }));
    expect((await (await SELF.fetch(share.url)).arrayBuffer()).byteLength).toBe(max);
    expect((await create(hub, { body_b64: btoa("a".repeat(max + 1)) })).status).toBe(413);
  });

  it("refuses invalid Hub credentials", async () => {
    const hub = await newHub();
    const res = await SELF.fetch(base + "/v1/shares/" + hub.id, {
      method: "POST", headers: { Authorization: "Bearer " + await hub.sign("dev:phone") },
      body: JSON.stringify(defaultInput),
    });
    expect(res.status).toBe(401);
  });
});
