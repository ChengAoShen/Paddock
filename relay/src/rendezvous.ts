import { DurableObject } from "cloudflare:workers";
import { b64urlEncode, utf8 } from "./b64";
import type { Env } from "./env";

// Rendezvous for short pairing codes (internal/pairing/short.go). A short
// code names its Hub by a pin, SHA-256(hub ID)[:16] base64url, not by the
// hub ID itself, and carries no relay token. While a pairing offer is
// open its Hub says so over its own room link ({"t":"offer"}); the room
// files it here, in the Durable Object named by the Hub's pin. A phone
// then asks for GET /v1/pair/{pin}?offer={id}: if that Hub opened that
// offer and it has not run out, the worker admits the phone to the Hub's
// room as "pair:{id}", the subject a pairing token would have given it.
//
// The relay stays untrusted: the phone checks the Hub's keys against its
// pin and pairs with Noise; the relay learns the pin and the offer ID,
// which are hashes, never the secret. Only the room of the Hub whose ID
// hashes to the pin files offers here, and only a Hub can open its room.

export const MAX_OFFERS = 32; // open offers kept per Hub
export const MAX_OFFER_TTL = 24 * 3600;

export async function pinOf(hubId: string): Promise<string> {
  const sum = new Uint8Array(await crypto.subtle.digest("SHA-256", utf8(hubId)));
  return b64urlEncode(sum.slice(0, 16));
}

export const PIN = /^[A-Za-z0-9_-]{22}$/;
export const OFFER_ID = /^[A-Za-z0-9_-]{1,64}$/;

interface Entry {
  hub: string;
  until: number; // unix seconds
}

export class Rendezvous extends DurableObject<Env> {
  // open files an offer of hub's until the given time.
  async open(hub: string, offer: string, until: number): Promise<void> {
    const all = await this.ctx.storage.list<Entry>({ prefix: "o:" });
    const now = Date.now() / 1000;
    const drop = [...all].filter(([, e]) => e.until <= now || e.hub !== hub).map(([k]) => k);
    if (all.size - drop.length >= MAX_OFFERS) {
      // Keep within bounds: the offer that runs out first goes.
      const live = [...all].filter(([k]) => !drop.includes(k)).sort((a, b) => a[1].until - b[1].until);
      drop.push(live[0][0]);
    }
    if (drop.length) await this.ctx.storage.delete(drop);
    await this.ctx.storage.put<Entry>("o:" + offer, { hub, until });
    const alarm = await this.ctx.storage.getAlarm();
    if (alarm === null || alarm > until * 1000) await this.ctx.storage.setAlarm(until * 1000 + 1000);
  }

  // find is the Hub that opened offer, while it is open.
  async find(offer: string): Promise<Entry | null> {
    const e = await this.ctx.storage.get<Entry>("o:" + offer);
    return e && e.until > Date.now() / 1000 ? e : null;
  }

  async alarm(): Promise<void> {
    const all = await this.ctx.storage.list<Entry>({ prefix: "o:" });
    const now = Date.now() / 1000;
    let next = Infinity;
    const drop: string[] = [];
    for (const [k, e] of all) {
      if (e.until <= now) drop.push(k);
      else next = Math.min(next, e.until);
    }
    if (drop.length) await this.ctx.storage.delete(drop);
    if (next < Infinity) await this.ctx.storage.setAlarm(next * 1000 + 1000);
  }
}
