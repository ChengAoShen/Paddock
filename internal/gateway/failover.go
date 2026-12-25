package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/providers"
	"paddock/internal/signin"
)

// failoverFor is provider id's failover setting: "on", "quota" or "off".
func (g *Gateway) failoverFor(id string) string {
	if v := g.failover[id]; v != "" {
		return v
	}
	return g.globalFailover()
}

// globalFailover is the gateway-wide setting (PUT /paddock/settings may
// change it while requests run).
func (g *Gateway) globalFailover() string {
	if v, _ := g.failoverAll.Load().(string); v != "" {
		return v
	}
	if v := g.cfg.Failover; v != "" {
		return v
	}
	return "on"
}

// SettingsPath is the gateway.json PUT /paddock/settings writes; empty
// keeps changes in memory only.
var SettingsPath = config.Path

// settingsFileMu serializes gateway.json read-modify-write operations.
var settingsFileMu sync.Mutex

// putSettings changes settings at run time, written into gateway.json with
// the rest of the file kept as is:
//
//	{"failover": "on"|"quota"|"off"}
//	{"mask": true|false} (privacy masking, mask.go)
//	{"group": "auto", "tiers": {"light": ref, "standard": ref, "heavy": ref}}
//
// tiers make a group difficulty-routed (made when missing); null or empty
// tiers turn that off, and drop a group left with no models.
func (g *Gateway) putSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Failover string               `json:"failover"`
		Group    string               `json:"group"`
		Tiers    *config.Tiers        `json:"tiers"`
		Provider string               `json:"provider"`
		Strategy *string              `json:"strategy"`
		Mask     *bool                `json:"mask"`
		Account  string               `json:"account"`
		Prefs    *config.AccountPrefs `json:"prefs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Mask != nil {
		g.putMask(w, *req.Mask)
		return
	}
	if req.Account != "" && req.Prefs != nil {
		g.putAccountPrefs(w, req.Account, *req.Prefs)
		return
	}
	if req.Provider != "" && req.Strategy != nil {
		g.putStrategy(w, req.Provider, *req.Strategy)
		return
	}
	if req.Group != "" {
		g.putTiers(w, req.Group, req.Tiers)
		return
	}
	switch req.Failover {
	case "on", "quota", "off":
	default:
		http.Error(w, "failover is on, quota or off", http.StatusBadRequest)
		return
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	if p := SettingsPath(); p != "" {
		if err := setJSONKeyLocked(p, "failover", req.Failover); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.failoverAll.Store(req.Failover)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"failover": req.Failover})
}

// putStrategy sets how provider id's accounts are ordered ("" is the
// default, smart), kept in gateway.json's "strategies".
func (g *Gateway) putStrategy(w http.ResponseWriter, id, s string) {
	if !validStrategy(s) {
		http.Error(w, "unknown strategy "+s, http.StatusBadRequest)
		return
	}
	if g.provider(id) == nil {
		http.Error(w, "no provider "+id, http.StatusNotFound)
		return
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	g.smu.Lock()
	all := map[string]string{}
	for k, v := range g.cfg.Strategies {
		all[k] = v
	}
	if s == "" {
		delete(all, id)
		delete(g.strategy, id)
	} else {
		all[id] = s
		g.strategy[id] = s
	}
	g.cfg.Strategies = all
	g.smu.Unlock()
	if p := SettingsPath(); p != "" {
		if err := setJSONKeyLocked(p, "strategies", all); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"provider": id, "strategy": s})
}

// rescanAccounts adds the accounts signed in since the gateway started in
// the homes Paddock manages (POST /paddock/accounts/rescan). A
// subscription with no provider yet needs a restart: "restart" says so.
//
// Who each home is signed in as is read again first: a /login in one,
// the default home's especially (the user's own login), is followed.
func (g *Gateway) rescanAccounts(w http.ResponseWriter, r *http.Request) {
	g.rereadAccounts()
	added, restart := 0, false
	for _, kind := range signin.Kinds {
		homes := providers.ManagedHomes(config.Home(), kind)
		if len(homes) == 0 {
			continue
		}
		n, found := g.addHomes(kind, homes)
		added += n
		restart = restart || !found
	}
	g.adopt() // the accounts back in the pool get what was saved of them
	g.poolChanged()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"added": added, "restart": restart})
}

// rereadAccounts has each provider that can read again who its homes are
// signed in as (providers.ClaudeProvider.Reread).
func (g *Gateway) rereadAccounts() {
	for _, p := range g.provs() {
		if rr, ok := p.(interface{ Reread() bool }); ok && rr.Reread() {
			g.log.Info("accounts changed sign-in", "provider", p.ID())
		}
	}
}

// signInEvery is how often the gateway looks whether a program was signed
// in to another account (a stat of the files that hold the sign-ins).
const signInEvery = 15 * time.Second

// recheckGap is the least time between two usage reads that look whether a
// refused sign-in works again: the files are written for other reasons too.
const recheckGap = time.Minute

// followSignIns has the pool follow the sign-ins made since the last look
// (providers' FollowSignIn); true when its accounts changed. The usage of
// the accounts it concerns is read apart; one whose refused sign-in works
// again serves at once.
func (g *Gateway) followSignIns() bool {
	any := false
	for _, p := range g.provs() {
		f, ok := p.(interface{ FollowSignIn() (moved, changed bool) })
		if !ok {
			continue
		}
		moved, changed := f.FollowSignIn()
		if changed {
			any = true
			g.log.Info("accounts changed sign-in", "provider", p.ID())
		}
		u, ok := p.(interface {
			PollAccountUsage(ctx context.Context, id string) error
		})
		if !moved || !ok { // (Grok Build tells no usage)
			continue
		}
		var read []*providers.Account
		for _, a := range p.Accounts() {
			if s := a.State.Snapshot(); changed || s.RestWhy == pool.FailAuth.String() || strings.HasPrefix(s.QuotaError, providers.ClaudeSignInRefused) {
				read = append(read, a)
			}
		}
		if len(read) == 0 {
			continue
		}
		if last, ok := g.rechecked.Load(p.ID()); ok && !changed && time.Since(last.(time.Time)) < recheckGap {
			continue
		}
		g.rechecked.Store(p.ID(), time.Now())
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			for _, a := range read {
				if u.PollAccountUsage(ctx, a.ID) == nil {
					a.State.SignInWorks()
				}
			}
		}()
	}
	if any {
		g.adopt()
		g.poolChanged()
	}
	return any
}

// addHomes adds sign-in homes to the running providers of kind; found
// is false when none runs.
func (g *Gateway) addHomes(kind string, homes []string) (added int, found bool) {
	for _, p := range g.provs() {
		if ha, ok := p.(providers.HomeAdder); ok && p.Kind() == kind {
			found = true
			added += ha.AddHomes(homes)
		}
	}
	return added, found
}

// addHome hands a home a sign-in just made to the pool (signin.Added).
func (g *Gateway) addHome(kind, home string) (added, restart bool) {
	// Its conversations are kept with the program's own (shared history):
	// the bridge's runs in it show with the person's own.
	if err := providers.ShareHistory(kind, home, providers.DefaultHome(kind)); err != nil {
		g.log.Warn("sharing an account's history", "kind", kind, "home", home, "err", err)
	}
	n, found := g.addHomes(kind, []string{home})
	if !found {
		// The first account of its kind (a new install): no provider of
		// it ran at start, as discovery found no sign-in. Make one now
		// rather than ask for a restart.
		if p := newSignedInProvider(kind, home); p != nil {
			g.pmu.Lock()
			if g.byID[p.ID()] == nil { // not g.provider: it takes pmu too
				g.providers = append(slices.Clip(g.providers), p)
				g.byID[p.ID()] = p
			}
			g.pmu.Unlock()
			n, found = g.addHomes(kind, []string{home})
			if n == 0 && found {
				n = 1 // its home was its first, made with it
			}
		}
	}
	if found {
		g.log.Info("account signed in", "kind", kind, "home", home, "added", n)
	}
	g.adopt() // a person signed in again gets their saved history now
	g.poolChanged()
	if n > 0 {
		// its usage shows now, not at the next five-minute read
		var ps []providers.Provider
		for _, p := range g.provs() {
			if p.Kind() == kind {
				ps = append(ps, p)
			}
		}
		pollJoined(g, ps)
	}
	return n > 0, !found
}

// putTiers sets or clears a group's difficulty tiers.
func (g *Gateway) putTiers(w http.ResponseWriter, id string, t *config.Tiers) {
	if strings.ContainsAny(id, "/ ") {
		http.Error(w, "bad group id", http.StatusBadRequest)
		return
	}
	if t != nil {
		t.Light, t.Standard, t.Heavy = strings.TrimSpace(t.Light), strings.TrimSpace(t.Standard), strings.TrimSpace(t.Heavy)
		if tierDefault(t) == "" {
			t = nil
		}
	}
	for _, ref := range []string{t.Ref(TierLight), t.Ref(TierStandard), t.Ref(TierHeavy)} {
		if ref == "group/"+id {
			http.Error(w, "a tier cannot name its own group", http.StatusBadRequest)
			return
		}
	}
	// set applies the change to one list of groups.
	set := func(groups []config.Group) []config.Group {
		for i, gr := range groups {
			if gr.ID != id {
				continue
			}
			if gr.Tiers = t; t == nil && len(gr.Models) == 0 {
				return append(groups[:i:i], groups[i+1:]...)
			}
			groups[i] = gr
			return groups
		}
		if t != nil {
			groups = append(groups, config.Group{ID: id, Models: []string{}, Tiers: t})
		}
		return groups
	}
	g.gmu.Lock()
	defer g.gmu.Unlock()
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	if p := SettingsPath(); p != "" {
		var file struct {
			Groups []config.Group `json:"groups"`
		}
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			if err := json.Unmarshal(b, &file); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		if err := setJSONKeyLocked(p, "groups", set(file.Groups)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	cur := make([]config.Group, 0, len(g.groups))
	for _, gr := range g.groups {
		cur = append(cur, gr)
	}
	g.groups = map[string]config.Group{}
	for _, gr := range set(cur) {
		g.groups[gr.ID] = gr
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"group": id, "tiers": t})
}

// setJSONKey sets one top-level key of a JSON object file (made when
// missing), keeping every other key.
func setJSONKey(path, key string, v any) error {
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	return setJSONKeyLocked(path, key, v)
}

// setJSONKeyLocked requires settingsFileMu.
func setJSONKeyLocked(path, key string, v any) error {
	m := map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m[key] = raw
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// mayFailover says whether a failed attempt may move on to another
// account or model, under the provider's setting.
func (g *Gateway) mayFailover(id string, e *attemptErr) bool {
	switch g.failoverFor(id) {
	case "off":
		return false
	case "quota":
		return quotaError(e)
	}
	return true
}

// quotaError: the account is out of quota, out of credit or rate limited.
func quotaError(e *attemptErr) bool {
	if e.status == http.StatusTooManyRequests || e.status == http.StatusPaymentRequired {
		return true
	}
	m := strings.ToLower(e.msg)
	for _, w := range []string{"usage limit", "quota", "rate limit", "insufficient", "credit", "billing"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

// newSignedInProvider is the provider of a subscription kind made for its
// first account, home (Claude Code, Codex, Copilot: those Paddock signs in
// to); nil for any other kind or when it can't be made.
func newSignedInProvider(kind, home string) providers.Provider {
	homes := providers.ManagedHomes(config.Home(), kind)
	if !slices.Contains(homes, home) {
		homes = append(homes, home)
	}
	var (
		p   providers.Provider
		err error
	)
	switch kind {
	case "claude":
		p, err = providers.NewClaudeProvider(config.Provider{ID: "claude", Kind: "claude", Homes: append([]string{""}, homes...)})
	case "codex":
		p, err = providers.NewCodexProvider(config.Provider{ID: "codex", Kind: "codex", Homes: append([]string{providers.CodexHome()}, homes...)})
	case "copilot":
		p, err = providers.NewCopilotProvider(config.Provider{ID: "copilot", Kind: "copilot", Homes: homes})
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	return p
}
