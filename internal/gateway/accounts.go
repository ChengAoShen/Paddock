package gateway

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"time"

	"paddock/internal/providers"
)

// The programs' own sign-ins on this machine (Claude Code's ~/.claude,
// Codex's home, Antigravity's and Gemini CLI's, Grok Build's, an
// editor's Copilot) are the user's own logins: the pool reads them beside
// the homes Paddock signs in to but uses them only when put in. Status
// names them, says when the person signed in there changed, and a setting
// puts them in the pool.

// OwnLogin is a program's own sign-in as the pool sees it.
type OwnLogin struct {
	Provider string `json:"provider"`
	Kind     string `json:"kind"`
	// Account is the pool account signed in there ("" signed out), and
	// Label who it is.
	Account string `json:"account,omitempty"`
	Label   string `json:"label,omitempty"`
	// Pooled: in the pool (the default); off, the pool does not use it.
	Pooled bool `json:"pooled"`
	// Was is who was signed in there before Changed ("" signed out), told
	// for a day after the change: a /login elsewhere changes the pool.
	Was     string    `json:"was,omitempty"`
	Changed time.Time `json:"changed,omitzero"`
}

// ownNoticeFor is how long a change of person at an own sign-in is told.
const ownNoticeFor = 24 * time.Hour

func (g *Gateway) ownLogins() []OwnLogin {
	var out []OwnLogin
	for _, p := range g.provs() {
		o, ok := p.(providers.OwnHomer)
		if !ok {
			continue
		}
		h, ok := o.OwnHome()
		if !ok {
			continue
		}
		ol := OwnLogin{Provider: p.ID(), Kind: p.Kind(), Account: h.Account, Label: h.Label, Pooled: h.Pooled}
		if !h.Changed.IsZero() && time.Since(h.Changed) < ownNoticeFor {
			ol.Was, ol.Changed = h.Was, h.Changed
		}
		out = append(out, ol)
	}
	return out
}

// putOwnLogin puts a program's own sign-in in the pool or keeps it out
// (PUT /paddock/accounts/own {"kind": "claude", "pooled": true}), kept
// in gateway.json's "own_logins".
func (g *Gateway) putOwnLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind   string `json:"kind"`
		Pooled *bool  `json:"pooled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Kind == "" || req.Pooled == nil {
		http.Error(w, `{"kind": "...", "pooled": true|false} is needed`, http.StatusBadRequest)
		return
	}
	var found []providers.OwnHomer
	var joined []providers.Provider
	for _, p := range g.provs() {
		if o, ok := p.(providers.OwnHomer); ok && p.Kind() == req.Kind {
			found, joined = append(found, o), append(joined, p)
		}
	}
	if len(found) == 0 {
		http.Error(w, "no "+req.Kind+" subscription reads an own sign-in", http.StatusNotFound)
		return
	}
	g.smu.Lock()
	all := maps.Clone(g.cfg.OwnLogins)
	if all == nil {
		all = map[string]bool{}
	}
	// In is the default (one list of accounts), so in is no entry; out
	// must be written down.
	if *req.Pooled {
		delete(all, req.Kind)
	} else {
		all[req.Kind] = false
	}
	g.cfg.OwnLogins = all
	g.smu.Unlock()
	if p := SettingsPath(); p != "" {
		if err := setJSONKey(p, "own_logins", all); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	for _, o := range found {
		o.SetOwnPooled(*req.Pooled)
	}
	g.adopt()
	if *req.Pooled {
		// Its windows show now, not at the next poll (up to 5 minutes).
		pollJoined(g, joined)
	}
	g.poolChanged()
	g.log.Info("own sign-in in the pool", "kind", req.Kind, "pooled", *req.Pooled, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"kind": req.Kind, "pooled": *req.Pooled})
}

// pollJoined reads the usage of the providers whose own sign-in just
// joined the pool, in the background (a test's to replace).
var pollJoined = func(g *Gateway, ps []providers.Provider) {
	go g.pollUsageOf(context.Background(), ps)
}

// OwnLoginOut is said when no account in the pool serves a request but a
// program's own login on this machine that could is kept out of it.
const OwnLoginOut = "This machine's own login for it is kept out of the pool: add it on the Quotas page."

// NoAccount is said when no account in the pool serves a request and no
// login on this machine that could is kept out of it either: nothing goes
// to the program's own sign-in instead (0.0.23: no silent direct way).
const NoAccount = "No account in the pool serves it: add one on the Quotas page, or put this machine's own login in the pool there."

// noAccount: no provider of targets has an account in the pool.
func noAccount(targets []Target) bool {
	for _, t := range targets {
		if len(t.Provider.Accounts()) > len(lackingModel(t)) {
			return false
		}
	}
	return len(targets) > 0
}

// ownLoginOut: no account of targets is in the pool, and one of their
// providers has an own login, signed in, kept out.
func ownLoginOut(targets []Target) bool {
	for _, t := range targets {
		if len(t.Provider.Accounts()) > 0 {
			return false
		}
	}
	for _, t := range targets {
		if o, ok := t.Provider.(providers.OwnHomer); ok {
			if h, ok := o.OwnHome(); ok && !h.Pooled && h.Account != "" {
				return true
			}
		}
	}
	return false
}
