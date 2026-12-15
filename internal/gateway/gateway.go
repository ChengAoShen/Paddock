// Package gateway is Paddock's local model gateway. Agents point their base
// URL at it; it routes each request to a provider account, translating
// between wire formats when the agent and the upstream speak different ones,
// and moves to the next account when one runs out.
package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/config"
	"paddock/internal/masking"
	"paddock/internal/pool"
	"paddock/internal/pricing"
	"paddock/internal/providers"
	"paddock/internal/signin"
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
	// Privacy masking (mask.go): on unless the settings say off; the
	// masker is made (its key read) when first needed.
	maskOn   atomic.Bool
	maskM    atomic.Pointer[masking.Masker]
	maskMu   sync.Mutex
	maskOpts masking.Options
	masked   maskedSessions
	lend     lendState       // the pool shared on the local network (poollend.go)
	smu      sync.RWMutex    // strategy: PUT /paddock/settings changes it
	pmu      sync.RWMutex    // providers, byID: POST /paddock/providers adds to them
	keyed    map[string]bool // providers from gateway.json's keys and presets: the app may edit them
	sticky   *stickies
	last     sessionLast // each Paddock session's last account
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
	hourRefused sync.Map          // provider id -> true: refused the 1h cache marks added (cachemarks.go)
	keyRefused  sync.Map          // provider id -> true: refused the prompt_cache_key added (cachekey.go)
	cacheApart  sync.Map          // provider id + model -> true: counts input apart from its cache (cache_in_input.go)
	roleHook    atomic.Value      // func(session string) string: a session's role in its team (SetRoleOf)
	// AnthropicBase is where Claude sign-in requests are passed through
	// when no provider serves the model.
	AnthropicBase string
	// ShareHome is where the files of the pool shared on the local network
	// are (poollend.go); "" is the Paddock home. Tests run two Hubs in one
	// process with it.
	ShareHome string
	warmOnce  sync.Once
	warm      *warmState
	signins   *signin.Manager
	// started is when this gateway began: windows read before it were
	// saved by an earlier run (shown, marked with their age, until read).
	started time.Time
	// pollMu is held while every account's usage is read (PollUsage);
	// pollAt is when such a read last began (pool.Now, unix nanoseconds).
	pollMu sync.Mutex
	pollAt atomic.Int64
	// uw is who looks at the usage, and the reads of single accounts
	// (usagewhen.go).
	uw usageWatch
}

// New builds the gateway from config, discovering sign-ins when allowed.
func New(cfg *config.Config, log *slog.Logger) (*Gateway, []error) {
	g := &Gateway{cfg: cfg, byID: map[string]providers.Provider{}, keyed: map[string]bool{}, groups: map[string]config.Group{}, log: log,
		strategy: map[string]string{}, prices: pricing.New(cfg.Prices, cfg.CNYPerUSD), sticky: newStickies(),
		AnthropicBase: "https://api.anthropic.com", started: pool.Now()}
	g.routes.disk, g.routes.log = &g.disk, log
	g.signins = &signin.Manager{Home: config.Home, Added: g.addHome}
	var errs []error
	g.maskOn.Store(cfg.MaskOn())
	if mc := cfg.Mask; mc != nil {
		g.maskOpts = masking.Options{Emails: mc.Emails, Words: mc.Words}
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
			homes := append([]string{providers.GrokHome()}, providers.ManagedHomes(config.Home(), "grok")...)
			if p, err := providers.NewGrokProvider(config.Provider{ID: "grok", Kind: "grok", Homes: homes}); err == nil {
				add(p, nil)
			}
		}
		// The programs' saved accounts (providers.ProgramHomes): listed,
		// picked for direct conversations and shown; they serve no request.
		// One with no account yet is added at its first sign-in
		// (programHomeProvider).
		for i, h := range providers.ProgramHomes {
			if !h.Pool && !configured[h.Kind] {
				if p := providers.NewHomeProvider(&providers.ProgramHomes[i], providers.ManagedHomes(config.Home(), h.Kind)); len(p.Accounts()) > 0 {
					add(p, nil)
				}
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
	mux.HandleFunc("GET /paddock/pool/summary", g.poolSummaryHandler)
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
	mux.HandleFunc("GET /paddock/import/external/scan", g.scanExternalConfigs)
	mux.HandleFunc("POST /paddock/import/external/apply", g.applyExternalConfigs)
	mux.HandleFunc("POST /paddock/routing/undo", g.undoImport)
	mux.HandleFunc("GET /paddock/usage/sessions", g.usageHandler)
	mux.HandleFunc("POST /paddock/usage/refresh", g.refreshUsage)
	mux.HandleFunc("PUT /paddock/settings", g.putSettings)
	mux.HandleFunc("POST /paddock/accounts/rescan", g.rescanAccounts)
	mux.HandleFunc("POST /paddock/accounts/import", g.importAccount)
	mux.HandleFunc("GET /paddock/presets", g.listPresets)
	mux.HandleFunc("POST /paddock/providers", g.addProvider)
	mux.HandleFunc("PUT /paddock/providers/{id}", g.setProviderKey)
	mux.HandleFunc("DELETE /paddock/providers/{id}", g.removeProvider)
	mux.HandleFunc("DELETE /paddock/accounts/{provider}/{account}", g.removeAccount)
	mux.HandleFunc("PUT /paddock/accounts/own", g.putOwnLogin)
	mux.HandleFunc("GET /paddock/direct", g.directHandler)
	mux.HandleFunc("POST /paddock/direct/spent", g.directSpent)
	mux.HandleFunc("POST /paddock/direct/turned", g.directTurned)
	mux.HandleFunc("POST /paddock/direct/observed", g.directObserved)
	mux.HandleFunc("PUT /paddock/direct/{kind}/switch", g.putDirectSwitch)
	g.signins.Routes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	// Codex's web search (search.go)
	mux.HandleFunc("POST /v1/alpha/search", g.alphaSearch)
	mux.HandleFunc("POST /alpha/search", g.alphaSearch)
	g.lendRoutes(mux)
	return g.withPeers(withOnly(withSession(withAs(mux))))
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
	out := notBorrowed(ctx, g.resolve(ctx, model, 0))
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

type asKey struct{}

// asModel is the model a request's path said to run it on ("" for none).
func asModel(ctx context.Context) string {
	m, _ := ctx.Value(asKey{}).(string)
	return m
}

// withAs serves /as/<model>/v1beta/<path> as /v1beta/<path>, to be run on
// <model> (any the gateway resolves: group/coding, glm/glm-5) whatever
// model the request names: how a program that only names its own models
// and takes just a base URL (Antigravity CLI) is put on one of the pool's.
// The model may hold slashes; it ends at the API's version.
func withAs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/as/"); ok {
			if i := strings.Index(rest, "/v1beta/"); i > 0 {
				r2 := r.Clone(context.WithValue(r.Context(), asKey{}, rest[:i]))
				r2.URL.Path = rest[i:]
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
	// A bare model: every provider that lists it, in config order; a
	// borrowed pool after this machine's own accounts, or before them.
	var out []Target
	for _, p := range g.provs() {
		for _, m := range p.Models(ctx) {
			if m == model {
				out = append(out, Target{Provider: p, Model: m})
				break
			}
		}
	}
	return orderSources(out)
}
