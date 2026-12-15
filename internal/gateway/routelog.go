package gateway

import (
	"context"
	"encoding/json"
	"log/slog"

	"net/http"
	"strings"
	"sync"
	"time"

	"paddock/internal/providers"
)

// RouteEntry is one request the gateway routed: where it went and why
// (the Routing page's live log, docs/ROUTING.md).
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
	// Session is the Paddock session that asked (the agent's own
	// conversation id when the request named none); AgentSession is the
	// agent's id beside Paddock's.
	Session      string `json:"session,omitempty"`
	AgentSession string `json:"agent_session,omitempty"`
	// InputTokens and OutputTokens are what the answer used, when it said:
	// InputTokens counts every input token; CacheReadTokens and
	// CacheWriteTokens are the parts of it read from and written to the
	// prompt cache (what the account's totals count too).
	InputTokens      int `json:"input_tokens,omitempty"`
	OutputTokens     int `json:"output_tokens,omitempty"`
	CacheReadTokens  int `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
	// Own: the agent's own sign-in answered, passed through, not the
	// pool's accounts (nothing is counted against them).
	Own bool `json:"own,omitempty"`
	// Tier is the difficulty a tiered group scored the request
	// (light, standard, heavy); TierReason says why.
	Tier       string `json:"tier,omitempty"`
	TierReason string `json:"tier_reason,omitempty"`
	// TierFallback: the tier scored serves no model now, and what the
	// request went to instead (or that nothing could take it).
	TierFallback string `json:"tier_fallback,omitempty"`
	// AccountID is the account's id within the provider (Account is its
	// label); CostUSD the answer's list-price cost, when priced.
	AccountID string  `json:"account_id,omitempty"`
	CostUSD   float64 `json:"cost_usd,omitempty"`
	// Why the session's request went to this account: WhySticky (the
	// account that answered it last), WhyOrder (the user's account order),
	// or, when SwitchedFrom names the session's account before, why it
	// left it: WhyUsedUp, WhyError, or WhyOrder.
	Why          string `json:"why,omitempty"`
	SwitchedFrom string `json:"switched_from,omitempty"`
	// Notices are what the account did otherwise than the request asked
	// (a 1M context or fast mode its plan does not offer).
	Notices []string `json:"notices,omitempty"`
	// Decision says in plain words why a request through an automatic
	// group went where it went (auto.go decision).
	Decision string `json:"decision,omitempty"`
	// Canceled: the agent gave up on the request (Status 499); nobody
	// failed and no account is the worse for it.
	Canceled bool `json:"canceled,omitempty"`
	// Resting, on a request nothing served, is every account that could
	// not serve it: who, why and until when.
	Resting []Resting `json:"resting,omitempty"`
	// The words above as codes (reasons.go), for clients to say in their
	// own language: Reason's (when it is one of the gateway's own, not an
	// upstream's message), TierReason's signals, Decision, TierFallback.
	ReasonCodes      []Code        `json:"reason_codes,omitempty"`
	TierCodes        []Code        `json:"tier_codes,omitempty"`
	DecisionCode     *DecisionCode `json:"decision_code,omitempty"`
	TierFallbackCode *Code         `json:"tier_fallback_code,omitempty"`
}

// because sets the entry's Reason from codes, and the codes beside it.
func (e *RouteEntry) because(cs ...Code) {
	e.ReasonCodes = cs
	e.Reason = reasonsText(cs)
}

// routeLog keeps the last requests, newest first.
type routeLog struct {
	mu   sync.Mutex
	l    []RouteEntry
	disk *routeDisk // also written there, when open
	log  *slog.Logger
}

const routeLogMax = 100

func (r *routeLog) add(e RouteEntry) {
	if r.log != nil {
		// the decision, in the verbose log (applog)
		r.log.Debug("route", "model", e.Model, "group", e.Group, "provider", e.Provider, "upstream", e.Upstream, "account", e.Account,
			"status", e.Status, "ms", e.Latency, "session", e.Session, "why", e.Why, "from", e.SwitchedFrom, "tier", e.Tier, "reason", e.Reason)
	}
	if r.disk != nil {
		r.disk.write(e)
	}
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

// routesHandler is GET /paddock/routes: the last requests, newest first;
// with ?day= (2006-01-02) that day's from the log on disk, and with
// ?session= only that session's.
func (g *Gateway) routesHandler(w http.ResponseWriter, r *http.Request) {
	day, session := r.URL.Query().Get("day"), r.URL.Query().Get("session")
	out := g.Routes()
	if day != "" {
		var err error
		if out, err = g.RoutesOn(day, session); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	} else if session != "" {
		kept := out[:0:0]
		for _, e := range out {
			if e.Session == session {
				kept = append(kept, e)
			}
		}
		out = kept
	}
	if out == nil {
		out = []RouteEntry{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// dropModel: s's provider answered 404 for its model. When the vendor's
// model list, read again now, no longer has it, the model is left out of
// the lists and groups at once (providers.Rechecker), not when the list
// kept is next read, and the routing log has a row saying so; the
// request goes on to the next model meanwhile.
func (g *Gateway) dropModel(ctx context.Context, in *inbound, s slot) {
	rc, ok := s.t.Provider.(providers.Rechecker)
	if !ok || !rc.Recheck(ctx, s.t.Model) {
		return
	}
	g.log.Warn("model gone upstream", "target", s.t)
	group := in.tierGroup
	if group == "" {
		group, _ = strings.CutPrefix(in.model, "group/")
		if group == in.model {
			group = ""
		}
	}
	e := RouteEntry{Time: time.Now(), Model: in.model, Group: group, Provider: s.t.Provider.ID(), Upstream: s.t.Model,
		Account: s.a.Label, AccountID: s.a.ID, Status: http.StatusNotFound, Session: in.logSession(), AgentSession: in.agentSession()}
	e.because(code(ReasonModelGone, s.t.Provider.ID(), s.t.Model))
	g.routes.add(e)
}
