package gateway

// How a request's account is chosen (Gateway.route):
//
//  1. The model asked resolves to targets (provider, model), best first;
//     every account of every target is a slot.
//  2. Slots are dropped whose account is resting (a cooldown after a
//     refusal: until the vendor's reset for a used-up window, a short
//     ladder for rate limits and errors; pool.State.Fail) or which a
//     window that limits the slot's model has used up: the plan's (5h,
//     week) or the model family's own ("Week · Opus" keeps Opus off the
//     account, not Sonnet). Both end by the clock (pool.Now), when the
//     reset passes, without a restart or a new poll.
//  3. The rest are put in the account order set for the provider or
//     group (pool.OrderFor): smart (the window that renews soonest first),
//     order (as listed), rotate (take turns), usage (least used first),
//     pace (most left per hour to the reset first). Nearly spent accounts
//     (≥98 % of a window that limits the model) go last under each.
//     Accounts whose use no window tells (API keys) go, under smart,
//     usage and pace, by what the gateway sent them lately. Under those
//     three, a model's account with pool.LoadStep more conversations on
//     it (last half hour) than another goes after it, so conversations
//     started between two readings of the windows spread.
//  4. Stickiness: a conversation goes back to the account that answered
//     it last (its prompt cache is there), if that account is still among
//     the slots (not resting, not spent) and below 98 %. So stickiness
//     never wins over a used-up account; it wins over the order only.
//  5. Slots are tried in turn. A refusal rests the account (step 2) and
//     the next slot is tried, unless the request itself was wrong or
//     switching is off (Failover); a refusal for a model family's own
//     window rests nothing, the window does it.
//
// Each request is logged (RouteEntry) with the Paddock session, the
// account, and, where the session's account changed, the one before and
// why (Why: used up, error, the user's order) or why it stayed (sticky).
// A Claude conversation moved to another account is told in full to that
// account's Claude Code (claudebridge: a new run is sent the transcript).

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

func validStrategy(s string) bool {
	return s == "" || s == "auto" || slices.Contains(pool.Strategies, s)
}

// strategyFor is how the accounts for a model are ordered: the group's
// strategy for a group (through aliases), the provider's for one of its
// models, else smart.
func (g *Gateway) strategyFor(model string) string {
	model = g.unalias(model)
	if id, ok := strings.CutPrefix(model, "group/"); ok {
		if gr, _ := g.group(id); gr.Strategy != "" {
			return pool.NormalizeStrategy(gr.Strategy)
		}
		return pool.Smart
	}
	if pid, _, ok := strings.Cut(model, "/"); ok {
		if s := g.providerStrategy(pid); s != "" {
			return pool.NormalizeStrategy(s)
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
		return pool.NormalizeStrategy(ps)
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

// peekTurn is the turn the next turn(model) takes, without taking it.
func (g *Gateway) peekTurn(model string) uint64 {
	v, ok := g.turns.Load(model)
	if !ok {
		return 0
	}
	return v.(*atomic.Uint64).Load()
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
	tier, via                string
	at                       time.Time
}

type stickies struct {
	mu sync.Mutex
	m  map[string]stick
	// path is where they are saved (stickdisk.go), "" when not; pending
	// says a save is scheduled
	path    string
	pending bool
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
	in.agent = r.Header.Get("x-claude-code-agent-id")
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

// stickKey names the conversation: the model asked for and the session id
// (Paddock's or the agent's), else a hash of how the conversation began
// (system prompt and first message), which every later turn repeats.
func (g *Gateway) stickKey(in *inbound) string {
	if !g.cfg.StickyOn() {
		return ""
	}
	key := g.conversationKey(in)
	if key != "" && in.agent != "" {
		// Claude Code sends its session's id with its subagents'
		// requests too, which say only by x-claude-code-agent-id that
		// they are one: under the session's key a subagent's answer took
		// the lead's stick over, and the lead's next turn moved to the
		// subagent's account, its whole conversation written to that
		// cache again (magpie's stickKeyOf)
		key += "|agent:" + in.agent
	}
	return key
}

// conversationKey is stickKey without a subagent's part.
func (g *Gateway) conversationKey(in *inbound) string {
	if in.session != "" || in.paddock != "" {
		// Include both Paddock's session id and the agent's own id so two
		// conversations that loaded one agent session (a handoff) stay apart,
		// and a Paddock session keeps its sticky key even across compaction.
		return in.model + "|" + in.paddock + "|" + in.session
	}
	if len(in.hub.Messages) == 0 {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(in.hub.System.Text()))
	h.Write([]byte{0})
	first, _ := json.Marshal(stripCache(in.hub.Messages[0]))
	h.Write(first)
	scope := in.paddock
	if scope == "" && strings.HasPrefix(in.model, "group/") {
		scope = in.harness
	}
	return in.model + "|" + scope + "|h:" + hex.EncodeToString(h.Sum(nil)[:12])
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

// first moves the slot that last answered key to the front, if routing
// still offers it (it is neither resting nor used up: routing dropped
// those) and it is not nearly spent for its model. It reports whether
// the first slot is the sticky one.
func (s *stickies) first(key string, slots []slot) ([]slot, bool) {
	s.mu.Lock()
	st, ok := s.m[key]
	s.mu.Unlock()
	if !ok || pool.Now().Sub(st.at) > stickTTL {
		return slots, false
	}
	for i, c := range slots {
		if c.t.Provider.ID() != st.provider || c.t.Model != st.model || c.a.ID != st.account {
			continue
		}
		if used, _ := c.a.State.UsedFor(c.t.Model); used >= 98 && !c.a.State.OnOverflowCredits(c.t.Model, pool.Now()) {
			// (an account on its overflow credits serves on past its
			// window, as stickyHealthy has it)
			return slots, false
		}
		if i == 0 {
			return slots, true
		}
		out := make([]slot, 0, len(slots))
		out = append(out, c)
		out = append(out, slots[:i]...)
		return append(out, slots[i+1:]...), true
	}
	return slots, false
}

// get returns the live sticky entry for key if it has not expired.
func (s *stickies) get(key string) (stick, bool) {
	if key == "" {
		return stick{}, false
	}
	s.mu.Lock()
	st, ok := s.m[key]
	s.mu.Unlock()
	if !ok || pool.Now().Sub(st.at) > stickTTL {
		return stick{}, false
	}
	return st, true
}

// set remembers who answered key (and for tiered groups, which tier/via it
// landed on so subsequent turns stay pinned for prompt cache preservation).
func (s *stickies) set(key string, t Target, a *providers.Account, tier, via string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := pool.Now()
	s.m[key] = stick{provider: t.Provider.ID(), model: t.Model, account: a.ID, tier: tier, via: via, at: now}
	s.changedLocked()
	if len(s.m) > stickMax {
		for k, v := range s.m {
			if now.Sub(v.at) > stickTTL {
				delete(s.m, k)
			}
		}
	}
}

// ---- cost ----

// charge counts a served request's tokens and list-price cost on the
// account, and returns the cost (0 when the model has no price).
func (g *Gateway) charge(t Target, a *providers.Account, u translate.Usage) float64 {
	usd, _ := g.prices.Cost(t.Model, pricing.Tokens{Input: u.InputTokens, Output: u.OutputTokens,
		CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens, CacheWrite1h: u.CacheWrite1h()})
	a.State.Record(t.Model, pool.ModelUsage{
		TokensIn:   int64(u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens),
		TokensOut:  int64(u.OutputTokens),
		CacheRead:  int64(u.CacheReadInputTokens),
		CacheWrite: int64(u.CacheCreationInputTokens),
		CostUSD:    usd,
	})
	return usd
}

// ---- the session's account, and why it changed ----

// Why a request went to its account, as the routing log says it.
const (
	WhySticky = "sticky"  // the account that answered the session last
	WhyOrder  = "order"   // first in the user's account order
	WhyUsedUp = "used_up" // the session's account is used up
	WhyError  = "error"   // the session's account failed or is resting after a failure
)

// sessionAcct is the account that answered a session, and when.
type sessionAcct struct {
	Provider, Account, Label string
	At                       time.Time
}

func (s sessionAcct) key() string { return s.Provider + "/" + s.Account }

// sessionLast remembers each Paddock session's last account.
type sessionLast struct {
	mu sync.Mutex
	m  map[string]sessionAcct
}

func (l *sessionLast) get(session string) (sessionAcct, bool) {
	if session == "" {
		return sessionAcct{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.m[session]
	return a, ok
}

func (l *sessionLast) set(session string, a sessionAcct) {
	if session == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]sessionAcct{}
	}
	if len(l.m) > 4096 {
		for s, v := range l.m {
			if pool.Now().Sub(v.At) > stickTTL {
				delete(l.m, s)
			}
		}
	}
	a.At = pool.Now()
	l.m[session] = a
}

// active is the sessions whose last request was answered since, by the
// account (sessionAcct.key) that answered it, sorted.
func (l *sessionLast) active(since time.Time) map[string][]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string][]string{}
	for s, a := range l.m {
		if !a.At.Before(since) {
			out[a.key()] = append(out[a.key()], s)
		}
	}
	for _, ss := range out {
		slices.Sort(ss)
	}
	return out
}

// switchWhy is why a session's request left prev, its account before:
// prev refused this request, is resting or used up for model, or the
// account order put another first (stickiness off, lapsed, or prev
// nearly spent).
func (g *Gateway) switchWhy(prev sessionAcct, failed map[string]pool.Failure, model string) string {
	if f, ok := failed[prev.key()]; ok {
		return whyOf(f)
	}
	p := g.provider(prev.Provider)
	if p == nil {
		return WhyOrder
	}
	for _, a := range p.Accounts() {
		if a.ID != prev.Account {
			continue
		}
		if spent, _ := a.State.Spent(model); spent {
			return WhyUsedUp
		}
		if _, f := a.State.Rest(); f != pool.FailNone {
			return whyOf(f)
		}
		if used, _ := a.State.UsedFor(model); used >= 98 {
			return WhyUsedUp
		}
	}
	return WhyOrder
}

func whyOf(f pool.Failure) string {
	if f == pool.FailQuota || f == pool.FailCredit {
		return WhyUsedUp
	}
	return WhyError
}

// ---- groups ----

// group is the routing group id: a configured one, else (or with a pin
// in front) an automatic one (auto.go).
func (g *Gateway) group(id string) (config.Group, bool) {
	gr, ok := g.configured(id)
	if IsAutomatic(id) && (!ok || !replaces(gr)) {
		if a, aok := g.automaticGroup(id); aok {
			return a, true
		}
	}
	return gr, ok
}

// groupList is every group: the automatic ones first (while the pool has
// a model), then the configured ones by id.
func (g *Gateway) groupList() []config.Group {
	g.gmu.RLock()
	var rest []config.Group
	for _, gr := range g.groups {
		if !IsAutomatic(gr.ID) {
			rest = append(rest, gr)
		}
	}
	g.gmu.RUnlock()
	slices.SortFunc(rest, func(a, b config.Group) int { return strings.Compare(a.ID, b.ID) })
	var out []config.Group
	for _, id := range AutomaticGroups {
		if gr, ok := g.group(id); ok {
			out = append(out, gr)
		}
	}
	return append(out, rest...)
}

// routeAs is the model the request is routed as: the chosen tier's ref
// for a difficulty-routed group, else the model asked for.
func (in *inbound) routeAs() string {
	if in.via != "" {
		return in.via
	}
	return in.model
}
