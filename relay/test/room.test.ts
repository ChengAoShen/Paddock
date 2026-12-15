import { env, runInDurableObject, runDurableObjectAlarm } from "cloudflare:test";
import { describe, expect, it } from "vitest";
import type { Room } from "../src/room";
import { bytes, connect, frame, newHub, open, parse, text } from "./helpers";

describe("worker routing", () => {
  it("serves health and refuses strangers", async () => {
    const hub = await newHub();
    const { SELF } = await import("cloudflare:test");
    expect((await SELF.fetch("http://relay.test/")).status).toBe(200);
    expect((await SELF.fetch(`http://relay.test/v1/rooms/${hub.id}/hub`)).status).toBe(426);
    expect((await connect(hub.id, "hub", "nope")).status).toBe(401);
    const other = await newHub();
    expect((await connect(hub.id, "device", await other.sign("dev:x"))).status).toBe(401);
    expect((await connect(hub.id, "device", await hub.sign("hub"))).status).toBe(403);
    expect((await connect(hub.id, "hub", await hub.sign("dev:x"))).status).toBe(403);
    expect((await connect("not-a-hub", "hub", "x")).status).toBe(400);
  });
});

describe("room forwarding", () => {
  it("forwards opaque frames both ways and reports presence", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    const d = await open(hub.id, "device", await hub.sign("dev:phone", 3600));
    const up = parse(await h.binary());
    expect(up).toMatchObject({ op: 2, peer: "dev:phone" });

    d.ws.send(bytes("ciphertext-1"));
    const f = parse(await h.binary());
    expect(f.op).toBe(1);
    expect(f.peer).toBe("dev:phone");
    expect(text(f.payload)).toBe("ciphertext-1");

    h.ws.send(frame(1, "dev:phone", bytes("ciphertext-2")));
    expect(text(await d.binary())).toBe("ciphertext-2");

    // "ping" is answered without waking the room.
    d.ws.send("ping");
    expect(await d.next()).toBe("pong");

    d.ws.close(1000, "bye");
    expect(parse(await h.binary())).toMatchObject({ op: 3, peer: "dev:phone" });
  });

  it("buffers frames for an offline hub and an offline device", async () => {
    const hub = await newHub();
    const d = await open(hub.id, "device", await hub.sign("dev:phone", 3600));
    d.ws.send(bytes("while hub away 1"));
    d.ws.send(bytes("while hub away 2"));
    await new Promise((r) => setTimeout(r, 50));
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    const got: string[] = [];
    while (got.length < 2) {
      const f = parse(await h.binary());
      if (f.op === 1) got.push(text(f.payload));
    }
    expect(got).toEqual(["while hub away 1", "while hub away 2"]);

    h.ws.send(frame(1, "dev:tablet", bytes("for the tablet")));
    await new Promise((r) => setTimeout(r, 50));
    const t = await open(hub.id, "device", await hub.sign("dev:tablet", 3600));
    expect(text(await t.binary())).toBe("for the tablet");
  });

  it("bounds the buffer and expires it", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    for (let i = 0; i < 10; i++) h.ws.send(frame(1, "dev:away", bytes("m" + i)));
    await new Promise((r) => setTimeout(r, 100));
    const stub = env.ROOMS.get(env.ROOMS.idFromName(hub.id));
    const keys = await runInDurableObject(stub, async (_r: Room, state) => [...(await state.storage.list({ prefix: "buf:" })).keys()]);
    expect(keys.length).toBe(4); // BUFFER_MAX_FRAMES in vitest.config.ts: oldest dropped
    // Pretend the frames are old, then run the alarm.
    await runInDurableObject(stub, async (_r: Room, state) => {
      const all = await state.storage.list({ prefix: "buf:" });
      for (const [k, v] of all) {
        await state.storage.delete(k);
        await state.storage.put(k.replace(/:(\d{15}):/, ":000000000000001:"), v);
      }
    });
    expect(await runDurableObjectAlarm(stub)).toBe(true);
    const left = await runInDurableObject(stub, async (_r: Room, state) => (await state.storage.list({ prefix: "buf:" })).size);
    expect(left).toBe(0);
  });

  it("replaces an older connection of the same peer", async () => {
    const hub = await newHub();
    const tok = await hub.sign("dev:phone", 3600);
    const a = await open(hub.id, "device", tok);
    const b = await open(hub.id, "device", tok);
    expect((await a.waitClosed())?.code).toBe(4000);
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    h.ws.send(frame(1, "dev:phone", bytes("to newest")));
    expect(text(await b.binary())).toBe("to newest");
  });

  it("lets a Hub renew its link: the newer gets the frames", async () => {
    const hub = await newHub();
    const d = await open(hub.id, "device", await hub.sign("dev:phone", 3600));
    const old = await open(hub.id, "hub", await hub.sign("hub"));
    const renewed = await open(hub.id, "hub", await hub.sign("hub"));
    expect((await old.waitClosed())?.code).toBe(4000);
    d.ws.send(bytes("after the renewal"));
    let f = await renewed.binary();
    while (f[0] === 2) f = await renewed.binary(); // the device is up
    expect(f[0]).toBe(1);
    expect(text(f.subarray(2 + f[1]))).toBe("after the renewal");
  });

  it("caps devices per room", async () => {
    const hub = await newHub();
    for (const n of ["a", "b", "c"]) await open(hub.id, "device", await hub.sign("dev:" + n, 3600));
    expect((await connect(hub.id, "device", await hub.sign("dev:d", 3600))).status).toBe(503);
  });

  it("rate limits a flooding connection", async () => {
    const hub = await newHub();
    await open(hub.id, "hub", await hub.sign("hub"));
    const d = await open(hub.id, "device", await hub.sign("dev:flood", 3600));
    for (let i = 0; i < 300; i++) d.ws.send(bytes("x"));
    expect((await d.waitClosed(3000))?.code).toBe(4029);
  });

  it("closes a connection whose token expired", async () => {
    const hub = await newHub();
    const now = Math.floor(Date.now() / 1000);
    const d = await open(hub.id, "device", await hub.sign("dev:late", 2, now));
    await new Promise((r) => setTimeout(r, 2100));
    d.ws.send(bytes("x"));
    expect((await d.waitClosed())?.code).toBe(4001);
  });

  it("lets the hub revoke a device", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    const tok = await hub.sign("dev:lost", 3600);
    const d = await open(hub.id, "device", tok);
    h.ws.send(JSON.stringify({ t: "revoke", id: "r1", peer: "dev:lost", until: Math.floor(Date.now() / 1000) + 3600 }));
    expect(await h.json()).toEqual({ t: "ack", id: "r1" });
    expect((await d.waitClosed())?.code).toBe(4003);
    expect((await connect(hub.id, "device", tok)).status).toBe(403);
    // Devices cannot send control messages.
    const other = await open(hub.id, "device", await hub.sign("dev:other", 3600));
    other.ws.send(JSON.stringify({ t: "revoke", id: "r2", peer: "dev:x", until: 9e9 }));
    await new Promise((r) => setTimeout(r, 50));
    expect((await connect(hub.id, "device", await hub.sign("dev:x", 3600))).status).toBe(101);
  });
});

describe("push through the room", () => {
  it("validates, rate limits and reports unconfigured providers", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    h.ws.send(JSON.stringify({ t: "push", id: "p0", to: [], title: "x", body: "y" }));
    expect(await h.json()).toMatchObject({ id: "p0", error: "no targets" });
    const stub = env.ROOMS.get(env.ROOMS.idFromName(hub.id));
    const calls: string[] = [];
    await runInDurableObject(stub, (r: Room) => {
      r.pushFetch = async (input: RequestInfo | URL) => {
        calls.push(String(input));
        return new Response("{}", { status: 200 });
      };
    });
    const push = { t: "push", to: [{ platform: "apns", token: "abcdef" }], title: "Paddock", body: "2 approvals waiting", badge: 2 };
    h.ws.send(JSON.stringify({ ...push, id: "p1" }));
    const r1 = await h.json();
    // No APNs secret in tests: reported per target, nothing sent.
    expect(r1.results[0]).toMatchObject({ ok: false, error: expect.stringMatching(/not configured/) });
    expect(calls).toEqual([]);
    for (const id of ["p2", "p3"]) {
      h.ws.send(JSON.stringify({ ...push, id }));
      await h.json();
    }
    h.ws.send(JSON.stringify({ ...push, id: "p4" }));
    expect(await h.json()).toMatchObject({ id: "p4", error: "push rate limit" }); // PUSH_PER_10_MIN=3
  });
});

describe("daily message count", () => {
  it("counts a room's messages, tells its Hub past the cap once, and again on reconnect", async () => {
    const hub = await newHub();
    let h = await open(hub.id, "hub", await hub.sign("hub"));
    const d = await open(hub.id, "device", await hub.sign("dev:phone", 3600));
    await h.binary(); // UP
    // ROOM_DAILY_MESSAGES=20 in vitest.config.ts; "ping" is answered by
    // the runtime and not counted.
    for (let i = 0; i < 5; i++) d.ws.send("ping");
    for (let i = 0; i < 25; i++) d.ws.send(bytes("m" + i));
    const limit = await h.json();
    expect(limit).toMatchObject({ t: "limit", cap: 20, count: 21, day: new Date().toISOString().slice(0, 10) });
    // Once: more messages bring no second notice.
    for (let i = 0; i < 25; i++) h.ws.send(frame(1, "dev:phone", bytes("r" + i)));
    await new Promise((r) => setTimeout(r, 100));
    expect(h.msgs.filter((m) => typeof m === "string")).toEqual([]);
    const stub = env.ROOMS.get(env.ROOMS.idFromName(hub.id));
    const stats = await stub.stats();
    expect(stats).toMatchObject({ count: 50, cap: 20, limited: true, hub: true, devices: 1 });
    // A Hub that comes back is told again.
    h.ws.close(1000, "bye");
    h = await open(hub.id, "hub", await hub.sign("hub"));
    expect(await h.json()).toMatchObject({ t: "limit", cap: 20 });
    // The count is kept in storage, not written for every message.
    const saved = await runInDurableObject(stub, async (_r: Room, state) => state.storage.get<{ count: number }>("daily"));
    expect(saved?.count).toBeGreaterThanOrEqual(21);
  });

  it("starts over on a new UTC day", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    h.ws.send(frame(1, "dev:away", bytes("x")));
    await new Promise((r) => setTimeout(r, 50));
    const stub = env.ROOMS.get(env.ROOMS.idFromName(hub.id));
    await runInDurableObject(stub, async (r: Room) => {
      (r as any).daily = { day: "2000-01-01", count: 99999, told: true };
    });
    expect(await stub.stats()).toMatchObject({ count: 0, limited: false });
  });
});

describe("admin read", () => {
  it("needs the admin token and gives the room's count", async () => {
    const { SELF } = await import("cloudflare:test");
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    h.ws.send(frame(1, "dev:away", bytes("x")));
    h.ws.send(frame(1, "dev:away", bytes("y")));
    await new Promise((r) => setTimeout(r, 50));
    const url = `http://relay.test/v1/admin/rooms/${hub.id}`;
    expect((await SELF.fetch(url)).status).toBe(404);
    expect((await SELF.fetch(url, { headers: { Authorization: "Bearer wrong" } })).status).toBe(404);
    expect((await SELF.fetch(url, { headers: { Authorization: "Bearer " + (await hub.sign("hub")) } })).status).toBe(404);
    const r = await SELF.fetch(url, { headers: { Authorization: "Bearer test-admin" } });
    expect(r.status).toBe(200);
    expect(await r.json()).toMatchObject({ count: 2, cap: 20, limited: false, hub: true, devices: 0 });
  });
});
