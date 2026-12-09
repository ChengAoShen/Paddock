import { SELF } from "cloudflare:test";
import { describe, expect, it } from "vitest";
import { pinOf } from "../src/rendezvous";
import { Sock, bytes, newHub, open, parse, text } from "./helpers";

async function pairConnect(pin: string, offer: string): Promise<Response> {
  return SELF.fetch(`http://relay.test/v1/pair/${pin}?offer=${encodeURIComponent(offer)}`, { headers: { Upgrade: "websocket" } });
}

async function openOffer(h: Sock, offer: string, ttl = 600): Promise<any> {
  h.ws.send(JSON.stringify({ t: "offer", id: "o1", offer, until: Math.floor(Date.now() / 1000) + ttl }));
  return h.json();
}

describe("short pairing codes", () => {
  it("admit a phone to the room of the Hub that opened the offer", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    const pin = await pinOf(hub.id);
    // Not opened yet: refused before any room is touched.
    expect((await pairConnect(pin, "offer123")).status).toBe(404);
    expect(await openOffer(h, "offer123")).toMatchObject({ t: "ack", id: "o1" });

    const r = await pairConnect(pin, "offer123");
    expect(r.status).toBe(101);
    const d = new Sock(r.webSocket!);
    expect(parse(await h.binary())).toMatchObject({ op: 2, peer: "pair:offer123" });
    d.ws.send(bytes("noise-1"));
    const f = parse(await h.binary());
    expect(f.peer).toBe("pair:offer123");
    expect(text(f.payload)).toBe("noise-1");

    // Another offer ID, another Hub's pin, a malformed pin: refused.
    expect((await pairConnect(pin, "offer999")).status).toBe(404);
    expect((await pairConnect(await pinOf((await newHub()).id), "offer123")).status).toBe(404);
    expect((await pairConnect("short", "offer123")).status).toBe(400);
    expect((await pairConnect(pin, "")).status).toBe(400);
    expect((await SELF.fetch(`http://relay.test/v1/pair/${pin}?offer=offer123`)).status).toBe(426);
  });

  it("refuse an offer after its time and a bad offer message", async () => {
    const hub = await newHub();
    const h = await open(hub.id, "hub", await hub.sign("hub"));
    expect(await openOffer(h, "brief", 1)).toMatchObject({ t: "ack" });
    await new Promise((r) => setTimeout(r, 1100));
    expect((await pairConnect(await pinOf(hub.id), "brief")).status).toBe(404);
    expect(await openOffer(h, "bad id!")).toMatchObject({ t: "error", error: "bad offer" });
    expect(await openOffer(h, "late", -5)).toMatchObject({ t: "error", error: "bad offer" });
  });

  it("are opened only by a Hub, through its own room", async () => {
    const hub = await newHub();
    const d = await open(hub.id, "device", await hub.sign("dev:phone", 3600));
    d.ws.send(JSON.stringify({ t: "offer", id: "x", offer: "sneaky", until: Math.floor(Date.now() / 1000) + 600 }));
    await new Promise((r) => setTimeout(r, 50));
    expect((await pairConnect(await pinOf(hub.id), "sneaky")).status).toBe(404);
  });
});
