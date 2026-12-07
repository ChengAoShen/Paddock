import { b64urlDecode, utf8 } from "./b64";

// Relay tokens, as minted by the Hub (internal/pairing/token.go):
//   token  = base64url(claims JSON) "." base64url(Ed25519 signature)
//   signed = "paddock-relay-v1." + base64url(claims JSON)
// The room name is the Hub's Ed25519 public key, so a token proves the Hub
// vouched for the bearer without the relay storing anything.

export interface Claims {
  hub: string;
  sub: string; // "hub" | "dev:<id>" | "pair:<offer>"
  iat: number;
  exp: number;
}

export type Role = "hub" | "device";

const DOMAIN = "paddock-relay-v1.";
const HUB_ID = /^[A-Za-z0-9_-]{43}$/;

// Longest lifetimes the relay accepts, whatever the token says.
const MAX_TTL: Record<string, number> = {
  hub: 15 * 60,
  dev: 31 * 24 * 3600,
  pair: 24 * 3600,
};

export class TokenError extends Error {}

export function isHubId(s: string): boolean {
  return HUB_ID.test(s);
}

export function subjectKind(sub: string): "hub" | "dev" | "pair" | null {
  if (sub === "hub") return "hub";
  const m = /^(dev|pair):([A-Za-z0-9_-]{1,64})$/.exec(sub);
  return m ? (m[1] as "dev" | "pair") : null;
}

export async function verifyToken(token: string, hubId: string, role: Role, now = Date.now() / 1000): Promise<Claims> {
  if (!isHubId(hubId)) throw new TokenError("bad room");
  const dot = token.indexOf(".");
  if (dot <= 0 || token.length > 2048) throw new TokenError("malformed token");
  const p = token.slice(0, dot);
  let claims: Claims;
  let sig: Uint8Array;
  try {
    claims = JSON.parse(new TextDecoder().decode(b64urlDecode(p)));
    sig = b64urlDecode(token.slice(dot + 1));
  } catch {
    throw new TokenError("malformed token");
  }
  if (typeof claims !== "object" || claims === null || claims.hub !== hubId) throw new TokenError("token is for another room");
  if (typeof claims.exp !== "number" || typeof claims.iat !== "number" || typeof claims.sub !== "string") {
    throw new TokenError("malformed claims");
  }
  const kind = subjectKind(claims.sub);
  if (!kind) throw new TokenError("bad subject");
  if ((role === "hub") !== (kind === "hub")) throw new TokenError("token does not match the role");
  const key = await crypto.subtle.importKey("raw", b64urlDecode(hubId), { name: "Ed25519" }, false, ["verify"]);
  const ok = await crypto.subtle.verify({ name: "Ed25519" }, key, sig, utf8(DOMAIN + p));
  if (!ok) throw new TokenError("bad signature");
  if (now >= claims.exp) throw new TokenError("token expired");
  if (claims.exp - now > MAX_TTL[kind] + 60) throw new TokenError("token lives too long");
  return claims;
}
