import type { Room } from "./room";
import type { Rendezvous } from "./rendezvous";

import type { Share } from "./share";

export interface Env {
  SHARES?: DurableObjectNamespace<Share>;
  ROOMS: DurableObjectNamespace<Room>;
  RENDEZVOUS: DurableObjectNamespace<Rendezvous>;
  CONNECT_LIMITER?: { limit(o: { key: string }): Promise<{ success: boolean }> };

  BUFFER_TTL_SECONDS?: string;
  BUFFER_MAX_BYTES?: string;
  BUFFER_MAX_FRAMES?: string;
  MAX_DEVICES?: string;
  RATE_FRAMES_PER_SECOND?: string;
  RATE_BYTES_PER_SECOND?: string;
  PUSH_PER_10_MIN?: string;
  // Messages a room may receive in a UTC day before its Hub is told
  // ({"t":"limit"}) to prefer direct routes. Forwarding goes on.
  ROOM_DAILY_MESSAGES?: string;
  // Reads per-room counts at GET /v1/admin/rooms/{hubId} (secret).
  ADMIN_TOKEN?: string;

  APNS_TOPIC?: string;
  APNS_TEAM_ID?: string;
  APNS_KEY_ID?: string;
  APNS_KEY_P8?: string; // secret
  FCM_SERVICE_ACCOUNT?: string; // secret
}

export function num(v: string | undefined, def: number): number {
  const n = Number(v);
  return Number.isFinite(n) && n > 0 ? n : def;
}
