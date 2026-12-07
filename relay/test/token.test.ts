import { describe, expect, it } from "vitest";
import { verifyToken } from "../src/token";
import { newHub } from "./helpers";

describe("relay tokens", () => {
  it("accepts a token signed by the room's hub", async () => {
    const hub = await newHub();
    const c = await verifyToken(await hub.sign("dev:abc", 3600), hub.id, "device");
    expect(c.sub).toBe("dev:abc");
    expect((await verifyToken(await hub.sign("hub", 300), hub.id, "hub")).sub).toBe("hub");
    expect((await verifyToken(await hub.sign("pair:offer1", 600), hub.id, "device")).sub).toBe("pair:offer1");
  });

  it("rejects other hubs, bad signatures, expiry, roles and long lives", async () => {
    const hub = await newHub();
    const other = await newHub();
    const tok = await hub.sign("dev:abc", 3600);
    await expect(verifyToken(await other.sign("dev:abc"), hub.id, "device")).rejects.toThrow(/another room/);
    await expect(verifyToken(tok.slice(0, -4) + "AAAA", hub.id, "device")).rejects.toThrow(/signature/);
    await expect(verifyToken(tok, hub.id, "device", Date.now() / 1000 + 7200)).rejects.toThrow(/expired/);
    await expect(verifyToken(tok, hub.id, "hub")).rejects.toThrow(/role/);
    await expect(verifyToken(await hub.sign("hub"), hub.id, "device")).rejects.toThrow(/role/);
    await expect(verifyToken(await hub.sign("hub", 3600 * 5), hub.id, "hub")).rejects.toThrow(/too long/);
    await expect(verifyToken(await hub.sign("root"), hub.id, "device")).rejects.toThrow(/subject/);
    await expect(verifyToken("garbage", hub.id, "device")).rejects.toThrow(/malformed/);
    await expect(verifyToken(tok, "short", "device")).rejects.toThrow(/room/);
  });
});
