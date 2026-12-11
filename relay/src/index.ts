import type { Env } from "./env";
import { OFFER_ID, PIN } from "./rendezvous";
import { TokenError, isHubId, verifyToken, type Role } from "./token";

import { shareRoute } from "./share";

export { Share } from "./share";
export { Room } from "./room";
export { Rendezvous } from "./rendezvous";

// Paddock relay entry point. Routes:
//   GET /                              health
//   GET /v1/rooms/{hubId}/hub          WebSocket for the Hub
//   GET /v1/rooms/{hubId}/device       WebSocket for a paired device
//   GET /v1/pair/{pin}?offer={id}      WebSocket for a phone with a short
//                                      pairing code (rendezvous.ts)
//   GET /v1/admin/rooms/{hubId}        the room's messages today (JSON),
//                                      for the relay's owner: Bearer
//                                      ADMIN_TOKEN (a secret); 404 unset
// Tokens (Authorization: Bearer … or ?token=…) are checked here, before a
// Durable Object is woken, then the request goes to the Hub's room. A
// short code has no token: its offer must have been opened by its Hub.

const ROUTE = /^\/v1\/rooms\/([^/]+)\/(hub|device)$/;
const PAIR = /^\/v1\/pair\/([^/]+)$/;
const ADMIN = /^\/v1\/admin\/rooms\/([^/]+)$/;

// sameText compares in time that does not depend on where they differ.
function sameText(a: string, b: string): boolean {
  const x = new TextEncoder().encode(a);
  const y = new TextEncoder().encode(b);
  let d = x.length ^ y.length;
  for (let i = 0; i < Math.max(x.length, y.length); i++) d |= (x[i] ?? 0) ^ (y[i] ?? 0);
  return d === 0;
}

export default {
  async fetch(req: Request, env: Env): Promise<Response> {
    const url = new URL(req.url);
    if (url.pathname === "/" || url.pathname === "/healthz") {
      return new Response("paddock relay\n", { headers: { "content-type": "text/plain" } });
    }
    const share = await shareRoute(req, env, url);
    if (share) return share;
    const admin = ADMIN.exec(url.pathname);
    if (admin) {
      const want = env.ADMIN_TOKEN ?? "";
      const auth = req.headers.get("Authorization") ?? "";
      if (!want || !sameText(auth, "Bearer " + want)) return new Response("not found", { status: 404 });
      if (!isHubId(admin[1])) return new Response("bad room", { status: 400 });
      const stats = await env.ROOMS.get(env.ROOMS.idFromName(admin[1])).stats();
      return Response.json(stats, { headers: { "cache-control": "no-store" } });
    }
    const pair = PAIR.exec(url.pathname);
    const m = ROUTE.exec(url.pathname);
    if (!m && !pair) return new Response("not found", { status: 404 });
    if (m && !isHubId(m[1])) return new Response("bad room", { status: 400 });
    if (req.method !== "GET" || req.headers.get("Upgrade")?.toLowerCase() !== "websocket") {
      return new Response("expected a WebSocket upgrade", { status: 426 });
    }
    if (env.CONNECT_LIMITER) {
      const ip = req.headers.get("CF-Connecting-IP") ?? "unknown";
      const { success } = await env.CONNECT_LIMITER.limit({ key: ip });
      if (!success) return new Response("too many connection attempts", { status: 429 });
    }
    if (pair) {
      const pin = pair[1];
      const offer = url.searchParams.get("offer") ?? "";
      if (!PIN.test(pin) || !OFFER_ID.test(offer)) return new Response("bad pairing code", { status: 400 });
      const found = await env.RENDEZVOUS.get(env.RENDEZVOUS.idFromName(pin)).find(offer);
      if (!found) return new Response("no such pairing offer", { status: 404 });
      const headers = new Headers(req.headers);
      headers.delete("Authorization");
      headers.set("X-Paddock-Role", "device");
      headers.set("X-Paddock-Peer", "pair:" + offer);
      headers.set("X-Paddock-Exp", String(found.until));
      const stub = env.ROOMS.get(env.ROOMS.idFromName(found.hub));
      return stub.fetch(new Request(url.toString(), { method: "GET", headers }));
    }
    const [, hubId, role] = m as unknown as [string, string, Role];
    const auth = req.headers.get("Authorization") ?? "";
    const token = auth.startsWith("Bearer ") ? auth.slice(7) : (url.searchParams.get("token") ?? "");
    let claims;
    try {
      claims = await verifyToken(token, hubId, role);
    } catch (e) {
      const status = e instanceof TokenError && /role/.test(e.message) ? 403 : 401;
      return new Response(e instanceof TokenError ? e.message : "unauthorized", { status });
    }
    const headers = new Headers(req.headers);
    headers.delete("Authorization");
    headers.set("X-Paddock-Role", role);
    headers.set("X-Paddock-Peer", claims.sub === "hub" ? "hub" : claims.sub);
    headers.set("X-Paddock-Exp", String(claims.exp));
    headers.set("X-Paddock-Room", hubId);
    const stub = env.ROOMS.get(env.ROOMS.idFromName(hubId));
    return stub.fetch(new Request(url.toString(), { method: "GET", headers }));
  },
} satisfies ExportedHandler<Env>;
