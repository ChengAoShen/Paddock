import type { Env } from "./env";
import { TokenError, isHubId, verifyToken, type Role } from "./token";

export { Room } from "./room";

// Paddock relay entry point. Routes:
//   GET /                              health
//   GET /v1/rooms/{hubId}/hub          WebSocket for the Hub
//   GET /v1/rooms/{hubId}/device       WebSocket for a paired device
// Tokens (Authorization: Bearer … or ?token=…) are checked here, before a
// Durable Object is woken, then the request goes to the Hub's room.

const ROUTE = /^\/v1\/rooms\/([^/]+)\/(hub|device)$/;

export default {
  async fetch(req: Request, env: Env): Promise<Response> {
    const url = new URL(req.url);
    if (url.pathname === "/" || url.pathname === "/healthz") {
      return new Response("paddock relay\n", { headers: { "content-type": "text/plain" } });
    }
    const m = ROUTE.exec(url.pathname);
    if (!m) return new Response("not found", { status: 404 });
    const [, hubId, role] = m as unknown as [string, string, Role];
    if (!isHubId(hubId)) return new Response("bad room", { status: 400 });
    if (req.method !== "GET" || req.headers.get("Upgrade")?.toLowerCase() !== "websocket") {
      return new Response("expected a WebSocket upgrade", { status: 426 });
    }
    if (env.CONNECT_LIMITER) {
      const ip = req.headers.get("CF-Connecting-IP") ?? "unknown";
      const { success } = await env.CONNECT_LIMITER.limit({ key: ip });
      if (!success) return new Response("too many connection attempts", { status: 429 });
    }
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
    const stub = env.ROOMS.get(env.ROOMS.idFromName(hubId));
    return stub.fetch(new Request(url.toString(), { method: "GET", headers }));
  },
} satisfies ExportedHandler<Env>;
