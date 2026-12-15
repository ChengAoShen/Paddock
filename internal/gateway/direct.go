package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"paddock/internal/pool"
	"paddock/internal/providers"
)

// Direct sessions. A session of Claude Code or Codex on the program's own
// vendor's model talks to the vendor itself, on one account's sign-in
// home, not through the gateway. Which account is chosen the way the
// pool chooses one (pool.OrderWithOptions, the provider's strategy, the
// person's 先用 / 正常 / 最后用), among that vendor's accounts only; the
// gateway knows their windows (read from the vendor's usage endpoint, or
// told by the programs themselves: observe) and keeps the choice in one
// place. agentd asks it when a session starts and when one runs out:
//
//	GET  /paddock/direct?kind=claude&model=opus&avoid=<provider/account> -> DirectPick (peek=1: only look)
//	POST /paddock/direct/spent    {"kind", "account", "home", "model", "until"}
//	POST /paddock/direct/observed {"kind", "account", "home", "windows": [...]}

// DirectAccount is one account of a vendor, as a direct session sees it.
type DirectAccount struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Label    string `json:"label"`
	// Home is the sign-in home the program runs on ("" its own default
	// one: Own).
	Home     string `json:"home,omitempty"`
	Own      bool   `json:"own,omitempty"`
	Priority string `json:"priority,omitempty"`
	// Used is how full its fullest window for the model is (-1 unknown),
	// Reset when that window renews.
	Used  float64   `json:"used"`
	Reset time.Time `json:"reset,omitzero"`
	// Usable: it can take the model now. Otherwise Until is when it can
	// again (zero: not known) and Why says why (quota, paused, rest).
	Usable bool      `json:"usable"`
	Until  time.Time `json:"until,omitzero"`
	Why    string    `json:"why,omitempty"`
	// Reason is why it ranks where it does (pool.AccountCost.Reason).
	Reason string `json:"reason,omitempty"`
}

// Key is the account's "provider/account" id.
func (a DirectAccount) Key() string { return acctKey(a.Provider, a.ID) }

// DirectPick is a vendor's accounts for a direct session: the usable ones
// in the order they are taken, then the others. Next is the account a new
// session takes (none usable: empty, and Until is when the first is back).
type DirectPick struct {
	Kind     string          `json:"kind"`
	Strategy string          `json:"strategy,omitempty"`
	Accounts []DirectAccount `json:"accounts"`
	Next     string          `json:"next,omitempty"`
	Until    time.Time       `json:"until,omitzero"`
	// AutoSwitch: a direct session that runs out moves to the next
	// account (config.DirectStay; on by default).
	AutoSwitch bool `json:"auto_switch"`
}

// directCand is an account weighed for a direct session: its provider's
// billing goes with it, for the cost ladder.
type directCand struct {
	p    providers.Provider
	a    *providers.Account
	bill pool.BillingInfo
}

func (c directCand) PoolState() *pool.State    { return &c.a.State }
func (c directCand) Billing() pool.BillingInfo { return c.bill }

// DirectPick orders kind's accounts for a direct session on model; avoid
// are accounts ("provider/account") not to take now.
func (g *Gateway) DirectPick(kind, model string, avoid []string) DirectPick {
	return g.directPick(kind, model, avoid, false)
}

// directPick is DirectPick; peek leaves the rotation where it is (the
// status shows who is next without taking a turn).
func (g *Gateway) directPick(kind, model string, avoid []string, peek bool) DirectPick {
	now := pool.Now()
	g.smu.RLock()
	out := DirectPick{Kind: kind, AutoSwitch: !g.cfg.DirectStay[kind]}
	g.smu.RUnlock()
	var cands []directCand
	for _, p := range g.provs() {
		if p.Kind() != kind {
			continue
		}
		if out.Strategy == "" {
			out.Strategy = g.providerStrategy(p.ID())
		}
		bill := g.billingOf(p)
		for _, a := range p.Accounts() {
			cands = append(cands, directCand{p: p, a: a, bill: bill})
		}
	}
	strategy := out.Strategy
	if strategy == "" {
		strategy = pool.Smart
	}
	var turn uint64
	if peek {
		turn = g.peekTurn("direct:" + kind)
	} else {
		turn = g.turn("direct:" + kind)
	}
	ordered := pool.OrderWithOptions(strategy, cands, now, turn, pool.OrderOptions{Model: model})
	slices.SortStableFunc(ordered, func(x, y directCand) int {
		return priorityRank(g.prefsOf(x.p.ID(), x.a.ID).Priority) - priorityRank(g.prefsOf(y.p.ID(), y.a.ID).Priority)
	})
	usable := map[*providers.Account]bool{}
	var first []DirectAccount
	for _, c := range ordered {
		d := g.directAccount(c, model, now)
		if pr := g.prefsOf(c.p.ID(), c.a.ID); pr.PausedAt(now) {
			d.Usable, d.Why, d.Until = false, "paused", pr.PausedUntil
		} else if slices.Contains(avoid, d.Key()) {
			d.Usable, d.Why = false, "avoided"
		} else {
			d.Usable = true
		}
		usable[c.a] = d.Usable
		first = append(first, d)
	}
	var rest []DirectAccount
	for _, c := range cands {
		if _, ok := usable[c.a]; ok {
			continue
		}
		d := g.directAccount(c, model, now)
		d.Why = "rest"
		if spent, until := c.a.State.Spent(model); spent {
			d.Why, d.Until = "quota", until
		} else if until, why := c.a.State.RestFor(model); !until.IsZero() {
			d.Until = until
			if why == pool.FailQuota {
				d.Why = "quota"
			}
		}
		if pr := g.prefsOf(c.p.ID(), c.a.ID); pr.PausedAt(now) {
			d.Why, d.Until = "paused", pr.PausedUntil
		}
		rest = append(rest, d)
	}
	slices.SortStableFunc(rest, func(x, y DirectAccount) int {
		switch {
		case x.Until.IsZero() && !y.Until.IsZero():
			return 1
		case !x.Until.IsZero() && y.Until.IsZero():
			return -1
		}
		return x.Until.Compare(y.Until)
	})
	// the usable first, in their order; then those that are not, soonest back first
	for _, d := range first {
		if d.Usable {
			out.Accounts = append(out.Accounts, d)
		}
	}
	for _, d := range first {
		if !d.Usable {
			rest = append(rest, d)
		}
	}
	out.Accounts = append(out.Accounts, rest...)
	if len(out.Accounts) > 0 && out.Accounts[0].Usable {
		out.Next = out.Accounts[0].Key()
	} else {
		for _, d := range out.Accounts {
			if d.Why != "paused" && !d.Until.IsZero() && (out.Until.IsZero() || d.Until.Before(out.Until)) {
				out.Until = d.Until
			}
		}
	}
	return out
}

// DirectKinds are the vendors whose programs Paddock runs direct on one
// of several accounts, in the order the Quotas page lists them.
var DirectKinds = []string{"claude", "codex", "antigravity"}

// directPicks is DirectPick of each of DirectKinds, and of the programs'
// saved accounts (providers.HomeKinds), that has accounts, for any model.
func (g *Gateway) directPicks() []DirectPick {
	var out []DirectPick
	for _, k := range append(slices.Clone(DirectKinds), providers.HomeKinds()...) {
		if d := g.directPick(k, "", nil, true); len(d.Accounts) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// directAccount describes c for a direct session on model.
func (g *Gateway) directAccount(c directCand, model string, now time.Time) DirectAccount {
	d := DirectAccount{Provider: c.p.ID(), ID: c.a.ID, Label: c.a.Label, Priority: g.prefsOf(c.p.ID(), c.a.ID).Priority}
	if ol, ok := c.p.(providers.OwnLoginer); ok && ol.OwnLogin(c.a.ID) {
		d.Own = true
	}
	if !d.Own {
		if ar, ok := c.p.(providers.AccountRemover); ok {
			d.Home = ar.AccountHome(c.a.ID)
		}
	}
	d.Used, d.Reset = c.a.State.UsedFor(model)
	d.Reason = pool.ClassifyAccount(&c.a.State, c.bill, model, now).Reason
	return d
}

// directFind is kind's account by key ("provider/account") or, without
// one, by its sign-in home ("" or the default home: the own login).
func (g *Gateway) directFind(kind, key, home string) (providers.Provider, *providers.Account) {
	for _, p := range g.provs() {
		if p.Kind() != kind {
			continue
		}
		ol, _ := p.(providers.OwnLoginer)
		ar, _ := p.(providers.AccountRemover)
		for _, a := range p.Accounts() {
			switch {
			case key != "":
				if acctKey(p.ID(), a.ID) == key {
					return p, a
				}
			case home == "" || samePath(home, providers.DefaultHome(kind)):
				if ol != nil && ol.OwnLogin(a.ID) {
					return p, a
				}
			case ar != nil && samePath(ar.AccountHome(a.ID), home):
				return p, a
			}
		}
	}
	return nil, nil
}

func samePath(a, b string) bool {
	return a != "" && b != "" && strings.TrimRight(a, `/\`) == strings.TrimRight(b, `/\`)
}

// directSpentReq is what agentd says of an account a direct session ran
// out on: the vendor refused it for want of allowance, until Until (zero:
// not told).
type directSpentReq struct {
	Kind    string    `json:"kind"`
	Account string    `json:"account,omitempty"`
	Home    string    `json:"home,omitempty"`
	Model   string    `json:"model,omitempty"`
	Until   time.Time `json:"until,omitzero"`
}

// directSpentFallback is how long an account a direct session ran out on
// rests when the vendor said no time.
const directSpentFallback = 30 * time.Minute

func (g *Gateway) directHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("kind")
	if kind == "" {
		http.Error(w, "kind is needed", http.StatusBadRequest)
		return
	}
	// peek=1 only looks (the Secretary's accounts tool): the rotation
	// stays where it is.
	peek := q.Get("peek") != ""
	replyJSON(w, g.directPick(kind, q.Get("model"), q["avoid"], peek))
	if !peek {
		// a session starts or moves: the next pick sees fresh numbers
		// for accounts not read lately (usagewhen.go)
		g.readKind(kind, nil, UsageEvery, 0)
	}
}

// putDirectSwitch turns moving to the next account on or off for kind's
// direct sessions (PUT /paddock/direct/{kind}/switch {"on": bool}), kept
// in gateway.json's "direct_stay".
func (g *Gateway) putDirectSwitch(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	var req struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.On == nil || kind == "" {
		http.Error(w, `{"on": true|false} is needed`, http.StatusBadRequest)
		return
	}
	g.smu.Lock()
	all := map[string]bool{}
	for k, v := range g.cfg.DirectStay {
		all[k] = v
	}
	if *req.On {
		delete(all, kind)
	} else {
		all[kind] = true
	}
	g.cfg.DirectStay = all
	g.smu.Unlock()
	if p := SettingsPath(); p != "" {
		if err := setJSONKey(p, "direct_stay", all); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.poolChanged()
	g.log.Info("direct sessions move to the next account", "kind", kind, "on", *req.On, "by", requester(r))
	replyJSON(w, map[string]any{"kind": kind, "on": *req.On})
}

func (g *Gateway) directSpent(w http.ResponseWriter, r *http.Request) {
	var req directSpentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Kind == "" {
		http.Error(w, `{"kind": "...", "account" or "home"} is needed`, http.StatusBadRequest)
		return
	}
	p, a := g.directFind(req.Kind, req.Account, req.Home)
	if a == nil {
		http.Error(w, "no such account", http.StatusNotFound)
		return
	}
	until := req.Until
	if until.IsZero() || until.Before(pool.Now()) {
		until = pool.Now().Add(directSpentFallback)
	}
	a.State.Fail(pool.FailQuota, until)
	g.log.Info("a direct session ran out", "provider", p.ID(), "account", a.Label, "until", until)
	// agentd asks for the next account right after this: the vendor's
	// other accounts not read lately are read first, for a moment, so the
	// pick does not move to one that ran out meanwhile (usagewhen.go)
	g.readKind(req.Kind, a, UsageEvery, switchReadWait)
	g.poolChanged()
	replyJSON(w, map[string]any{"account": acctKey(p.ID(), a.ID), "until": until})
}

// ObservedWindow is a window as a program told it (Claude Code's
// rate_limit_event, Codex's account/rateLimits/updated): Name as the
// vendor's usage endpoint names it (five_hour, seven_day, primary…).
type ObservedWindow struct {
	Name        string    `json:"name"`
	Minutes     int       `json:"minutes,omitempty"`
	UsedPercent float64   `json:"used_percent"`
	ResetsAt    time.Time `json:"resets_at,omitzero"`
	Rejected    bool      `json:"rejected,omitempty"`
}

// directObserved keeps what a program told of its account's windows when
// the vendor's usage endpoint has told nothing fresh (it failed, or has
// not been read for two reads' time): the program's own numbers are the
// fallback, never over a fresh reading.
func (g *Gateway) directObserved(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind    string           `json:"kind"`
		Account string           `json:"account,omitempty"`
		Home    string           `json:"home,omitempty"`
		Windows []ObservedWindow `json:"windows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Kind == "" {
		http.Error(w, `{"kind": "...", "windows": [...]} is needed`, http.StatusBadRequest)
		return
	}
	_, a := g.directFind(req.Kind, req.Account, req.Home)
	if a == nil {
		http.Error(w, "no such account", http.StatusNotFound)
		return
	}
	kept := g.observe(a, req.Windows)
	replyJSON(w, map[string]any{"kept": kept})
}

// observe applies ws to a unless a fresh reading of the vendor's has them.
func (g *Gateway) observe(a *providers.Account, ws []ObservedWindow) bool {
	snap := a.State.Snapshot()
	now := pool.Now()
	if snap.QuotaError == "" && !snap.Updated.IsZero() && now.Sub(snap.Updated) <= 2*UsageEvery {
		return false
	}
	for _, o := range ws {
		if o.Name == "" {
			continue
		}
		pw := pool.Window{UsedPercent: o.UsedPercent, Minutes: o.Minutes, Kind: pool.KindOf(o.Minutes), ResetAt: o.ResetsAt}
		if old, ok := snap.Windows[o.Name]; ok {
			pw.Model = old.Model
			if pw.Minutes == 0 {
				pw.Minutes, pw.Kind = old.Minutes, old.Kind
			}
		}
		if o.Rejected && pw.UsedPercent < 100 {
			pw.UsedPercent = 100
		}
		a.State.SetWindow(o.Name, pw)
	}
	g.poolChanged()
	return true
}

func replyJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
