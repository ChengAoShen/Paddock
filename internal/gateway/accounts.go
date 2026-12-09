package gateway

import (
	"encoding/json"
	"maps"
	"net/http"
	"time"

	"paddock/internal/providers"
)

// The agents' own default sign-ins (Claude Code's ~/.claude, Codex's
// home) are the user's own logins: the pool reads them beside the homes
// Paddock signs in to. Status names them, says when the person signed in
// there changed, and a setting keeps them out of the pool.

// OwnLogin is an agent's own default sign-in as the pool sees it.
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

// putOwnLogin puts an agent's own sign-in in the pool or keeps it out
// (PUT /paddock/accounts/own {"kind": "claude", "pooled": false}), kept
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
	for _, p := range g.provs() {
		if o, ok := p.(providers.OwnHomer); ok && p.Kind() == req.Kind {
			found = append(found, o)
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
	g.log.Info("own sign-in in the pool", "kind", req.Kind, "pooled", *req.Pooled, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"kind": req.Kind, "pooled": *req.Pooled})
}
