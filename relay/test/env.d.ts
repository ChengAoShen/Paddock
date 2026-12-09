declare namespace Cloudflare {
  interface Env {
    ROOMS: DurableObjectNamespace<import("../src/room").Room>;
    RENDEZVOUS: DurableObjectNamespace<import("../src/rendezvous").Rendezvous>;
  }
}
