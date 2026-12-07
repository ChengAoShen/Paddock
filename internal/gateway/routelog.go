package gateway

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// RouteEntry is one request the gateway routed: where it went and why
// (the Routing page's live log, CONCEPTS.md "路由与分组").
type RouteEntry struct {
	Time     time.Time `json:"time"`
	Model    string    `json:"model"`              // what the agent asked for
	Group    string    `json:"group,omitempty"`    // the routing group, when the model is one
	Provider string    `json:"provider,omitempty"` // the provider that answered
	Upstream string    `json:"upstream,omitempty"` // the model sent upstream
	Account  string    `json:"account,omitempty"`  // the account's label
	Reason   string    `json:"reason"`
	Status   int       `json:"status"`
	Latency  int       `json:"latency_ms"` // to the first byte of the answer
	Session  string    `json:"session,omitempty"`
	// Tier is the difficulty a tiered group scored the request
	// (light, standard, heavy); TierReason says why.
	Tier       string `json:"tier,omitempty"`
	TierReason string `json:"tier_reason,omitempty"`
}

// routeLog keeps the last requests, newest first.
type routeLog struct {
	mu sync.Mutex
	l  []RouteEntry
}

const routeLogMax = 100

func (r *routeLog) add(e RouteEntry) {
	r.mu.Lock()
	r.l = append([]RouteEntry{e}, r.l...)
	if len(r.l) > routeLogMax {
		r.l = r.l[:routeLogMax]
	}
	r.mu.Unlock()
}

// Routes returns the recent requests, newest first.
func (g *Gateway) Routes() []RouteEntry {
	g.routes.mu.Lock()
	defer g.routes.mu.Unlock()
	return append([]RouteEntry(nil), g.routes.l...)
}

func (g *Gateway) routesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g.Routes())
}
