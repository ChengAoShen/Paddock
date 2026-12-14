package client

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// OwnLogin is a program's own sign-in on the Hub's machine (Claude Code's,
// Codex's, Antigravity's...: the user's own login) as its pool sees it (GET /paddock/status's
// own_logins, internal/gateway.OwnLogin).
type OwnLogin struct {
	Provider string `json:"provider"`
	Kind     string `json:"kind"`
	// Account is the pool account signed in there ("provider/id"), ""
	// signed out; Label is who it is.
	Account string `json:"account,omitempty"`
	Label   string `json:"label,omitempty"`
	// Pooled: in the pool; false when kept out by the setting.
	Pooled bool `json:"pooled"`
	// Was is who was signed in there before Changed ("" signed out), told
	// for a day after the change.
	Was     string    `json:"was,omitempty"`
	Changed time.Time `json:"changed,omitzero"`
}

// gwOwnLogin is the gateway's own_logins entry.
type gwOwnLogin struct {
	Provider string    `json:"provider"`
	Kind     string    `json:"kind"`
	Account  string    `json:"account,omitempty"`
	Label    string    `json:"label,omitempty"`
	Pooled   bool      `json:"pooled"`
	Was      string    `json:"was,omitempty"`
	Changed  time.Time `json:"changed,omitzero"`
}

// ownLogins turns the gateway's own_logins into the workspace's.
func (s *GatewayStatus) ownLogins() []OwnLogin {
	var out []OwnLogin
	for _, o := range s.OwnLogins {
		ol := OwnLogin{Provider: o.Provider, Kind: o.Kind, Label: o.Label, Pooled: o.Pooled, Was: o.Was, Changed: o.Changed}
		if o.Account != "" {
			ol.Account = o.Provider + "/" + o.Account
		}
		out = append(out, ol)
	}
	return out
}

func (l *Live) SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error {
	return l.gw(ctx, http.MethodPut, "/paddock/accounts/own", map[string]any{"kind": kind, "pooled": pooled})
}

// SetOwnLoginPooled puts the own login in or out as the Hub does: in, its
// account is in the pool (an empty one the first time); out, it is not.
func (m *Mock) SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error {
	m.mu.Lock()
	w := &m.st.ws
	i := slices.IndexFunc(w.OwnLogins, func(o OwnLogin) bool { return o.Kind == kind })
	if i >= 0 && w.OwnLogins[i].Pooled != pooled {
		w.OwnLogins = slices.Clone(w.OwnLogins) // a workspace handed out keeps what it was
		o := &w.OwnLogins[i]
		o.Pooled = pooled
		at := slices.IndexFunc(w.Accounts, func(a Account) bool { return a.ID == o.Account })
		switch {
		case !pooled && at >= 0:
			if m.st.ownOut == nil {
				m.st.ownOut = map[string]Account{}
			}
			m.st.ownOut[o.Account] = w.Accounts[at]
			w.Accounts = slices.Delete(slices.Clone(w.Accounts), at, at+1)
		case pooled && at < 0:
			a := Account{ID: o.Account, Provider: o.Provider, Kind: o.Kind, Label: o.Label, Icon: IconFor(o.Provider, o.Kind),
				Category: "subscription", Own: true}
			if kept, ok := m.st.ownOut[o.Account]; ok {
				a = kept
			}
			w.Accounts = append(slices.Clip(w.Accounts), a)
		}
	}
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}

// SetAccountPrefs in the sample: the account's settings change in place.
func (m *Mock) SetAccountPrefs(ctx context.Context, id string, prefs AccountPrefs) error {
	m.mu.Lock()
	w := &m.st.ws
	i := slices.IndexFunc(w.Accounts, func(a Account) bool { return a.ID == id })
	if i < 0 {
		m.mu.Unlock()
		return fmt.Errorf("no account %s", id)
	}
	w.Accounts = slices.Clone(w.Accounts) // a workspace handed out keeps what it was
	a := &w.Accounts[i]
	a.Paused, a.PausedUntil, a.Priority, a.Renews = prefs.Paused, prefs.PausedUntil, prefs.Priority, prefs.Renews
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}
