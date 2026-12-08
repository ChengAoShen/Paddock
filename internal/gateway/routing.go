package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/pricing"
	"paddock/internal/providers"
	"paddock/internal/translate"
)

// ---- strategies ----

func validStrategy(s string) bool { return s == "" || slices.Contains(pool.Strategies, s) }

// strategyFor is how the accounts for a model are ordered: the group's
// strategy for a group (through aliases), the provider's for one of its
// models, else smart.
func (g *Gateway) strategyFor(model string) string {
	model = strings.TrimSuffix(model, "[1m]")
	for range 5 {
		a, ok := g.cfg.Aliases[model]
		if !ok {
			break
		}
		model = a
	}
	if id, ok := strings.CutPrefix(model, "group/"); ok {
		if gr, _ := g.group(id); gr.Strategy != "" {
			return gr.Strategy
		}
		return pool.Smart
	}
	if pid, _, ok := strings.Cut(model, "/"); ok {
		if s := g.providerStrategy(pid); s != "" {
			return s
		}
	}
	return pool.Smart
}

// orderFor is strategyFor, with a bare model that only one provider
// serves (Claude Code asking its own model) ordered by that provider's
// strategy.
func (g *Gateway) orderFor(model string, targets []Target) string {
	s := g.strategyFor(model)
	if strings.Contains(model, "/") || len(targets) == 0 {
		return s
	}
	if _, aliased := g.cfg.Aliases[strings.TrimSuffix(model, "[1m]")]; aliased {
		return s
	}
	pid := targets[0].Provider.ID()
	for _, t := range targets[1:] {
		if t.Provider.ID() != pid {
			return s
		}
	}
	if ps := g.providerStrategy(pid); ps != "" {
		return ps
	}
	return s
}

// providerStrategy is the strategy set for provider id's accounts.
func (g *Gateway) providerStrategy(id string) string {
	g.smu.RLock()
	defer g.smu.RUnlock()
	return g.strategy[id]
}

// turn counts requests for a model, so rotate starts one later each time.
func (g *Gateway) turn(model string) uint64 {
	v, _ := g.turns.LoadOrStore(model, new(atomic.Uint64))
	return v.(*atomic.Uint64).Add(1) - 1
}

// ---- session stickiness ----

// A conversation stays on the account that answered it last, so what the
// vendor cached of its prompt is read again rather than sent afresh to
// another account and paid for in full. Routing still decides when the
// conversation is new, and whenever that account is resting or all but
// spent (pool.OrderBy has dropped it or put it last).

// stickTTL is how long an idle conversation is remembered. Vendors keep a
// prompt cached 5 minutes to an hour; past that, moving costs nothing.
const stickTTL = time.Hour

type stick struct {
	provider, model, account string
	at                       time.Time
}

type stickies struct {
	mu sync.Mutex
	m  map[string]stick
}

func newStickies() *stickies { return &stickies{m: map[string]stick{}} }

// sessionFrom reads the conversation's id from the agent's headers.
// Paddock's own session id comes apart from it (x-paddock-session, or the
// /s/<id>/ path prefix): it names the session in the routing log, and
// stickiness stays keyed by the agent's id.
func sessionFrom(r *http.Request, in *inbound) {
	for _, h := range sessionHeaders {
		if v := r.Header.Get(h); v != "" && in.session == "" {
			in.session = v
		}
	}
	in.paddock = r.Header.Get("x-paddock-session")
	if in.paddock == "" {
		in.paddock = pathSession(r.Context())
	}
}

// logSession is the session a route entry names: Paddock's when known.
func (in *inbound) logSession() string {
	if in.paddock != "" {
		return in.paddock
	}
	return in.session
}

// agentSession is the agent's own id when the entry names Paddock's.
func (in *inbound) agentSession() string {
	if in.paddock != "" && in.session != in.paddock {
		return in.session
	}
	return ""
}

// stickKey names the conversation: the model asked for and the agent's
// session id, else a hash of how the conversation began (system prompt
// and first message), which every later turn repeats.
func (g *Gateway) stickKey(in *inbound) string {
	if !g.cfg.StickyOn() {
		return ""
	}
	if in.session != "" {
		return in.model + "|" + in.session
	}
	if len(in.hub.Messages) == 0 {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(in.hub.System.Text()))
	h.Write([]byte{0})
	first, _ := json.Marshal(stripCache(in.hub.Messages[0]))
	h.Write(first)
	return in.model + "|h:" + hex.EncodeToString(h.Sum(nil)[:12])
}

// stripCache drops cache marks, which agents move from turn to turn.
func stripCache(m translate.Message) translate.Message {
	c := make(translate.Content, len(m.Content))
	for i, b := range m.Content {
		b.CacheControl = nil
		c[i] = b
	}
	m.Content = c
	return m
}

// first moves the seat that last answered key to the front, if routing
// still offers it and it is not nearly spent.
func (s *stickies) first(key string, seats []seat) []seat {
	s.mu.Lock()
	st, ok := s.m[key]
	s.mu.Unlock()
	if !ok || time.Since(st.at) > stickTTL {
		return seats
	}
	for i, c := range seats {
		if c.t.Provider.ID() != st.provider || c.t.Model != st.model || c.a.ID != st.account {
			continue
		}
		if i == 0 {
			return seats
		}
		if used, _ := c.a.State.Used(); used >= 98 {
			return seats
		}
		out := make([]seat, 0, len(seats))
		out = append(out, c)
		out = append(out, seats[:i]...)
		return append(out, seats[i+1:]...)
	}
	return seats
}

// set remembers who answered key.
func (s *stickies) set(key string, t Target, a *providers.Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.m[key] = stick{t.Provider.ID(), t.Model, a.ID, now}
	if len(s.m) > 4096 {
		for k, v := range s.m {
			if now.Sub(v.at) > stickTTL {
				delete(s.m, k)
			}
		}
	}
}

// ---- cost ----

// charge counts a served request's tokens and list-price cost on the account.
func (g *Gateway) charge(t Target, a *providers.Account, u translate.Usage) {
	usd, _ := g.prices.Cost(t.Model, pricing.Tokens{Input: u.InputTokens, Output: u.OutputTokens,
		CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens})
	a.State.Record(t.Model, pool.ModelUsage{
		TokensIn:   int64(u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens),
		TokensOut:  int64(u.OutputTokens),
		CacheRead:  int64(u.CacheReadInputTokens),
		CacheWrite: int64(u.CacheCreationInputTokens),
		CostUSD:    usd,
	})
}

// ---- groups ----

// group is the routing group id.
func (g *Gateway) group(id string) (config.Group, bool) {
	g.gmu.RLock()
	defer g.gmu.RUnlock()
	gr, ok := g.groups[id]
	return gr, ok
}

// groupList is every group, by id.
func (g *Gateway) groupList() []config.Group {
	g.gmu.RLock()
	out := make([]config.Group, 0, len(g.groups))
	for _, gr := range g.groups {
		out = append(out, gr)
	}
	g.gmu.RUnlock()
	slices.SortFunc(out, func(a, b config.Group) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// routeAs is the model the request is routed as: the chosen tier's ref
// for a difficulty-routed group, else the model asked for.
func (in *inbound) routeAs() string {
	if in.via != "" {
		return in.via
	}
	return in.model
}
