// Package gateway is Paddock's local model gateway. Agents point their base
// URL at it; it routes each request to a provider account, translating
// between wire formats when the agent and the upstream speak different ones,
// and moves to the next account when one runs out.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/claudebridge"
	"paddock/internal/config"
	"paddock/internal/masking"
	"paddock/internal/modelinfo"
	"paddock/internal/pool"
	"paddock/internal/poolshare"
	"paddock/internal/pricing"
	"paddock/internal/providers"
	"paddock/internal/signin"
	"paddock/internal/translate"
)

// Gateway routes model requests.
type Gateway struct {
	cfg       *config.Config
	providers []providers.Provider
	byID      map[string]providers.Provider
	gmu       sync.RWMutex // guards groups, which settings change at run time
	groups    map[string]config.Group
	strategy  map[string]string // provider id -> its accounts' strategy
	log       *slog.Logger
	prices    *pricing.Table
	mask      *masking.Masker // nil when masking is off
	smu       sync.RWMutex    // strategy: PUT /paddock/settings changes it
	pmu       sync.RWMutex    // providers, byID: POST /paddock/providers adds to them
	keyed     map[string]bool // providers from gateway.json's keys and presets: the app may edit them
	sticky    *stickies
	last      sessionLast // each Paddock session's last account
	// load is each session's account as chosen (claimed before it
	// answers): how many conversations are on an account now, for
	// spreading new ones (plan). pickMu makes the choice and the claim one.
	load        sessionLast
	pickMu      sync.Mutex
	ledger      ledger // what each session used of each account
	routes      routeLog
	disk        routeDisk         // the routing log on disk (routedisk.go)
	holds       holds             // sessions waiting for allowance (allowance.go)
	queued      queuedLog         // requests waiting for a Claude Code process
	saved       savedState        // what was saved of accounts (persist.go)
	flow        flowLog           // the Routing page's flow: requests counted by path, by minute
	undo        undoState         // the routing setup before the last import
	failover    map[string]string // provider id -> its Failover, when set
	failoverAll atomic.Value      // the gateway's Failover once changed at run time (string)
	turns       sync.Map          // model asked -> *atomic.Uint64, for rotate
	// AnthropicBase is where Claude sign-in requests are passed through
	// when no provider serves the model.
	AnthropicBase string
	warmOnce      sync.Once
	warm          *warmState
	signins       *signin.Manager
}

// New builds the gateway from config, discovering sign-ins when allowed.
func New(cfg *config.Config, log *slog.Logger) (*Gateway, []error) {
	g := &Gateway{cfg: cfg, byID: map[string]providers.Provider{}, keyed: map[string]bool{}, groups: map[string]config.Group{}, log: log,
		strategy: map[string]string{}, prices: pricing.New(cfg.Prices, cfg.CNYPerUSD), sticky: newStickies(),
		AnthropicBase: "https://api.anthropic.com"}
	g.routes.disk = &g.disk
	g.signins = &signin.Manager{Home: config.Home, Added: g.addHome}
	var errs []error
	if mc := cfg.Mask; mc != nil && mc.Enabled {
		key, err := masking.LoadKey(filepath.Join(config.Home(), "mask.key"))
		if err != nil {
			errs = append(errs, fmt.Errorf("masking key: %w (placeholders will change on restart)", err))
		}
		g.mask = masking.New(key, masking.Options{Emails: mc.Emails, Words: mc.Words})
	}
	add := func(p providers.Provider, err error) {
		if err != nil {
			errs = append(errs, err)
			return
		}
		if _, dup := g.byID[p.ID()]; dup {
			errs = append(errs, fmt.Errorf("provider %s defined twice", p.ID()))
			return
		}
		if l, ok := p.(interface{ SetLog(*slog.Logger) }); ok {
			l.SetLog(log)
		}
		if o, ok := p.(providers.OwnHomer); ok && !cfg.OwnLoginPooled(p.Kind()) {
			o.SetOwnPooled(false)
		}
		g.providers = append(slices.Clip(g.providers), p)
		g.byID[p.ID()] = p
	}
	configured := map[string]bool{}
	for _, pc := range cfg.Providers {
		switch pc.Preset {
		case "codex", "copilot", "claude", "antigravity", "gemini-cli", "grok":
			pc.Kind = pc.Preset
		}
		configured[pc.Kind] = true
		if pc.Failover != "" {
			if g.failover == nil {
				g.failover = map[string]string{}
			}
			g.failover[pc.ID] = pc.Failover
		}
		if pc.Strategy != "" {
			if !validStrategy(pc.Strategy) {
				errs = append(errs, fmt.Errorf("provider %s: unknown strategy %q", pc.ID, pc.Strategy))
			}
			g.strategy[pc.ID] = pc.Strategy
		}
		if pc.Disabled {
			continue
		}
		switch pc.Kind {
		case "codex":
			p, err := providers.NewCodexProvider(pc)
			add(p, err)
		case "copilot":
			p, err := providers.NewCopilotProvider(pc)
			add(p, err)
		case "claude":
			if pc.Mode == "" {
				pc.Mode = cfg.ClaudeMode()
			}
			p, err := providers.NewClaudeProvider(pc)
			add(p, err)
		case "antigravity":
			p, err := providers.NewAntigravityProvider(pc)
			add(p, err)
		case "gemini-cli":
			p, err := providers.NewGeminiCLIProvider(pc)
			add(p, err)
		case "grok":
			p, err := providers.NewGrokProvider(pc)
			add(p, err)
		default:
			p, err := providers.NewKeyProvider(pc)
			add(p, err)
			if err == nil {
				g.keyed[pc.ID] = true
			}
		}
	}
	if cfg.DiscoverOn() {
		if !configured["codex"] {
			homes := append([]string{providers.CodexHome()}, providers.ManagedHomes(config.Home(), "codex")...)
			if p, err := providers.NewCodexProvider(config.Provider{ID: "codex", Kind: "codex", Homes: homes}); err == nil {
				add(p, nil)
			}
		}
		if !configured["copilot"] {
			homes := providers.ManagedHomes(config.Home(), "copilot")
			if p, err := providers.NewCopilotProvider(config.Provider{ID: "copilot", Kind: "copilot", Homes: homes}); err == nil {
				add(p, nil)
			}
		}
		if !configured["claude"] {
			homes := append([]string{""}, providers.ManagedHomes(config.Home(), "claude")...)
			if p, err := providers.NewClaudeProvider(config.Provider{ID: "claude", Kind: "claude", Mode: cfg.ClaudeMode(), Homes: homes}); err == nil {
				add(p, nil)
			}
		}
		if !configured["antigravity"] {
			if p, err := providers.NewAntigravityProvider(config.Provider{ID: "antigravity", Kind: "antigravity"}); err == nil {
				add(p, nil)
			}
		}
		if !configured["gemini-cli"] {
			if p, err := providers.NewGeminiCLIProvider(config.Provider{ID: "gemini-cli", Kind: "gemini-cli"}); err == nil {
				add(p, nil)
			}
		}
		if !configured["grok"] {
			if p, err := providers.NewGrokProvider(config.Provider{ID: "grok", Kind: "grok"}); err == nil {
				add(p, nil)
			}
		}
	}
	for id, s := range cfg.Strategies {
		if !validStrategy(s) {
			errs = append(errs, fmt.Errorf("strategies: %s: unknown strategy %q", id, s))
			continue
		}
		if g.strategy[id] == "" {
			g.strategy[id] = s
		}
	}
	for _, gr := range cfg.Groups {
		if gr.Strategy != "" && !validStrategy(gr.Strategy) {
			errs = append(errs, fmt.Errorf("group %s: unknown strategy %q", gr.ID, gr.Strategy))
		}
		if t := gr.Tiers; t != nil && tierDefault(t) == "" && len(gr.Models) == 0 {
			errs = append(errs, fmt.Errorf("group %s: tiers name no model", gr.ID))
		}
		g.groups[gr.ID] = gr
	}
	return g, errs
}

// Providers lists the gateway's providers.
func (g *Gateway) Providers() []providers.Provider { return g.provs() }

// provs is the providers now; one added later makes a new slice.
func (g *Gateway) provs() []providers.Provider {
	g.pmu.RLock()
	defer g.pmu.RUnlock()
	return g.providers
}

// provider is the provider with id, or nil.
func (g *Gateway) provider(id string) providers.Provider {
	g.pmu.RLock()
	defer g.pmu.RUnlock()
	return g.byID[id]
}

// Handler serves the gateway's routes.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, p := range []string{"/v1/messages", "/messages"} {
		mux.HandleFunc("POST "+p, g.serve(providers.Anthropic))
	}
	for _, p := range []string{"/v1/responses", "/responses"} {
		mux.HandleFunc("POST "+p, g.serve(providers.Responses))
		mux.HandleFunc("GET "+p, noWebSocket)
	}
	for _, p := range []string{"/v1/chat/completions", "/chat/completions"} {
		mux.HandleFunc("POST "+p, g.serve(providers.Chat))
	}
	mux.HandleFunc("POST /v1beta/models/{rest...}", g.gemini)
	mux.HandleFunc("GET /v1beta/models", g.listGeminiModels)
	mux.HandleFunc("POST /v1/messages/count_tokens", g.countTokens)
	mux.HandleFunc("GET /v1/models", g.listModels)
	mux.HandleFunc("GET /models", g.listModels)
	mux.HandleFunc("GET /paddock/status", g.status)
	mux.HandleFunc("GET /paddock/routes", g.routesHandler)
	mux.HandleFunc("GET /paddock/flow", g.flowHandler)
	mux.HandleFunc("GET /paddock/holds", g.holdsHandler)
	mux.HandleFunc("GET /paddock/holds/{session}", g.holdsHandler)
	mux.HandleFunc("POST /paddock/sessions/{session}/drop", g.dropSession)
	mux.HandleFunc("POST /paddock/route/try", g.tryRoute)
	mux.HandleFunc("PUT /paddock/groups/{id}", g.putGroup)
	mux.HandleFunc("DELETE /paddock/groups/{id}", g.deleteGroup)
	mux.HandleFunc("GET /paddock/routing/export", g.exportRouting)
	mux.HandleFunc("POST /paddock/routing/import", g.importRouting)
	mux.HandleFunc("POST /paddock/routing/undo", g.undoImport)
	mux.HandleFunc("GET /paddock/usage/sessions", g.usageHandler)
	mux.HandleFunc("PUT /paddock/settings", g.putSettings)
	mux.HandleFunc("POST /paddock/accounts/rescan", g.rescanAccounts)
	mux.HandleFunc("POST /paddock/accounts/import", g.importAccount)
	mux.HandleFunc("GET /paddock/presets", g.listPresets)
	mux.HandleFunc("POST /paddock/providers", g.addProvider)
	mux.HandleFunc("PUT /paddock/providers/{id}", g.setProviderKey)
	mux.HandleFunc("DELETE /paddock/providers/{id}", g.removeProvider)
	mux.HandleFunc("DELETE /paddock/accounts/{provider}/{account}", g.removeAccount)
	mux.HandleFunc("PUT /paddock/accounts/own", g.putOwnLogin)
	g.signins.Routes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	// Codex's web search (search.go)
	mux.HandleFunc("POST /v1/alpha/search", g.alphaSearch)
	mux.HandleFunc("POST /alpha/search", g.alphaSearch)
	return withOnly(withSession(mux))
}

// Target is one provider and model to try.
type Target struct {
	Provider providers.Provider
	Model    string
	// fallback: reached through a group's Fallback, tried after the members.
	fallback bool
}

func (t Target) String() string { return t.Provider.ID() + "/" + t.Model }

// Resolve turns the model an agent asked for into targets, best first.
func (g *Gateway) Resolve(ctx context.Context, model string) []Target {
	out := g.resolve(ctx, model, 0)
	if kind := onlyKind(ctx); kind != "" {
		kept := out[:0:0]
		for _, t := range out {
			if t.Provider.Kind() == kind {
				kept = append(kept, t)
			}
		}
		out = kept
	}
	return out
}

type onlyKey struct{}

// onlyKind is the kind of subscription a request is held to: it came in
// under /only/<kind>/ (an agent on its own vendor's accounts, switching
// between them).
func onlyKind(ctx context.Context) string {
	k, _ := ctx.Value(onlyKey{}).(string)
	return k
}

// withOnly serves /only/<kind>/<path> as <path>, held to that kind.
func withOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/only/"); ok {
			kind, path, _ := strings.Cut(rest, "/")
			if kind != "" {
				r2 := r.Clone(context.WithValue(r.Context(), onlyKey{}, kind))
				r2.URL.Path = "/" + path
				r2.URL.RawPath = ""
				next.ServeHTTP(w, r2)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type sessionKey struct{}

// pathSession is the Paddock session a request named by its path.
func pathSession(ctx context.Context) string {
	s, _ := ctx.Value(sessionKey{}).(string)
	return s
}

// withSession serves /s/<session>/<path> as <path>, the request made by
// Paddock session <session>: how an agent that cannot add a header (Codex,
// whose only setting is its base URL) says whose request it is.
func withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/s/"); ok {
			id, path, _ := strings.Cut(rest, "/")
			if id != "" {
				r2 := r.Clone(context.WithValue(r.Context(), sessionKey{}, id))
				r2.URL.Path = "/" + path
				r2.URL.RawPath = ""
				next.ServeHTTP(w, r2)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (g *Gateway) resolve(ctx context.Context, model string, depth int) []Target {
	if depth > 4 {
		return nil
	}
	model = strings.TrimSuffix(model, "[1m]")
	if a, ok := g.cfg.Aliases[model]; ok {
		return g.resolve(ctx, a, depth+1)
	}
	if id, ok := strings.CutPrefix(model, "group/"); ok {
		gr, _ := g.group(id)
		var out []Target
		for _, ref := range gr.Models {
			out = append(out, g.resolve(ctx, ref, depth+1)...)
		}
		if len(gr.Models) == 0 && gr.Tiers != nil {
			out = g.resolve(ctx, tierDefault(gr.Tiers), depth+1)
		}
		if gr.Fallback != "" && gr.Fallback != model {
			for _, t := range g.resolve(ctx, gr.Fallback, depth+1) {
				t.fallback = true
				out = append(out, t)
			}
		}
		return out
	}
	if pid, m, ok := strings.Cut(model, "/"); ok {
		if p := g.provider(pid); p != nil {
			if rc, ok := p.(providers.Rechecker); ok && rc.Gone(m) {
				return nil // the vendor no longer has it (dropModel)
			}
			return []Target{{Provider: p, Model: m}}
		}
	}
	// A bare model: every provider that lists it, in config order.
	var out []Target
	for _, p := range g.provs() {
		for _, m := range p.Models(ctx) {
			if m == model {
				out = append(out, Target{Provider: p, Model: m})
				break
			}
		}
	}
	return out
}

// ---- the request path ----

type inbound struct {
	format  providers.Format
	raw     []byte
	hub     translate.MsgRequest
	model   string
	stream  bool
	session string
	// paddock is Paddock's own session id (x-paddock-session, or the
	// /s/<id>/ path prefix for agents that send no header), what the
	// app knows a session by; session is the agent's own conversation id.
	paddock string
	stick   string          // session stickiness key, "" when off
	used    translate.Usage // what the answer used, once served
	// via is what the request is routed as when it differs from model: a
	// difficulty-routed group's chosen tier ref.
	via                      string
	tier, tierWhy, tierGroup string
	tierCodes                []Code // tierWhy as codes
	// tierFallback says the scored tier served nothing and what the
	// request went to instead (pickTier), tierFallbackCode as a code.
	tierFallback     string
	tierFallbackCode *Code
	retiered         bool // sent on to another tier after its own refused it (retier)
	// geminiArray: a Gemini stream asked without alt=sse, answered as a
	// JSON array of one response.
	geminiArray bool
	// What the agent asked beyond the model, in one notion for every
	// vendor (providers.Request): the 1M context, fast serving, effort.
	long          bool
	speed, effort string
	// notes are what the account that answered did otherwise than asked.
	notes []string
	cost  float64 // the answer's list-price cost, in USD, when priced
	// waited is how long the request queued for a Claude Code process.
	waited time.Duration
}

// intentFrom reads what the agent asked beyond the model, whichever
// vendor's words it used: the 1M context as a model id ending in [1m] or
// Anthropic's context-1m beta; fast serving as Anthropic's "speed":"fast"
// or OpenAI's service_tier "fast" (Codex) or "priority"; effort as
// Anthropic's output_config.effort, the Responses reasoning.effort or
// Chat's reasoning_effort.
func intentFrom(r *http.Request, in *inbound) {
	in.long = strings.HasSuffix(in.model, "[1m]") || strings.Contains(r.Header.Get("anthropic-beta"), "context-1m")
	var b struct {
		Speed       string `json:"speed"`
		ServiceTier string `json:"service_tier"`
		Output      struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
		Reasoning *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	if in.format == providers.Gemini || json.Unmarshal(in.raw, &b) != nil {
		return
	}
	switch {
	case b.Speed == "fast", b.ServiceTier == "fast", b.ServiceTier == "priority":
		in.speed = providers.SpeedFast
	}
	switch {
	case b.Output.Effort != "":
		in.effort = b.Output.Effort
	case b.Reasoning != nil && b.Reasoning.Effort != "":
		in.effort = b.Reasoning.Effort
	default:
		in.effort = b.ReasoningEffort
	}
}

// sessionHeaders name a conversation, in the order they are trusted.
var sessionHeaders = []string{"x-claude-code-session-id", "session_id", "session-id", "x-session-id", "x-session-affinity", "x-conversation-id"}

func (g *Gateway) parse(f providers.Format, r *http.Request, raw []byte) (*inbound, error) {
	in := &inbound{format: f, raw: raw}
	var err error
	switch f {
	case providers.Anthropic:
		err = json.Unmarshal(raw, &in.hub)
	case providers.Chat:
		var c translate.ChatRequest
		if err = json.Unmarshal(raw, &c); err == nil {
			in.hub, err = translate.ChatToMessages(c)
		}
	case providers.Responses:
		var rr translate.RespRequest
		if err = json.Unmarshal(raw, &rr); err == nil {
			in.hub, err = translate.ResponsesToMessages(rr)
			in.session = rr.PromptCacheKey
		}
	}
	if err != nil {
		return nil, err
	}
	in.model, in.stream = in.hub.Model, in.hub.Stream
	sessionFrom(r, in)
	intentFrom(r, in)
	return in, nil
}

func (g *Gateway) serve(f providers.Format) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := readBody(r)
		if err != nil {
			writeError(w, f, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
		in, err := g.parse(f, r, raw)
		if err != nil {
			writeError(w, f, http.StatusBadRequest, "invalid_request_error", "cannot parse request: "+err.Error())
			return
		}
		g.dispatch(w, r, in)
	}
}

// dispatch routes a parsed request, passing Claude sign-ins through when
// no provider serves the model.
func (g *Gateway) dispatch(w http.ResponseWriter, r *http.Request, in *inbound) {
	g.pickTier(r.Context(), in)
	targets := g.Resolve(r.Context(), in.routeAs())
	if len(targets) == 0 {
		if in.format == providers.Anthropic && hasAnthropicCredential(r) {
			start := time.Now()
			status, u := g.passthrough(w, r, in.raw)
			e := RouteEntry{Time: start, Model: in.model, Provider: "anthropic", Upstream: in.model, Account: OwnSignIn, Own: true,
				Session: in.logSession(), AgentSession: in.agentSession(), Reason: "the agent's own Claude sign-in, passed through",
				Status: status, InputTokens: u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens, OutputTokens: u.OutputTokens,
				Latency: int(time.Since(start).Milliseconds())}
			g.routes.add(e)
			g.flow.add(e, nil)
			return
		}
		// nothing serves it: a row like any other request's
		e := RouteEntry{Time: time.Now(), Model: in.model, Session: in.logSession(), AgentSession: in.agentSession(),
			Group: in.tierGroup, Tier: in.tier, TierReason: in.tierWhy, TierFallback: in.tierFallback,
			TierCodes: in.tierCodes, TierFallbackCode: in.tierFallbackCode, Status: http.StatusNotFound}
		e.because(code(ReasonNoProvider, in.routeAs()))
		if e.Group == "" && strings.HasPrefix(in.model, "group/") {
			e.Group = strings.TrimPrefix(in.model, "group/")
		}
		g.routes.add(e)
		g.flow.add(e, nil)
		writeError(w, in.format, http.StatusNotFound, "not_found_error", fmt.Sprintf("no provider serves model %q", in.model))
		return
	}
	in.stick = g.stickKey(in)
	g.route(w, r, in, targets)
}

// attemptErr is a failed attempt the next account or target may fix.
type attemptErr struct {
	status int
	msg    string
	retry  time.Time
	kind   pool.Failure // why the account refused (FailClient: the request)
	// busy: the machine runs as many Claude Code processes as it may (no
	// account's fault); canceled: the agent went away (nobody's fault).
	busy, canceled bool
}

// seat is one account of one target: the unit routing orders.
type seat struct {
	t    Target
	a    *providers.Account
	ti   int // index of t among the targets
	load int // the other conversations on the account now (plan)
}

func (s seat) PoolState() *pool.State { return &s.a.State }

// Load and Group are pool.Loaded: new conversations spread over a model's
// accounts by how many are on each now.
func (s seat) Load() int  { return s.load }
func (s seat) Group() int { return s.ti }

// built is a target's upstream body, built once however many of its
// accounts are tried.
type built struct {
	f    providers.Format
	body []byte
	err  error
}

// routePlan is the order a request's seats are tried in (route; the
// dry run, tryRoute, makes the same).
type routePlan struct {
	ordered []seat
	ranked  bool  // an automatic group's ranking: strongest model first
	rank    []int // each target's rank (rankOf)
	stuck   bool  // the first seat is the session's sticky one
	soonest time.Time
}

// plan orders targets' seats for in (steps 1–4 above); turn is rotate's.
func (g *Gateway) plan(in *inbound, targets []Target, turn uint64) routePlan {
	var p routePlan
	var seats []seat
	later := func(t time.Time) {
		if !t.IsZero() && (p.soonest.IsZero() || t.Before(p.soonest)) {
			p.soonest = t
		}
	}
	on := g.load.active(pool.Now().Add(-activeFor))
	for i, t := range targets {
		for _, a := range t.Provider.Accounts() {
			later(a.State.RestUntil())
			if spent, until := a.State.Spent(t.Model); spent {
				later(until) // a window that limits this model is used up
				continue
			}
			ss := on[sessionAcct{Provider: t.Provider.ID(), Account: a.ID}.key()]
			n := len(ss)
			if slices.Contains(ss, in.logSession()) {
				n--
			}
			seats = append(seats, seat{t: t, a: a, ti: i, load: n})
		}
	}
	p.ordered = pool.OrderFor(g.orderFor(in.routeAs(), targets), seats, pool.Now(), turn, targets[0].Model)
	p.ranked = g.ranked(in.routeAs())
	p.rank = rankOf(targets)
	if p.ranked {
		p.ordered = rankSeats(p.ordered, p.rank)
	}
	p.ordered = fallbackLast(p.ordered, targets)
	if in.stick != "" {
		was := p.ordered
		p.ordered, p.stuck = g.sticky.first(in.stick, p.ordered)
		// An automatic group's ranking wins over stickiness: a session
		// is not kept on a weaker model than the strongest available.
		if p.stuck && p.ranked && len(was) > 0 && p.rank[p.ordered[0].ti] != p.rank[was[0].ti] {
			p.ordered, p.stuck = was, false
		}
	}
	return p
}

func (g *Gateway) route(w http.ResponseWriter, r *http.Request, in *inbound, targets []Target) {
	// The plan and the claim of its first account are one step, so that
	// conversations starting together count each other (D4: twenty at
	// once all went to one account).
	g.pickMu.Lock()
	p := g.plan(in, targets, g.turn(in.routeAs()))
	if len(p.ordered) > 0 {
		s := p.ordered[0]
		g.load.set(in.logSession(), sessionAcct{Provider: s.t.Provider.ID(), Account: s.a.ID})
	}
	g.pickMu.Unlock()
	ordered, ranked, stuck, soonest := p.ordered, p.ranked, p.stuck, p.soonest
	prev, hadPrev := g.last.get(in.logSession())
	failed := map[string]pool.Failure{} // accounts that refused this request, by sessionAcct.key
	bodies := map[int]built{}
	lacking := map[int]bool{} // targets whose provider lacks the model
	var last *attemptErr
	var lastSeat seat // the account that gave last
	start := time.Now()
	entry := RouteEntry{Time: start, Model: canonicalModel(in.model, targets), Session: in.logSession(), AgentSession: in.agentSession(), Tier: in.tier, TierReason: in.tierWhy, TierFallback: in.tierFallback,
		TierCodes: in.tierCodes, TierFallbackCode: in.tierFallbackCode}
	if strings.HasPrefix(in.model, "group/") {
		entry.Group = strings.TrimPrefix(in.model, "group/")
	}
	if in.tierGroup != "" {
		entry.Group = in.tierGroup
	}
	tried := 0
	var refused []flowRefusal
	retiered := false // the request went on to another tier: that route logs it
	defer func() {
		if retiered {
			return
		}
		entry.Latency = int(time.Since(start).Milliseconds())
		g.routes.add(entry)
		g.flow.add(entry, refused)
	}()
	for i, s := range ordered {
		if lacking[s.ti] {
			continue
		}
		b, ok := bodies[s.ti]
		if !ok {
			b.f = pickFormat(s.t.Provider.Formats(s.t.Model), in.format)
			b.body, b.err = g.upstreamBody(in, s.t, b.f)
			if b.err == nil && g.mask != nil {
				if mb, _, err := g.mask.MaskJSON(b.body); err == nil {
					b.body = mb
				}
			}
			bodies[s.ti] = b
		}
		if b.err != nil {
			last = &attemptErr{status: 400, msg: b.err.Error()}
			lacking[s.ti] = true
			continue
		}
		tried++
		done, aerr := g.attempt(w, r, in, s.t, s.a, b.f, b.body)
		if aerr != nil && aerr.busy {
			// The bridge waited in line as long as the agent did and the line
			// never moved (claudebridge room: stuck). No account's fault, and
			// every account of the provider shares the same processes: the
			// agent is told to try again by itself, as for an overloaded API.
			entry.Provider, entry.Upstream, entry.Account, entry.AccountID = s.t.Provider.ID(), s.t.Model, s.a.Label, s.a.ID
			entry.Status, entry.Reason = http.StatusServiceUnavailable, aerr.msg
			w.Header().Set("Retry-After", "30")
			w.Header().Set("X-Should-Retry", "true")
			writeError(w, in.format, http.StatusServiceUnavailable, "overloaded_error", "every Claude Code process on the Hub is busy; try again shortly")
			return
		}
		if aerr != nil && aerr.canceled {
			// The agent went away: nobody failed (no rest, no refusal).
			entry.Provider, entry.Upstream, entry.Account, entry.AccountID = s.t.Provider.ID(), s.t.Model, s.a.Label, s.a.ID
			entry.Status, entry.Reason, entry.Canceled = StatusCanceled, "cancelled by the agent", true
			return
		}
		if done {
			entry.Provider, entry.Upstream, entry.Account, entry.AccountID, entry.Status = s.t.Provider.ID(), s.t.Model, s.a.Label, s.a.ID, http.StatusOK
			entry.InputTokens = in.used.InputTokens + in.used.CacheReadInputTokens + in.used.CacheCreationInputTokens
			entry.OutputTokens = in.used.OutputTokens
			entry.CostUSD = in.cost
			entry.Notices = in.notes
			if aerr != nil {
				entry.Status = aerr.status
			}
			var why []Code
			switch {
			case tried > 1:
				why = append(why, code(ReasonFailover, fmt.Sprint(tried-1)))
			case i == 0 && stuck:
				why = append(why, code(ReasonSticky))
			case i == 0:
				why = append(why, code(ReasonFirstBy, g.orderFor(in.routeAs(), targets)))
			default:
				why = append(why, code(ReasonOthersResting))
			}
			if in.waited > 0 {
				why = append(why, code(ReasonWaited, in.waited.Round(time.Second).String()))
			}
			entry.because(why...)
			cur := sessionAcct{Provider: s.t.Provider.ID(), Account: s.a.ID, Label: s.a.Label}
			switch {
			case hadPrev && prev.key() != cur.key():
				entry.SwitchedFrom = prev.Label
				entry.Why = g.switchWhy(prev, failed, s.t.Model)
			case i == 0 && stuck:
				entry.Why = WhySticky
			default:
				entry.Why = WhyOrder
			}
			if id := entry.Group; IsAutomatic(id) {
				entry.Decision, entry.DecisionCode = g.decide(in, targets, s, i, tried, stuck, ranked)
			}
			g.last.set(in.logSession(), cur)
			g.load.set(in.logSession(), cur)
			g.holds.clear(in.logSession())
			return
		}
		if aerr != nil {
			last, lastSeat = aerr, s
			failed[sessionAcct{Provider: s.t.Provider.ID(), Account: s.a.ID}.key()] = aerr.kind
			refused = append(refused, flowRefusal{Provider: s.t.Provider.ID(), Upstream: s.t.Model, AccountID: s.a.ID, Account: s.a.Label,
				Status: aerr.status, Reason: refusalWhy(aerr)})
			if aerr.status == http.StatusBadRequest || aerr.status == http.StatusUnprocessableEntity {
				// The request itself is wrong; no account will take it.
				entry.Provider, entry.Account, entry.Status, entry.Reason = s.t.Provider.ID(), s.a.Label, aerr.status, aerr.msg
				writeError(w, in.format, aerr.status, "invalid_request_error", aerr.msg)
				return
			}
			if aerr.status == http.StatusNotFound {
				lacking[s.ti] = true // this provider lacks the model; next target
				g.dropModel(r.Context(), in, s)
			} else if !g.mayFailover(s.t.Provider.ID(), aerr) {
				// switching is off (or only for quota): the error is the agent's
				entry.Provider, entry.Account, entry.Status = s.t.Provider.ID(), s.a.Label, aerr.status
				entry.Reason = "no failover (" + g.failoverFor(s.t.Provider.ID()) + "): " + aerr.msg
				writeError(w, in.format, aerr.status, errType(aerr.status), aerr.msg)
				return
			}
		}
	}
	// Nothing served it. A tiered request whose tier's every account
	// refused it (each now resting) goes on to a tier with room, once,
	// rather than wait for its own tier's allowance.
	if ts := g.retier(r.Context(), in); len(ts) > 0 {
		retiered = true
		g.route(w, r, in, ts)
		return
	}
	// The entry names where it was meant to go: the
	// last account that refused it, else the first the model resolves to.
	resting, freeAt := g.restingFor(targets)
	entry.Resting = resting
	if last != nil {
		entry.Provider, entry.Upstream, entry.Account, entry.AccountID = lastSeat.t.Provider.ID(), lastSeat.t.Model, lastSeat.a.Label, lastSeat.a.ID
	} else {
		// none was tried: the first account the model has, resting
		entry.Provider, entry.Upstream = targets[0].Provider.ID(), targets[0].Model
		if len(resting) > 0 {
			r := resting[0]
			entry.Provider, entry.Upstream, entry.Account, entry.AccountID = r.Provider, r.Model, r.Account, r.AccountID
		}
	}
	if freeAt.IsZero() {
		freeAt = soonest
	}
	outOf := last == nil || last.status == http.StatusTooManyRequests || last.status == http.StatusPaymentRequired ||
		last.kind == pool.FailQuota || last.kind == pool.FailCredit || last.kind == pool.FailRate
	if outOf && !freeAt.IsZero() && time.Until(freeAt) > farWait {
		// Out of allowance for longer than an agent should wait: the turn
		// ends now, and the session waits for allowance (allowance.go).
		msg := allowanceMessage(entry.Model, freeAt, resting)
		entry.Status, entry.Reason = http.StatusTooManyRequests, msg
		g.holds.set(Hold{Session: in.logSession(), Model: entry.Model, At: pool.Now(), Until: freeAt, Message: msg, Resting: resting})
		writeAllowance(w, in.format, msg, freeAt)
		return
	}
	if last == nil && ownLoginOut(targets) {
		// No account at all, but this machine's own login for it is kept
		// out of the pool: retrying will not help, adding it will.
		msg := "no account in the pool serves this model. " + OwnLoginOut
		entry.Status, entry.Reason = http.StatusServiceUnavailable, OwnLoginOut
		w.Header().Set("X-Should-Retry", "false")
		writeError(w, in.format, http.StatusServiceUnavailable, "api_error", msg)
		return
	}
	if last == nil {
		msg := "every account for this model is resting"
		if t := restingText(resting); t != "" {
			msg += " (" + t + ")"
		}
		if !freeAt.IsZero() {
			msg += fmt.Sprintf("; the first is free again at %s", clock(freeAt))
			w.Header().Set("Retry-After", fmt.Sprint(int(time.Until(freeAt).Seconds())+1))
		}
		entry.Status, entry.Reason = http.StatusTooManyRequests, msg
		writeError(w, in.format, http.StatusTooManyRequests, "rate_limit_error", msg)
		return
	}
	status := last.status
	if status < 400 {
		status = http.StatusBadGateway
	}
	entry.Status, entry.Reason = status, last.msg
	writeError(w, in.format, status, errType(status), last.msg)
}

// caller is what the Claude bridge is told of a request: its session, for
// claudebridge.Bridge.Drop, and how to list it as queued (Status.Queued)
// while it waits in line for a Claude Code process, as long as the agent
// waits.
func (g *Gateway) caller(in *inbound, t Target) claudebridge.Caller {
	return claudebridge.Caller{Session: in.logSession(), Queued: func() func() {
		since := time.Now()
		key := g.queued.add(in.logSession(), t.Provider.ID(), t.Model, since)
		g.log.Info("queued for a Claude Code process", "session", in.logSession(), "target", t)
		return func() {
			g.queued.remove(key)
			in.waited += time.Since(since)
		}
	}}
}

// canonicalModel is the one spelling the logs use for a model asked for:
// provider/model. A bare model that one provider alone serves (Claude
// Code asking its own claude-opus-5-5 of the claude provider) is that
// provider's; a group, an alias or a model several providers serve stays
// as asked. A 1M suffix is kept.
func canonicalModel(model string, targets []Target) string {
	if strings.Contains(model, "/") || len(targets) == 0 {
		return model
	}
	bare := strings.TrimSuffix(model, "[1m]")
	pid := targets[0].Provider.ID()
	for _, t := range targets {
		if t.Provider.ID() != pid || t.Model != bare || t.fallback {
			return model
		}
	}
	return pid + "/" + model
}

func pickFormat(fs []providers.Format, want providers.Format) providers.Format {
	for _, f := range fs {
		if f == want {
			return f
		}
	}
	return fs[0]
}

// upstreamBody builds the body for the upstream format: the agent's own body
// when formats match (with the model swapped), else a translation of the hub.
func (g *Gateway) upstreamBody(in *inbound, t Target, f providers.Format) ([]byte, error) {
	if f == providers.Gemini {
		// a Gemini agent's own request goes as it came (its thought
		// signatures and all); others are translated
		if in.format == providers.Gemini {
			return in.raw, nil
		}
		hub := in.hub
		hub.Model = t.Model
		return json.Marshal(translate.MessagesToGemini(hub))
	}
	if f == in.format {
		var m map[string]any
		if err := json.Unmarshal(in.raw, &m); err != nil {
			return nil, err
		}
		m["model"] = t.Model
		m["stream"] = true
		if f == providers.Chat {
			m["stream_options"] = map[string]any{"include_usage": true}
		}
		return json.Marshal(m)
	}
	hub := in.hub
	hub.Model = t.Model
	switch f {
	case providers.Anthropic:
		hub.Stream = true
		return json.Marshal(hub)
	case providers.Chat:
		return json.Marshal(translate.MessagesToChat(hub))
	default:
		rr := translate.MessagesToResponses(hub)
		if in.session != "" {
			rr.PromptCacheKey = in.session
		}
		return json.Marshal(rr)
	}
}

// attempt sends one request to one account. done means a response reached
// the agent (success or an error after content began); otherwise aerr says
// why the next account should be tried.
func (g *Gateway) attempt(w http.ResponseWriter, r *http.Request, in *inbound, t Target, a *providers.Account,
	f providers.Format, body []byte) (done bool, aerr *attemptErr) {
	notes := &providers.Notes{}
	ctx := claudebridge.WithCaller(providers.WithNotes(r.Context(), notes), g.caller(in, t))
	preq := providers.Request{Model: t.Model, Format: f, Body: body, Inbound: r, Session: in.session,
		UserTurn: userTurn(in.hub), Images: hasImages(in.hub), Long: in.long, Speed: in.speed, Effort: in.effort}

	var resp *http.Response
	for try := 0; try < 2; try++ {
		req, err := t.Provider.Build(ctx, a, preq)
		if err != nil && ctx.Err() != nil {
			return false, canceled()
		}
		if err != nil {
			a.State.Fail(pool.FailAuth, time.Time{})
			g.log.Warn("build failed", "target", t, "account", a.Label, "err", err)
			return false, &attemptErr{status: 502, msg: err.Error(), kind: pool.FailAuth}
		}
		resp, err = providers.ClientOf(t.Provider).Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return false, canceled()
			}
			a.State.Fail(pool.FailServer, time.Time{})
			g.log.Warn("upstream unreachable", "target", t, "account", a.Label, "err", err)
			return false, &attemptErr{status: 502, msg: err.Error(), kind: pool.FailServer}
		}
		if resp.StatusCode == http.StatusUnauthorized && try == 0 {
			resp.Body.Close()
			if a.Auth.Refresh(ctx) == nil {
				continue
			}
			a.State.Fail(pool.FailAuth, time.Time{})
			return false, &attemptErr{status: 401, msg: "sign-in for " + a.Label + " was refused", kind: pool.FailAuth}
		}
		break
	}
	defer resp.Body.Close()
	t.Provider.Observe(a, resp)

	if resp.StatusCode != http.StatusOK {
		eb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		msg := fmt.Sprintf("%s (%s): %s", t, a.Label, strings.TrimSpace(string(eb)))
		if ctx.Err() != nil {
			return false, canceled() // what failed is the agent's going away
		}
		if resp.StatusCode == http.StatusServiceUnavailable && claudebridge.IsBusy(eb) {
			return false, &attemptErr{status: resp.StatusCode, msg: msg, busy: true}
		}
		kind, reset := pool.Classify(resp.StatusCode, resp.Header, eb)
		if kind == pool.FailClient {
			g.log.Info("upstream refused request", "target", t, "status", resp.StatusCode, "body", truncate(eb, 300))
			return false, &attemptErr{status: resp.StatusCode, msg: msg, kind: kind}
		}
		if kind == pool.FailQuota && a.State.SpentOnly(t.Model) {
			// only this model's family's window is spent ("Week · Opus"):
			// the window itself keeps this model off the account, which
			// still serves the others
			g.log.Warn("model window spent", "target", t, "account", a.Label)
			return false, &attemptErr{status: resp.StatusCode, msg: msg, retry: reset, kind: kind}
		}
		d := a.State.Fail(kind, reset)
		g.log.Warn("account resting", "target", t, "account", a.Label, "why", kind, "for", d.Round(time.Second))
		return false, &attemptErr{status: resp.StatusCode, msg: msg, retry: reset, kind: kind}
	}

	var usage translate.Usage
	var err error
	committed := false
	if in.stream && f == in.format && g.mask == nil && f != providers.Gemini {
		committed, usage, err = relay(w, resp.Body, string(f))
	} else {
		committed, usage, err = g.translateStream(w, resp.Body, in, t, f)
	}
	if err != nil && !committed && ctx.Err() != nil {
		return false, canceled()
	}
	if err != nil && !committed {
		kind, reset := pool.Classify(429, nil, []byte(err.Error()))
		if kind == pool.FailClient {
			kind = pool.FailServer
		}
		a.State.Fail(kind, reset)
		g.log.Warn("stream failed before content", "target", t, "account", a.Label, "err", err)
		return false, &attemptErr{status: 502, msg: err.Error(), kind: kind}
	}
	a.State.Succeed()
	in.used = usage
	in.notes = notes.List()
	in.cost = g.charge(t, a, usage)
	g.ledger.add(ledgerRow{at: pool.Now(), session: in.logSession(), provider: t.Provider.ID(), account: a.ID, label: a.Label,
		tokensIn: int64(usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens), tokensOut: int64(usage.OutputTokens), cost: in.cost})
	if in.stick != "" {
		g.sticky.set(in.stick, t, a)
	}
	g.log.Info("served", "target", t, "account", a.Label, "in", usage.InputTokens, "cached", usage.CacheReadInputTokens, "out", usage.OutputTokens)
	return true, nil
}

// relay copies an upstream stream in the agent's own format, holding the
// first events until content begins so an early failure can still move on.
func relay(w http.ResponseWriter, body io.Reader, format string) (committed bool, usage translate.Usage, err error) {
	rd := translate.NewSSEReader(body)
	var sse *translate.SSEWriter
	var held []translate.SSEEvent
	write := func(ev translate.SSEEvent) error {
		if sse == nil {
			sse = translate.NewSSEWriter(w)
			w.WriteHeader(http.StatusOK)
		}
		return sse.Write(ev.Event, ev.Data)
	}
	for {
		ev, rerr := rd.Next()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return committed, usage, rerr
		}
		if u, ok := translate.PeekUsage(format, ev.Data); ok {
			mergeUsage(&usage, u)
		}
		if !committed {
			if msg, isErr := translate.IsStreamError(format, ev.Event, ev.Data); isErr {
				return false, usage, fmt.Errorf("%s", msg)
			}
			if translate.IsPreamble(format, ev.Event, ev.Data) {
				held = append(held, ev)
				continue
			}
			committed = true
			for _, h := range held {
				if err := write(h); err != nil {
					return true, usage, nil
				}
			}
			held = nil
		}
		if err := write(ev); err != nil {
			return true, usage, nil // the agent went away
		}
	}
	if !committed {
		if len(held) == 0 {
			return false, usage, fmt.Errorf("upstream closed the stream without a reply")
		}
		for _, h := range held {
			_ = write(h)
		}
	}
	return true, usage, nil
}

func mergeUsage(dst *translate.Usage, src translate.Usage) {
	if src.InputTokens > 0 {
		dst.InputTokens = src.InputTokens
	}
	if src.OutputTokens > 0 {
		dst.OutputTokens = src.OutputTokens
	}
	if src.CacheReadInputTokens > 0 {
		dst.CacheReadInputTokens = src.CacheReadInputTokens
	}
	if src.CacheCreationInputTokens > 0 {
		dst.CacheCreationInputTokens = src.CacheCreationInputTokens
	}
}

// translateStream decodes the upstream into hub events and re-encodes them
// for the agent, or collects them when the agent asked for one response.
func (g *Gateway) translateStream(w http.ResponseWriter, body io.Reader, in *inbound, t Target, f providers.Format) (bool, translate.Usage, error) {
	acc := &translate.Accumulator{}
	var client translate.Sink = acc
	if in.stream {
		sse := translate.NewSSEWriter(w)
		switch in.format {
		case providers.Anthropic:
			client = translate.AnthropicSink{W: sse}
		case providers.Chat:
			client = &translate.ChatSink{W: sse, Model: in.model}
		case providers.Responses:
			client = &translate.ResponsesSink{W: sse, Model: in.model}
		case providers.Gemini:
			client = &translate.GeminiSink{W: sse, Model: in.model}
		}
	}
	hold := &holdSink{next: client, acc: acc, w: w, stream: in.stream}
	var sink translate.Sink = hold
	if g.mask != nil {
		sink = &restoreSink{next: hold, st: g.mask.NewStream(), kinds: map[int]string{}}
	}

	var err error
	switch f {
	case providers.Anthropic:
		err = translate.DecodeAnthropicStream(body, sink)
	case providers.Chat:
		err = translate.DecodeChatStream(body, in.model, translate.NewEmitter(sink))
	case providers.Responses:
		err = translate.DecodeResponsesStream(body, in.model, translate.NewEmitter(sink))
	case providers.Gemini:
		err = translate.DecodeGeminiStream(body, in.model, translate.NewEmitter(sink))
	}
	if err != nil {
		if !hold.committed {
			return false, acc.Resp.Usage, err
		}
		if in.stream {
			_ = client.Event(translate.StreamEvent{Type: "error", Error: &translate.ErrorBody{Type: "api_error", Message: err.Error()}})
		}
		return true, acc.Resp.Usage, nil
	}
	if err := hold.flush(); err != nil {
		return true, acc.Resp.Usage, nil
	}
	if !in.stream {
		resp := acc.Resp
		resp.Model = in.model
		w.Header().Set("Content-Type", "application/json")
		var out any = resp
		switch in.format {
		case providers.Chat:
			out = translate.MessagesRespToChat(resp)
		case providers.Responses:
			out = translate.MessagesRespToResponses(resp)
		case providers.Gemini:
			out = translate.MessagesRespToGemini(resp)
			if in.geminiArray {
				out = []any{out}
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	return true, acc.Resp.Usage, nil
}

// holdSink buffers events until the first content delta, so a stream that
// fails before saying anything can be retried on another account. It also
// feeds every event to the accumulator for usage counting.
type holdSink struct {
	next      translate.Sink
	acc       *translate.Accumulator
	w         http.ResponseWriter
	stream    bool
	held      []translate.StreamEvent
	committed bool
}

func (h *holdSink) Event(e translate.StreamEvent) error {
	if h.next != translate.Sink(h.acc) {
		_ = h.acc.Event(e)
	}
	if !h.committed && e.Type != "content_block_delta" && e.Type != "message_stop" {
		h.held = append(h.held, e)
		return nil
	}
	if err := h.flush(); err != nil {
		return err
	}
	return h.next.Event(e)
}

func (h *holdSink) flush() error {
	if !h.committed {
		h.committed = true
		if h.stream {
			h.w.WriteHeader(http.StatusOK)
		}
	}
	for _, e := range h.held {
		if err := h.next.Event(e); err != nil {
			return err
		}
	}
	h.held = nil
	return nil
}

// ---- helpers ----

func userTurn(m translate.MsgRequest) bool {
	if len(m.Messages) == 0 {
		return true
	}
	last := m.Messages[len(m.Messages)-1]
	if last.Role != "user" {
		return false
	}
	for _, b := range last.Content {
		if b.Type == "tool_result" {
			return false
		}
	}
	return true
}

func hasImages(m translate.MsgRequest) bool {
	for _, msg := range m.Messages {
		for _, b := range msg.Content {
			if b.Type == "image" {
				return true
			}
			if b.Type == "tool_result" && b.Content != nil {
				for _, c := range *b.Content {
					if c.Type == "image" {
						return true
					}
				}
			}
		}
	}
	return false
}

func hasAnthropicCredential(r *http.Request) bool {
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.HasPrefix(auth, "sk-ant-") || strings.HasPrefix(r.Header.Get("x-api-key"), "sk-ant-")
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "…"
	}
	return string(b)
}

func errType(status int) string {
	switch status {
	case 401, 403:
		return "authentication_error"
	case 404:
		return "not_found_error"
	case 429:
		return "rate_limit_error"
	case 400, 422:
		return "invalid_request_error"
	}
	return "api_error"
}

// noWebSocket answers Codex's WebSocket for the Responses API: the
// gateway serves it over HTTPS alone. 426 Upgrade Required is the status
// Codex takes for "use HTTPS" (a 405 it reported in the conversation as a
// fallback warning).
func noWebSocket(w http.ResponseWriter, r *http.Request) {
	writeError(w, providers.Responses, http.StatusUpgradeRequired, "invalid_request_error", "this gateway serves the Responses API over HTTPS only")
}

// writeError replies with an error in the agent's format.
func writeError(w http.ResponseWriter, f providers.Format, status int, typ, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	var body any
	switch f {
	case providers.Anthropic:
		body = map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}}
	case providers.Gemini:
		body = map[string]any{"error": map[string]any{"code": status, "message": msg, "status": geminiStatus(status)}}
	default:
		body = map[string]any{"error": map[string]any{"type": typ, "message": msg, "code": typ}}
	}
	_ = json.NewEncoder(w).Encode(body)
}

// ---- Claude sign-in passthrough ----

// OwnSignIn is the account a passed-through request is logged under: the
// agent's own Claude sign-in (the user's login), not one of the pool's.
const OwnSignIn = "your own sign-in"

// passthrough relays an Anthropic request carrying the agent's own Claude
// credential to Anthropic unchanged, counting nothing against the pool. It
// returns the status Anthropic answered and the usage the answer reported.
func (g *Gateway) passthrough(w http.ResponseWriter, r *http.Request, raw []byte) (int, translate.Usage) {
	var usage translate.Usage
	path := r.URL.Path
	if !strings.HasPrefix(path, "/v1/") {
		path = "/v1" + path
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, g.AnthropicBase+path+queryOf(r), strings.NewReader(string(raw)))
	if err != nil {
		writeError(w, providers.Anthropic, 500, "api_error", err.Error())
		return 500, usage
	}
	for k, vs := range r.Header {
		switch strings.ToLower(k) {
		case "host", "content-length", "accept-encoding", "connection", "x-paddock-session":
			continue
		}
		req.Header[k] = vs
	}
	resp, err := providers.HTTPClient.Do(req)
	if err != nil {
		writeError(w, providers.Anthropic, 502, "api_error", err.Error())
		return 502, usage
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		switch strings.ToLower(k) {
		case "content-length", "content-encoding", "connection", "transfer-encoding":
			continue
		}
		w.Header()[k] = vs
	}
	w.WriteHeader(resp.StatusCode)
	fl, _ := w.(http.Flusher)
	sse := strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
	var held []byte // the part of the answer not yet read for usage
	buf := make([]byte, 32<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return resp.StatusCode, usage
			}
			if fl != nil {
				fl.Flush()
			}
			if resp.StatusCode == http.StatusOK {
				held = append(held, buf[:n]...)
				if sse {
					held = peekSSEUsage(held, &usage)
				} else if len(held) > 4<<20 {
					held = nil // too big to be an answer worth reading
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	if !sse && len(held) > 0 {
		var m struct {
			Usage translate.Usage `json:"usage"`
		}
		if json.Unmarshal(held, &m) == nil {
			usage = m.Usage
		}
	}
	return resp.StatusCode, usage
}

// peekSSEUsage reads the usage of the whole lines of an Anthropic stream
// in b into u, returning what is left of b (an unfinished line).
func peekSSEUsage(b []byte, u *translate.Usage) []byte {
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return b
		}
		line := bytes.TrimSpace(b[:i])
		b = b[i+1:]
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if got, ok := translate.PeekUsage(string(providers.Anthropic), bytes.TrimSpace(data)); ok {
				mergeUsage(u, got)
			}
		}
	}
}

func queryOf(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + r.URL.RawQuery
}

// countTokens passes Claude credentials through and estimates otherwise.
func (g *Gateway) countTokens(w http.ResponseWriter, r *http.Request) {
	raw, _ := readBody(r)
	var m translate.MsgRequest
	_ = json.Unmarshal(raw, &m)
	if len(g.Resolve(r.Context(), m.Model)) == 0 && hasAnthropicCredential(r) {
		_, _ = g.passthrough(w, r, raw)
		return
	}
	// About four characters a token is close enough for context meters.
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"input_tokens": len(raw) / 4})
}

// ---- listings ----

func (g *Gateway) listModels(w http.ResponseWriter, r *http.Request) {
	// Every model and group with what Paddock knows of it (modelinfo):
	// what agents' adapters tell their programs, each in its own way.
	ctx := r.Context()
	model := func(p providers.Provider, m string) modelinfo.Listed {
		return modelinfo.Listed{ID: p.ID() + "/" + m, Object: "model", OwnedBy: p.ID()}.With(g.modelInfo(p, m))
	}
	var data []modelinfo.Listed
	for _, p := range g.provs() {
		for _, m := range p.Models(ctx) {
			data = append(data, model(p, m))
		}
		// the 1M variants an account's plan offers, as Claude Code names
		// them, so agents' model pickers show them
		if ll, ok := p.(providers.LongLister); ok {
			for _, m := range ll.LongModels(ctx) {
				data = append(data, model(p, m))
			}
		}
	}
	for _, gr := range g.groupList() {
		var ids []string
		var infos []modelinfo.Info
		for _, t := range g.members(ctx, gr) {
			ids = append(ids, t.String())
			infos = append(infos, g.modelInfo(t.Provider, t.Model))
		}
		data = append(data, modelinfo.Listed{ID: "group/" + gr.ID, Object: "model", OwnedBy: "paddock", Members: ids}.With(modelinfo.Group(infos)))
	}
	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

// modelInfo is what Paddock knows of model m as provider p serves it: what
// p's own listing reports, else modelinfo's tables.
func (g *Gateway) modelInfo(p providers.Provider, m string) modelinfo.Info {
	in := modelinfo.Of(p.Kind(), m)
	if f, ok := p.(providers.Informer); ok {
		if own, ok := f.ModelInfo(m); ok {
			in = own.Over(in)
		}
	}
	return in
}

// members are the targets group gr can route a request to now: for a
// difficulty-routed group, those every tier goes to (pickTier's
// tierRoute, an empty tier's fallback included).
func (g *Gateway) members(ctx context.Context, gr config.Group) []Target {
	all := [][]Target{g.Resolve(ctx, "group/"+gr.ID)}
	if gr.Tiers != nil {
		all = nil
		for _, tier := range []string{TierLight, TierStandard, TierHeavy} {
			_, ts, _ := g.tierRoute(ctx, gr, tier)
			all = append(all, ts)
		}
	}
	var out []Target
	seen := map[string]bool{}
	for _, ts := range all {
		for _, t := range ts {
			if s := t.String(); !seen[s] {
				seen[s] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// Status is the gateway's state, for the GUI.
type Status struct {
	Providers []ProviderStatus `json:"providers"`
	Groups    []GroupStatus    `json:"groups"`
	// Models totals every account's use per upstream model.
	Models    map[string]ModelStatus `json:"models,omitempty"`
	CostUSD   float64                `json:"cost_usd"`
	CostCNY   float64                `json:"cost_cny"`
	CNYPerUSD float64                `json:"cny_per_usd"`
	// Masking is what privacy masking did, when it is on.
	Masking *masking.Record `json:"masking,omitempty"`
	// Failover is the gateway's switching setting: on, quota or off.
	Failover string `json:"failover"`
	// Queued are the requests waiting for a Claude Code process; Holds
	// the sessions waiting for allowance.
	Queued []Queued `json:"queued,omitempty"`
	Holds  []Hold   `json:"holds,omitempty"`
	// OwnLogins are the agents' own default sign-ins the pool reads
	// (accounts.go): who each is, whether it is in the pool, a change of
	// person there lately.
	OwnLogins []OwnLogin `json:"own_logins,omitempty"`
}

// ModelStatus is one model's use across accounts.
type ModelStatus struct {
	pool.ModelUsage
	CostCNY float64 `json:"cost_cny,omitempty"`
}

// ProviderStatus is one provider's state.
type ProviderStatus struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Editable bool            `json:"editable,omitempty"` // from gateway.json's keys: its key changes, it can go
	Strategy string          `json:"strategy,omitempty"`
	Accounts []AccountStatus `json:"accounts"`
}

// AccountStatus is one account's state.
type AccountStatus struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Plan  string `json:"plan,omitempty"`
	// Removable: signed in to a home Paddock made; signing out removes it.
	Removable bool `json:"removable,omitempty"`
	// Own: the agent's own default sign-in (Claude Code's ~/.claude,
	// Codex's home), which the user's own agents and Paddock's direct
	// sessions use too, beside the pool.
	Own bool `json:"own,omitempty"`
	// Key is who the account is, hashed (poolshare.Key): a sign-in found
	// on another machine with the same key is in the pool already.
	Key string `json:"key,omitempty"`
	// Machine is the machine the sign-in was copied from (POST
	// /paddock/accounts/import); empty for one signed in on the Hub.
	Machine string `json:"machine,omitempty"`
	pool.Snapshot
	CostCNY float64 `json:"cost_cny,omitempty"`
	// Caps is what the plan offers beyond its models (the 1M context,
	// fast mode), where the provider can say.
	Caps *providers.Caps `json:"caps,omitempty"`
	// Run is how a Claude account's runs actually go (claude_mode.go).
	Run *RunStatus `json:"run,omitempty"`
	// Sessions are the Paddock sessions on this account now: it answered
	// their last request, within the last half hour.
	Sessions []string `json:"sessions,omitempty"`
}

// activeFor is how recently a session's last request must have been
// answered for the session to count as on its account now.
const activeFor = 30 * time.Minute

// Snapshot returns the gateway's state.
func (g *Gateway) Snapshot() Status {
	s := Status{Models: map[string]ModelStatus{}, CNYPerUSD: g.prices.Rate(), Failover: g.globalFailover()}
	on := g.last.active(pool.Now().Add(-activeFor))
	for _, p := range g.provs() {
		ps := ProviderStatus{ID: p.ID(), Kind: p.Kind(), Strategy: g.providerStrategy(p.ID()), Editable: g.isKeyed(p.ID())}
		ar, _ := p.(providers.AccountRemover)
		cp, _ := p.(providers.Capable)
		for _, a := range p.Accounts() {
			snap := a.State.Snapshot()
			if snap.RestUntil.IsZero() {
				// A plan window used up (the week at 100 %) keeps the
				// account off every model until it renews: it rests, as
				// far as anyone looking can tell.
				if spent, until := a.State.Spent(""); spent && until.After(pool.Now()) {
					snap.RestUntil, snap.RestWhy = until, pool.FailQuota.String()
				}
			}
			as := AccountStatus{ID: a.ID, Label: a.Label, Plan: a.Plan(), Snapshot: snap, CostCNY: g.prices.CNY(snap.CostUSD),
				Sessions: on[sessionAcct{Provider: p.ID(), Account: a.ID}.key()], Run: runStatus(p, a)}
			if cp != nil {
				if c := cp.Caps(a); len(c.Long)+len(c.LongCredits)+len(c.Fast) > 0 {
					as.Caps = &c
				}
			}
			if ar != nil {
				home := ar.AccountHome(a.ID)
				as.Removable = providers.IsManagedHome(config.Home(), home)
				if as.Removable {
					as.Machine = sourceOf(home)
				}
			}
			if id, ok := p.(providers.Identifier); ok {
				as.Key = poolshare.Key(p.Kind(), id.Identity(a.ID))
			}
			if ol, ok := p.(providers.OwnLoginer); ok {
				as.Own = ol.OwnLogin(a.ID)
			}
			ps.Accounts = append(ps.Accounts, as)
			s.CostUSD += snap.CostUSD
			for m, u := range snap.Models {
				ms := s.Models[m]
				ms.Add(u)
				ms.CostCNY = g.prices.CNY(ms.CostUSD)
				s.Models[m] = ms
			}
		}
		s.Providers = append(s.Providers, ps)
	}
	s.CostCNY = g.prices.CNY(s.CostUSD)
	s.OwnLogins = g.ownLogins()
	s.Groups = g.groupStatus()
	s.Queued = g.queued.list()
	s.Holds = g.holds.all()
	if g.mask != nil {
		rec := g.mask.Record()
		s.Masking = &rec
	}
	return s
}

// PollUsage asks every provider that can say how much of each plan or
// balance is left, now.
func (g *Gateway) PollUsage(ctx context.Context) {
	g.pollUsageOf(ctx, g.provs())
}

// pollUsageOf asks the providers of ps that can say how much is left.
func (g *Gateway) pollUsageOf(ctx context.Context, ps []providers.Provider) {
	for _, p := range ps {
		if u, ok := p.(Usage); ok {
			pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			if err := u.PollUsage(pctx); err != nil {
				g.log.Debug("usage poll failed", "provider", p.ID(), "err", err)
			}
			cancel()
		}
	}
	g.adopt() // a poll reads again who each home is signed in as
}

func (g *Gateway) status(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g.Snapshot())
}
