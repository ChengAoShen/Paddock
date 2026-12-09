package providers

import (
	"slices"
	"time"
)

// A subscription read from an agent's own sign-in homes (Claude Code's
// CLAUDE_CONFIG_DIRs, Codex's CODEX_HOMEs) pools one account per person,
// not per home: an account is who the vendor says is signed in (Claude's
// account within its organization, ChatGPT's email within its workspace,
// as magpie's sameLogin tells two logins apart), and its id is made of
// that. The same person signed in at two homes is one account with two
// homes; a home whose person changes moves to that person's account, so
// nothing of the one before (requests, windows, rest) goes with it.
//
// Of an account's homes the ones Paddock made come first: a /login
// elsewhere does not change them. The agent's own default home (the
// user's own Claude Code or Codex login) comes last, and can be kept out
// of the pool altogether (SetOwnPooled).

// person is who a home is signed in as.
type person struct {
	key   string // the vendor's identity, never shown
	label string // an email, else the home's name
	plan  string
}

// homeRead reads who home is signed in as: ok false is signed out; an
// error is a file that could not be read just then (being rewritten),
// which leaves the home as it was.
type homeRead func(home string) (p person, ok bool, err error)

// roster is the accounts of one subscription provider and the homes
// each is signed in at. Its provider's lock guards it.
type roster struct {
	kind   string // the ids' namespace: claude, codex
	own    string // the agent's own default home
	ownOut bool   // the own home is kept out of the pool
	legacy func(home string) string
	seat   func(id string) Auth // an account's Auth, which finds its preferred home when used

	homes   []string            // every home, in the order added
	at      map[string]person   // home -> who is signed in there
	accts   []*Account          // the pool's accounts now, in order
	byID    map[string]*Account // every account seen, by id: one that comes back keeps its state
	homesOf map[string][]string // account id -> its homes, preferred first

	ownNow   OwnHome // who the own home is signed in as
	ownKnown bool
}

func newRoster(kind, own string, legacy func(string) string, seat func(string) Auth) roster {
	return roster{kind: kind, own: own, legacy: legacy, seat: seat, at: map[string]person{}, byID: map[string]*Account{},
		homesOf: map[string][]string{}}
}

// AccountID is the pool's id of the account kind's identity key names.
func AccountID(kind, key string) string { return shortHash(kind + "-account\x00" + key) }

// add notes homes not known yet; it returns them.
func (r *roster) add(homes []string) []string {
	var fresh []string
	for _, h := range homes {
		if !slices.Contains(r.homes, h) {
			r.homes = append(r.homes, h)
			fresh = append(fresh, h)
		}
	}
	return fresh
}

// read reads again who homes are signed in as.
func (r *roster) read(homes []string, rd homeRead) {
	for _, h := range homes {
		p, ok, err := rd(h)
		switch {
		case err != nil: // as it was
		case ok:
			r.at[h] = p
		default:
			delete(r.at, h)
		}
	}
}

// drop forgets homes.
func (r *roster) drop(homes []string) {
	r.homes = slices.DeleteFunc(r.homes, func(h string) bool { return slices.Contains(homes, h) })
	for _, h := range homes {
		delete(r.at, h)
	}
}

// person is who account id is, as its preferred home says.
func (r *roster) person(id string) (person, string, bool) {
	hs := r.homesOf[id]
	if len(hs) == 0 {
		return person{}, "", false
	}
	return r.at[hs[0]], hs[0], true
}

// rebuild makes the accounts again from who each home is signed in as.
// It reports whether the pool changed and how many accounts joined it.
func (r *roster) rebuild() (changed bool, added int) {
	pref := make([]string, 0, len(r.homes))
	for _, h := range r.homes {
		if h != r.own {
			pref = append(pref, h)
		}
	}
	if slices.Contains(r.homes, r.own) && !r.ownOut {
		pref = append(pref, r.own)
	}
	homesOf := map[string][]string{}
	var ids []string
	for _, h := range pref {
		p, ok := r.at[h]
		if !ok {
			continue
		}
		id := AccountID(r.kind, p.key)
		if _, seen := homesOf[id]; !seen {
			ids = append(ids, id)
		}
		homesOf[id] = append(homesOf[id], h)
	}
	// Accounts still here keep their places; new ones come after.
	accts := make([]*Account, 0, len(ids))
	for _, a := range r.accts {
		if _, ok := homesOf[a.ID]; ok {
			accts = append(accts, a)
		} else {
			changed = true
		}
	}
	for _, id := range ids {
		if slices.ContainsFunc(accts, func(a *Account) bool { return a.ID == id }) {
			continue
		}
		p := r.at[homesOf[id][0]]
		a := r.byID[id]
		if a == nil {
			a = newAccount(id, p.label, r.seat(id))
			r.byID[id] = a
		}
		accts = append(accts, a)
		added++
		changed = true
	}
	for _, a := range accts {
		hs := homesOf[a.ID]
		a.SetPlan(r.at[hs[0]].plan)
		var old []string
		for _, h := range hs {
			old = append(old, r.legacy(h))
		}
		a.setLegacy(old)
		if !slices.Equal(hs, r.homesOf[a.ID]) {
			changed = true
		}
	}
	r.accts, r.homesOf = accts, homesOf
	r.noteOwn()
	return changed, added
}

// noteOwn follows who the own home is signed in as, noting a change.
func (r *roster) noteOwn() {
	if !slices.Contains(r.homes, r.own) {
		return
	}
	now := OwnHome{Home: r.own, Was: r.ownNow.Was, WasAccount: r.ownNow.WasAccount, Changed: r.ownNow.Changed}
	if p, ok := r.at[r.own]; ok {
		now.Account, now.Label = AccountID(r.kind, p.key), p.label
	}
	if r.ownKnown && now.Account != r.ownNow.Account {
		now.Was, now.WasAccount, now.Changed = r.ownNow.Label, r.ownNow.Account, time.Now()
	}
	r.ownNow, r.ownKnown = now, true
}

// ownHome is the own home as the pool sees it; false when the provider
// does not read it.
func (r *roster) ownHome() (OwnHome, bool) {
	if !slices.Contains(r.homes, r.own) {
		return OwnHome{}, false
	}
	o := r.ownNow
	o.Pooled = !r.ownOut
	return o, true
}

// restoreOwn compares who the own home was signed in as when the gateway
// last saved (saved) with who it is now: a change while Paddock was not
// running is noted as one seen now; none keeps the change noted before.
func (r *roster) restoreOwn(saved OwnHome) {
	if !r.ownKnown || saved.Home != r.own {
		return
	}
	if saved.Account != r.ownNow.Account {
		r.ownNow.Was, r.ownNow.WasAccount, r.ownNow.Changed = saved.Label, saved.Account, time.Now()
		return
	}
	r.ownNow.Was, r.ownNow.WasAccount, r.ownNow.Changed = saved.Was, saved.WasAccount, saved.Changed
}

// isOwn: account id is signed in at the own home, in the pool.
func (r *roster) isOwn(id string) bool {
	return !r.ownOut && slices.Contains(r.homesOf[id], r.own)
}

// remove drops account id's homes but the own one; it returns them,
// preferred first.
func (r *roster) remove(id string) ([]string, bool) {
	hs, ok := r.homesOf[id]
	if !ok {
		return nil, false
	}
	gone := slices.DeleteFunc(slices.Clone(hs), func(h string) bool { return h == r.own })
	r.drop(gone)
	r.rebuild()
	return gone, true
}

// OwnHome is an agent's own default sign-in (Claude Code's ~/.claude,
// Codex's home) as the pool sees it: who it is signed in as, whether it
// is in the pool, and the last change of person there.
type OwnHome struct {
	Home    string `json:"home"`
	Account string `json:"account,omitempty"` // the pool's id of who is signed in there; "" signed out
	Label   string `json:"label,omitempty"`
	Pooled  bool   `json:"pooled"`
	// Was is who it was signed in as before Changed ("" signed out).
	Was        string    `json:"was,omitempty"`
	WasAccount string    `json:"was_account,omitempty"`
	Changed    time.Time `json:"changed,omitzero"`
}

// OwnHomer is a subscription provider that reads the agent's own default
// sign-in, which can be kept out of the pool.
type OwnHomer interface {
	OwnHome() (OwnHome, bool)
	// SetOwnPooled puts the own sign-in in the pool or keeps it out.
	SetOwnPooled(on bool)
	// RestoreOwn is the own sign-in as last saved, to note a change of
	// person while Paddock was not running.
	RestoreOwn(saved OwnHome)
}
