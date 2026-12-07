import { SELF } from "cloudflare:test";
import { b64urlEncode, utf8 } from "../src/b64";

export interface HubKey {
  id: string;
  sign(sub: string, ttl?: number, iat?: number): Promise<string>;
}

export async function newHub(): Promise<HubKey> {
  const kp = (await crypto.subtle.generateKey({ name: "Ed25519" }, true, ["sign", "verify"])) as CryptoKeyPair;
  const raw = (await crypto.subtle.exportKey("raw", kp.publicKey)) as ArrayBuffer;
  const id = b64urlEncode(raw);
  return {
    id,
    async sign(sub, ttl = 300, iat = Math.floor(Date.now() / 1000)) {
      const p = b64urlEncode(utf8(JSON.stringify({ hub: id, sub, iat, exp: iat + ttl })));
      const sig = await crypto.subtle.sign({ name: "Ed25519" }, kp.privateKey, utf8("paddock-relay-v1." + p));
      return p + "." + b64urlEncode(sig);
    },
  };
}

export class Sock {
  msgs: (string | Uint8Array)[] = [];
  waiters: (() => void)[] = [];
  closed: { code: number; reason: string } | null = null;
  constructor(public ws: WebSocket) {
    (ws as any).binaryType = "arraybuffer";
    ws.accept();
    ws.addEventListener("message", (e) => {
      this.msgs.push(typeof e.data === "string" ? e.data : new Uint8Array(e.data as ArrayBuffer));
      this.waiters.splice(0).forEach((w) => w());
    });
    ws.addEventListener("close", (e) => {
      this.closed = { code: e.code, reason: e.reason };
      this.waiters.splice(0).forEach((w) => w());
    });
  }
  async next(ms = 2000): Promise<string | Uint8Array> {
    const end = Date.now() + ms;
    while (!this.msgs.length) {
      if (this.closed) throw new Error(`closed ${this.closed.code} ${this.closed.reason}`);
      const left = end - Date.now();
      if (left <= 0) throw new Error("timeout waiting for a message");
      await new Promise<void>((r) => {
        this.waiters.push(r);
        setTimeout(r, left);
      });
    }
    return this.msgs.shift()!;
  }
  async binary(): Promise<Uint8Array> {
    for (;;) {
      const m = await this.next();
      if (typeof m !== "string") return m;
    }
  }
  async json(): Promise<any> {
    for (;;) {
      const m = await this.next();
      if (typeof m === "string" && m.startsWith("{")) return JSON.parse(m);
    }
  }
  async waitClosed(ms = 2000) {
    const end = Date.now() + ms;
    while (!this.closed && Date.now() < end) await new Promise((r) => setTimeout(r, 10));
    return this.closed;
  }
}

export async function connect(hubId: string, role: "hub" | "device", token: string): Promise<Response> {
  return SELF.fetch(`http://relay.test/v1/rooms/${hubId}/${role}`, {
    headers: { Upgrade: "websocket", Authorization: "Bearer " + token },
  });
}

export async function open(hubId: string, role: "hub" | "device", token: string): Promise<Sock> {
  const r = await connect(hubId, role, token);
  if (r.status !== 101 || !r.webSocket) throw new Error(`upgrade failed: ${r.status} ${await r.text()}`);
  return new Sock(r.webSocket);
}

export function frame(op: number, peer: string, payload: Uint8Array = new Uint8Array()): Uint8Array {
  const p = utf8(peer);
  const out = new Uint8Array(2 + p.length + payload.length);
  out[0] = op;
  out[1] = p.length;
  out.set(p, 2);
  out.set(payload, 2 + p.length);
  return out;
}

export function parse(b: Uint8Array): { op: number; peer: string; payload: Uint8Array } {
  return { op: b[0], peer: new TextDecoder().decode(b.subarray(2, 2 + b[1])), payload: b.slice(2 + b[1]) };
}

export const bytes = (s: string) => utf8(s);
export const text = (b: Uint8Array) => new TextDecoder().decode(b);
