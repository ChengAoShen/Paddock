package client

import (
	"context"
	"net/http"
	"slices"
	"time"
)

// OwnLogin is an agent's own default sign-in (Claude Code's, Codex's: the
// user's own login) as the Hub's pool sees it (GET /paddock/status's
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

// OwnLoginSetter puts an agent's own sign-in in the pool or keeps it out.
type OwnLoginSetter interface {
	SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error
}

var _ OwnLoginSetter = (*Live)(nil)

func (l *Live) SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error {
	return l.gw(ctx, http.MethodPut, "/paddock/accounts/own", map[string]any{"kind": kind, "pooled": pooled})
}

var _ OwnLoginSetter = (*Mock)(nil)

func (m *Mock) SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error {
	m.mu.Lock()
	i := slices.IndexFunc(m.st.ws.OwnLogins, func(o OwnLogin) bool { return o.Kind == kind })
	if i >= 0 {
		m.st.ws.OwnLogins[i].Pooled = pooled
	}
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}
