package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/masking"
	"paddock/internal/modelinfo"
	"paddock/internal/pool"
	"paddock/internal/providers"
	"paddock/internal/signinimport"
)

// Listings: the models served and the gateway's state.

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
	// Mask: privacy masking is on (Settings › Privacy). Masking is what
	// it did, once it has masked something.
	Mask    bool            `json:"mask"`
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
	// Direct is, for each vendor whose programs run direct (Claude Code,
	// Codex, Antigravity), its accounts in the order a new direct session
	// takes them (direct.go): who the next conversation uses.
	Direct []DirectPick `json:"direct,omitempty"`
}

// ModelStatus is one model's use across accounts.
type ModelStatus struct {
	pool.ModelUsage
	CostCNY float64 `json:"cost_cny,omitempty"`
}

// ProviderStatus is one provider's state.
type ProviderStatus struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Editable bool   `json:"editable,omitempty"` // from gateway.json's keys: its key changes, it can go
	Strategy string `json:"strategy,omitempty"`
	// BillingKind is how it bills (pool.BillingKind: "plan" for a
	// subscription or coding plan), as the pool summary says it.
	BillingKind string          `json:"billing_kind,omitempty"`
	Accounts    []AccountStatus `json:"accounts"`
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
	// Key is who the account is, hashed (signinimport.Key): a sign-in found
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
	// Stale: the windows shown are not fresh: saved by an earlier run and
	// not read since this one started, or read longer ago than two reads'
	// time. The page marks them with their age (Updated).
	Stale bool `json:"stale,omitempty"`
	// Cost tier and protection metadata computed by pool.ClassifyAccount.
	CostTier            string `json:"cost_tier,omitempty"`
	TierLabel           string `json:"tier_label,omitempty"`
	TierReason          string `json:"tier_reason,omitempty"`
	LongWindowProtected bool   `json:"long_window_protected,omitempty"`
	OffPeak             bool   `json:"off_peak,omitempty"`
	IdleExpiring        bool   `json:"idle_expiring,omitempty"`
	// The person's settings for the account (config.AccountPrefs).
	// PausedUntil is when a paused account is used again by itself (zero:
	// until resumed); Paused is false once it is reached.
	Paused      bool      `json:"paused,omitempty"`
	PausedUntil time.Time `json:"paused_until,omitzero"`
	Priority    string    `json:"priority,omitempty"`
	Renews      string    `json:"renews,omitempty"`
}

// stale is AccountStatus.Stale for an account of provider p.
func (g *Gateway) stale(p providers.Provider, s pool.Snapshot, now time.Time) bool {
	if _, ok := p.(Usage); !ok || len(s.Windows) == 0 || s.Updated.IsZero() {
		return false
	}
	return s.Updated.Before(g.started) || now.Sub(s.Updated) > 2*UsageEvery
}

// activeFor is how recently a session's last request must have been
// answered for the session to count as on its account now.
const activeFor = 30 * time.Minute

// Snapshot returns the gateway's state.
func (g *Gateway) Snapshot() Status {
	s := Status{Models: map[string]ModelStatus{}, CNYPerUSD: g.prices.Rate(), Failover: g.globalFailover()}
	now := pool.Now()
	on := g.last.active(now.Add(-activeFor))
	for _, p := range g.provs() {
		bill := g.billingOf(p)
		ps := ProviderStatus{ID: p.ID(), Kind: p.Kind(), Strategy: g.providerStrategy(p.ID()), Editable: g.isKeyed(p.ID()), BillingKind: string(g.billingOf(p).Kind)}
		ar, _ := p.(providers.AccountRemover)
		cp, _ := p.(providers.Capable)
		for _, a := range p.Accounts() {
			snap := a.State.Snapshot()
			if snap.RestUntil.IsZero() {
				// A plan window used up (the week at 100 %) keeps the
				// account off every model until it renews: it rests, as
				// far as anyone looking can tell.
				if spent, until := a.State.Spent(""); spent && until.After(now) {
					snap.RestUntil, snap.RestWhy = until, pool.FailQuota.String()
				}
			}
			cost := pool.ClassifyAccount(&a.State, bill, "", now)
			as := AccountStatus{ID: a.ID, Label: a.Label, Plan: a.Plan(), Snapshot: snap, CostCNY: g.prices.CNY(snap.CostUSD),
				Sessions: on[sessionAcct{Provider: p.ID(), Account: a.ID}.key()], Run: runStatus(p, a), Stale: g.stale(p, snap, now),
				CostTier: string(cost.Tier), TierLabel: cost.Label, TierReason: cost.Reason,
				LongWindowProtected: cost.LongWindowProtected, OffPeak: cost.OffPeak, IdleExpiring: cost.IdleExpiring}
			pr := g.prefsOf(p.ID(), a.ID)
			as.Paused, as.Priority, as.Renews = pr.PausedAt(now), pr.Priority, pr.Renews
			if as.Paused {
				as.PausedUntil = pr.PausedUntil
			}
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
				as.Key = signinimport.Key(p.Kind(), id.Identity(a.ID))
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
	s.Direct = g.directPicks()
	s.Mask = g.maskOn.Load()
	if m := g.maskM.Load(); m != nil && s.Mask {
		rec := m.Record()
		s.Masking = &rec
	}
	return s
}

// PollUsage asks every provider that can say how much of each plan or
// balance is left, now.
func (g *Gateway) PollUsage(ctx context.Context) {
	g.pollMu.Lock()
	defer g.pollMu.Unlock()
	g.pollAt.Store(pool.Now().UnixNano())
	g.pollUsageOf(ctx, g.provs())
}

// pollStagger is the gap between the providers' starts in one read.
var pollStagger = 250 * time.Millisecond

// pollUsageOf asks the providers of ps that can say how much is left: all
// of them at once, each pollStagger after the one before. One after the
// other, a slow vendor (each may take 20 seconds) held back every later
// account's first read after a start.
func (g *Gateway) pollUsageOf(ctx context.Context, ps []providers.Provider) {
	var wg sync.WaitGroup
	n := 0
	for _, p := range ps {
		u, ok := p.(Usage)
		if !ok {
			continue
		}
		wait := time.Duration(n) * pollStagger
		n++
		wg.Add(1)
		go func() {
			defer wg.Done()
			if wait > 0 {
				select {
				case <-time.After(wait):
				case <-ctx.Done():
					return
				}
			}
			pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if err := u.PollUsage(pctx); err != nil {
				g.log.Debug("usage poll failed", "provider", p.ID(), "err", err)
			}
		}()
	}
	wg.Wait()
	g.adopt() // a poll reads again who each home is signed in as
}

// refreshGap is the least time between two reads the page asks for.
const refreshGap = 30 * time.Second

// forceGap is the least time between two reads asked for by hand.
const forceGap = 5 * time.Second

// usageOld: an account that can tell its usage has none read, or one
// older than old, or its last read failed.
func (g *Gateway) usageOld(now time.Time, old time.Duration) bool {
	for _, p := range g.provs() {
		if _, ok := p.(Usage); !ok {
			continue
		}
		for _, a := range p.Accounts() {
			s := a.State.Snapshot()
			if s.Updated.IsZero() || s.QuotaError != "" || now.Sub(s.Updated) > old {
				return true
			}
		}
	}
	return false
}

// refreshUsage says someone looks at the usage (the Quotas page, a
// conversation's account chip: POST /paddock/usage/refresh, sent about
// once a minute while one is on screen), so it is read every UsageEvery
// for the next watchLease (usagewhen.go). It reads every account's usage
// now when what the page would show is old: older than watchFresh when
// the looking starts, than UsageEvery while it goes on; not while a read
// runs, nor twice within refreshGap. It answers at once; "reading" says
// whether a read began.
//
// ?force=1 is the page's own Refresh button: it reads even when nothing
// is old (an account that could not be read is tried again), but not
// more often than forceGap.
func (g *Gateway) refreshUsage(w http.ResponseWriter, r *http.Request) {
	now := pool.Now()
	reading := false
	since := now.Sub(time.Unix(0, g.pollAt.Load()))
	old := UsageEvery
	if !g.watch(now) {
		old = watchFresh
	}
	ok := since >= refreshGap && g.usageOld(now, old)
	if r != nil && r.URL.Query().Get("force") != "" {
		ok = since >= forceGap
	}
	if ok && g.pollMu.TryLock() {
		reading = true
		g.pollAt.Store(now.UnixNano())
		go func() {
			defer g.pollMu.Unlock()
			g.pollUsageOf(context.Background(), g.provs())
		}()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"reading": reading})
}

func (g *Gateway) status(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g.Snapshot())
}
