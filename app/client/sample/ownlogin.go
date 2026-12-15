package sample

import (
	"context"
	"fmt"
	"slices"

	"paddock/app/client"
)

// SetOwnLoginPooled puts the own login in or out as the Hub does: in, its
// account is in the pool (an empty one the first time); out, it is not.
func (m *Mock) SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error {
	m.mu.Lock()
	w := &m.st.ws
	i := slices.IndexFunc(w.OwnLogins, func(o client.OwnLogin) bool { return o.Kind == kind })
	if i >= 0 && w.OwnLogins[i].Pooled != pooled {
		w.OwnLogins = slices.Clone(w.OwnLogins) // a workspace handed out keeps what it was
		o := &w.OwnLogins[i]
		o.Pooled = pooled
		at := slices.IndexFunc(w.Accounts, func(a client.Account) bool { return a.ID == o.Account })
		switch {
		case !pooled && at >= 0:
			if m.st.ownOut == nil {
				m.st.ownOut = map[string]client.Account{}
			}
			m.st.ownOut[o.Account] = w.Accounts[at]
			w.Accounts = slices.Delete(slices.Clone(w.Accounts), at, at+1)
		case pooled && at < 0:
			a := client.Account{ID: o.Account, Provider: o.Provider, Kind: o.Kind, Label: o.Label, Icon: client.IconFor(o.Provider, o.Kind),
				Category: "subscription", Own: true}
			if kept, ok := m.st.ownOut[o.Account]; ok {
				a = kept
			}
			w.Accounts = append(slices.Clip(w.Accounts), a)
		}
	}
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// SetAccountPrefs in the sample: the account's settings change in place.
func (m *Mock) SetAccountPrefs(ctx context.Context, id string, prefs client.AccountPrefs) error {
	m.mu.Lock()
	w := &m.st.ws
	i := slices.IndexFunc(w.Accounts, func(a client.Account) bool { return a.ID == id })
	if i < 0 {
		m.mu.Unlock()
		return fmt.Errorf("no account %s", id)
	}
	w.Accounts = slices.Clone(w.Accounts) // a workspace handed out keeps what it was
	a := &w.Accounts[i]
	a.Paused, a.PausedUntil, a.Priority, a.Renews = prefs.Paused, prefs.PausedUntil, prefs.Priority, prefs.Renews
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
