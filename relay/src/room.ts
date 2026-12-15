import { DurableObject } from "cloudflare:workers";
import { num, type Env } from "./env";
import { sendPush, validate, type PushMessage, type PushTarget, type Fetch } from "./push";
import { Bucket } from "./ratelimit";
import { MAX_OFFER_TTL, OFFER_ID, pinOf } from "./rendezvous";

// One room per Hub. The Hub and its devices connect over hibernatable
// WebSockets; the room forwards opaque, end-to-end encrypted frames:
//
//   Hub  -> room   0x01 SEND | u8 len | peer | payload
//   room -> Hub    0x01 FROM | u8 len | peer | payload
//   room -> Hub    0x02 UP   | u8 len | peer
//   room -> Hub    0x03 DOWN | u8 len | peer
//   device <-> room  bare payload (always to/from the Hub)
//
// Frames for a peer that is offline are kept in storage for a short while
// (BUFFER_TTL_SECONDS, bounded in count and bytes) and delivered when it
// reconnects. The room never sees plaintext: payloads are Noise messages.
//
// Text messages: "ping" -> "pong" is answered by the runtime without
// waking the room. The Hub may send JSON control messages:
//   {"t":"push","id":…,"to":[…],"title":…,"body":…,"badge":…,"collapse":…,"kind":…}
//   {"t":"revoke","id":…,"peer":"dev:…","until":unix}
//   {"t":"offer","id":…,"offer":"<offer id>","until":unix}   (rendezvous.ts)
// and gets {"t":"push_result","id":…,"results":[…]} / {"t":"ack","id":…}
// or {"t":"error","id":…,"error":…}.
//
// Every message the room receives is a billed request of its Durable
// Object, and this relay is shared by every Paddock user. The room counts
// them per UTC day (in memory, written to storage every COUNT_FLUSH
// messages and when a socket closes: not a storage write per message).
// Past ROOM_DAILY_MESSAGES the Hub is told, once a day and again when it
// reconnects, {"t":"limit","day":"YYYY-MM-DD","count":…,"cap":…} so its
// devices prefer direct routes; forwarding goes on. Hubs from before it
// ignore the message. The count is logged when the limit is passed and
// when a day ends, and read at GET /v1/admin/rooms/{hubId} (index.ts).

const OP_SEND = 1;
const OP_UP = 2;
const OP_DOWN = 3;
const MAX_FRAME = 70 * 1024;
const COUNT_FLUSH = 250;

export interface RoomStats {
  day: string;
  count: number;
  cap: number;
  limited: boolean;
  hub: boolean;
  devices: number;
}

interface DayCount {
  day: string;
  count: number;
  told: boolean;
}

function utcDay(t = Date.now()): string {
  return new Date(t).toISOString().slice(0, 10);
}

interface Attachment {
  role: "hub" | "device";
  peer: string; // "hub" for the hub
  exp: number; // token expiry, unix seconds
  id: string;
}

export class Room extends DurableObject<Env> {
  private buckets = new Map<string, { frames: Bucket; bytes: Bucket }>();
  // Today's message count (null until read from storage after a wake),
  // and how many of it are not written yet.
  private daily: DayCount | null = null;
  private unsaved = 0;
  // Tests replace this to observe pushes.
  pushFetch: Fetch = (...a) => fetch(...a);

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair("ping", "pong"));
  }

  private get cfg() {
    const e = this.env;
    return {
      ttl: num(e.BUFFER_TTL_SECONDS, 120),
      maxBytes: num(e.BUFFER_MAX_BYTES, 1 << 20),
      maxFrames: num(e.BUFFER_MAX_FRAMES, 512),
      maxDevices: num(e.MAX_DEVICES, 32),
      fps: num(e.RATE_FRAMES_PER_SECOND, 400),
      bps: num(e.RATE_BYTES_PER_SECOND, 8 << 20),
      pushes: num(e.PUSH_PER_10_MIN, 120),
      dailyCap: num(e.ROOM_DAILY_MESSAGES, 20000),
    };
  }

  async fetch(req: Request): Promise<Response> {
    const role = req.headers.get("X-Paddock-Role") as "hub" | "device" | null;
    const peer = req.headers.get("X-Paddock-Peer") ?? "";
    const exp = Number(req.headers.get("X-Paddock-Exp") ?? 0);
    if ((role !== "hub" && role !== "device") || !peer) return new Response("bad request", { status: 400 });

    // The room's own name (the Hub ID), which "offer" needs: given by the
    // worker on each Hub connection.
    const room = req.headers.get("X-Paddock-Room");
    if (role === "hub" && room) await this.ctx.storage.put("room", room);

    if (role === "device") {
      const until = await this.ctx.storage.get<number>("revoked:" + peer);
      if (until && until > Date.now() / 1000) return new Response("revoked", { status: 403 });
      const others = this.ctx.getWebSockets("device").filter((ws) => this.att(ws)?.peer !== peer);
      if (others.length >= this.cfg.maxDevices) return new Response("too many devices in this room", { status: 503 });
    }

    const tag = role === "hub" ? "hub" : "peer:" + peer;
    for (const old of this.ctx.getWebSockets(tag)) {
      try {
        old.close(4000, "replaced by a newer connection");
      } catch {}
    }

    const pair = new WebSocketPair();
    const [client, server] = [pair[0], pair[1]];
    this.ctx.acceptWebSocket(server, role === "hub" ? ["hub"] : ["device", tag]);
    const att: Attachment = { role, peer, exp, id: crypto.randomUUID() };
    server.serializeAttachment(att);

    if (role === "hub") {
      for (const ws of this.ctx.getWebSockets("device")) {
        const a = this.att(ws);
        if (a) this.safeSend(server, peerFrame(OP_UP, a.peer));
      }
      await this.flush("hub", server);
      const d = await this.today();
      if (d.count > this.cfg.dailyCap) this.tellLimit(server, d);
    } else {
      const hub = this.hub();
      if (hub) this.safeSend(hub, peerFrame(OP_UP, peer));
      await this.flush(peer, server);
    }
    return new Response(null, { status: 101, webSocket: client });
  }

  private att(ws: WebSocket): Attachment | null {
    try {
      return ws.deserializeAttachment() as Attachment;
    } catch {
      return null;
    }
  }

  // The Hub's link. A Hub renewing its token connects again before the
  // old link closes; the one still open is the newer.
  private hub(): WebSocket | undefined {
    const all = this.ctx.getWebSockets("hub");
    return all.find((ws) => ws.readyState === WebSocket.OPEN) ?? all[0];
  }

  private safeSend(ws: WebSocket, data: ArrayBuffer | Uint8Array | string): boolean {
    try {
      ws.send(data);
      return true;
    } catch {
      return false;
    }
  }

  private limit(ws: WebSocket, a: Attachment, size: number): boolean {
    let b = this.buckets.get(a.id);
    if (!b) {
      b = { frames: new Bucket(this.cfg.fps), bytes: new Bucket(this.cfg.bps) };
      this.buckets.set(a.id, b);
    }
    return b.frames.take(1) && b.bytes.take(size);
  }

  async webSocketMessage(ws: WebSocket, msg: ArrayBuffer | string): Promise<void> {
    await this.count();
    const a = this.att(ws);
    if (!a) return;
    if (a.exp && a.exp <= Date.now() / 1000) {
      ws.close(4001, "token expired");
      return;
    }
    const size = typeof msg === "string" ? msg.length : msg.byteLength;
    if (size > MAX_FRAME) {
      ws.close(1009, "frame too large");
      return;
    }
    if (!this.limit(ws, a, size)) {
      ws.close(4029, "rate limited");
      return;
    }
    if (typeof msg === "string") {
      if (a.role === "hub") await this.control(ws, msg);
      return;
    }
    const b = new Uint8Array(msg);
    if (a.role === "hub") {
      if (b.length < 2 || b[0] !== OP_SEND || b.length < 2 + b[1]) return;
      const peer = new TextDecoder().decode(b.subarray(2, 2 + b[1]));
      const payload = b.slice(2 + b[1]);
      const targets = this.ctx.getWebSockets("peer:" + peer);
      if (!(targets.length && this.safeSend(targets[0], payload))) await this.buffer(peer, payload);
    } else {
      const frame = peerFrame(OP_SEND, a.peer, b);
      const hub = this.hub();
      if (!(hub && this.safeSend(hub, frame))) await this.buffer("hub", frame);
    }
  }

  async webSocketClose(ws: WebSocket, code: number, reason: string): Promise<void> {
    this.gone(ws);
    await this.saveCount();
    try {
      ws.close(code === 1005 || code === 1006 ? 1000 : code, reason);
    } catch {}
  }

  async webSocketError(ws: WebSocket): Promise<void> {
    this.gone(ws);
  }

  private gone(ws: WebSocket) {
    const a = this.att(ws);
    if (!a) return;
    this.buckets.delete(a.id);
    if (a.role !== "device") return;
    const still = this.ctx.getWebSockets("peer:" + a.peer).some((w) => w !== ws && w.readyState === WebSocket.OPEN);
    const hub = this.hub();
    if (!still && hub) this.safeSend(hub, peerFrame(OP_DOWN, a.peer));
  }

  // --- the daily message count ---

  private async today(): Promise<DayCount> {
    if (!this.daily) {
      this.daily = (await this.ctx.storage.get<DayCount>("daily")) ?? { day: utcDay(), count: 0, told: false };
    }
    const day = utcDay();
    if (this.daily.day !== day) {
      const prev = this.daily;
      if (prev.count) console.log(JSON.stringify({ room: await this.name(), day: prev.day, messages: prev.count }));
      this.daily = { day, count: 0, told: false };
      this.unsaved = 1; // written with the next count
    }
    return this.daily;
  }

  private async count() {
    const d = await this.today();
    d.count++;
    if (++this.unsaved >= COUNT_FLUSH) await this.saveCount();
    if (d.count > this.cfg.dailyCap && !d.told) {
      d.told = true;
      console.log(JSON.stringify({ room: await this.name(), day: d.day, messages: d.count, limit: this.cfg.dailyCap }));
      const hub = this.hub();
      if (hub) this.tellLimit(hub, d);
      await this.saveCount();
    }
  }

  private async saveCount() {
    if (!this.daily || !this.unsaved) return;
    this.unsaved = 0;
    await this.ctx.storage.put("daily", this.daily);
  }

  private tellLimit(ws: WebSocket, d: DayCount) {
    this.reply(ws, { t: "limit", day: d.day, count: d.count, cap: this.cfg.dailyCap });
  }

  private async name(): Promise<string> {
    return (await this.ctx.storage.get<string>("room")) ?? this.ctx.id.toString();
  }

  // stats is the admin read (index.ts): an RPC, one request.
  async stats(): Promise<RoomStats> {
    const d = await this.today();
    return {
      day: d.day,
      count: d.count,
      cap: this.cfg.dailyCap,
      limited: d.count > this.cfg.dailyCap,
      hub: !!this.hub(),
      devices: this.ctx.getWebSockets("device").length,
    };
  }

  // --- buffering for offline peers ---

  private seq = 0;

  private async buffer(peer: string, payload: Uint8Array) {
    const { ttl, maxBytes, maxFrames } = this.cfg;
    const now = Date.now();
    const prefix = `buf:${peer}:`;
    const key = prefix + String(now).padStart(15, "0") + ":" + String(this.seq++ % 1e6).padStart(6, "0");
    await this.ctx.storage.put(key, payload);
    // Keep within bounds, dropping the oldest frames first.
    const all = await this.ctx.storage.list<Uint8Array>({ prefix });
    let bytes = 0;
    for (const v of all.values()) bytes += v.byteLength;
    const drop: string[] = [];
    let n = all.size;
    for (const [k, v] of all) {
      if (n <= maxFrames && bytes <= maxBytes) break;
      drop.push(k);
      n--;
      bytes -= v.byteLength;
    }
    if (drop.length) await this.ctx.storage.delete(drop);
    if ((await this.ctx.storage.getAlarm()) === null) await this.ctx.storage.setAlarm(now + ttl * 1000);
  }

  private async flush(peer: string, ws: WebSocket) {
    const prefix = `buf:${peer}:`;
    const all = await this.ctx.storage.list<Uint8Array>({ prefix });
    if (!all.size) return;
    const cutoff = Date.now() - this.cfg.ttl * 1000;
    for (const [k, v] of all) {
      const ts = Number(k.slice(prefix.length, prefix.length + 15));
      if (ts >= cutoff) this.safeSend(ws, v);
    }
    await this.ctx.storage.delete([...all.keys()]);
  }

  async alarm(): Promise<void> {
    const cutoff = Date.now() - this.cfg.ttl * 1000;
    const all = await this.ctx.storage.list({ prefix: "buf:" });
    const drop: string[] = [];
    let remaining = 0;
    for (const k of all.keys()) {
      const ts = Number(k.split(":").at(-2));
      if (ts < cutoff) drop.push(k);
      else remaining++;
    }
    if (drop.length) await this.ctx.storage.delete(drop);
    const revoked = await this.ctx.storage.list<number>({ prefix: "revoked:" });
    const now = Date.now() / 1000;
    for (const [k, until] of revoked) if (until <= now) await this.ctx.storage.delete(k);
    if (remaining) await this.ctx.storage.setAlarm(Date.now() + this.cfg.ttl * 1000);
  }

  // --- control messages from the Hub ---

  private reply(ws: WebSocket, v: object) {
    this.safeSend(ws, JSON.stringify(v));
  }

  private async control(ws: WebSocket, text: string) {
    let m: any;
    try {
      m = JSON.parse(text);
    } catch {
      return;
    }
    if (!m || typeof m !== "object") return;
    const id = typeof m.id === "string" ? m.id.slice(0, 64) : undefined;
    switch (m.t) {
      case "push": {
        const msg: PushMessage = { title: m.title ?? "", body: m.body, badge: m.badge, collapse: m.collapse || undefined, kind: m.kind || undefined };
        const bad = validate(m.to, msg);
        if (bad) return this.reply(ws, { t: "push_result", id, error: bad, results: [] });
        if (!(await this.takePush())) return this.reply(ws, { t: "push_result", id, error: "push rate limit", results: [] });
        const results = await sendPush(this.env, m.to as PushTarget[], msg, this.pushFetch);
        return this.reply(ws, { t: "push_result", id, results });
      }
      case "revoke": {
        const peer = String(m.peer ?? "");
        if (!/^(dev|pair):[A-Za-z0-9_-]{1,64}$/.test(peer)) return this.reply(ws, { t: "error", id, error: "bad peer" });
        const until = Math.min(Number(m.until) || 0, Date.now() / 1000 + 31 * 24 * 3600);
        await this.ctx.storage.put("revoked:" + peer, until);
        for (const d of this.ctx.getWebSockets("peer:" + peer)) {
          try {
            d.close(4003, "revoked");
          } catch {}
        }
        await this.ctx.storage.delete([...(await this.ctx.storage.list({ prefix: `buf:${peer}:` })).keys()]);
        if ((await this.ctx.storage.getAlarm()) === null) await this.ctx.storage.setAlarm(Date.now() + this.cfg.ttl * 1000);
        return this.reply(ws, { t: "ack", id });
      }
      case "offer": {
        const offer = String(m.offer ?? "");
        const now = Date.now() / 1000;
        const until = Math.min(Number(m.until) || 0, now + MAX_OFFER_TTL);
        if (!OFFER_ID.test(offer) || until <= now) return this.reply(ws, { t: "error", id, error: "bad offer" });
        const hub = await this.ctx.storage.get<string>("room");
        if (!hub) return this.reply(ws, { t: "error", id, error: "room unnamed" });
        const pin = await pinOf(hub);
        await this.env.RENDEZVOUS.get(this.env.RENDEZVOUS.idFromName(pin)).open(hub, offer, until);
        return this.reply(ws, { t: "ack", id });
      }
      default:
        return this.reply(ws, { t: "error", id, error: "unknown message" });
    }
  }

  private async takePush(): Promise<boolean> {
    const window = 10 * 60 * 1000;
    const now = Date.now();
    const stamps = ((await this.ctx.storage.get<number[]>("pushes")) ?? []).filter((t) => now - t < window);
    if (stamps.length >= this.cfg.pushes) return false;
    stamps.push(now);
    await this.ctx.storage.put("pushes", stamps);
    return true;
  }
}

function peerFrame(op: number, peer: string, payload?: Uint8Array): Uint8Array {
  const p = new TextEncoder().encode(peer);
  const out = new Uint8Array(2 + p.length + (payload?.length ?? 0));
  out[0] = op;
  out[1] = p.length;
  out.set(p, 2);
  if (payload) out.set(payload, 2 + p.length);
  return out;
}
