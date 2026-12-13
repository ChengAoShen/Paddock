package gateway

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"paddock/internal/config"
)

// The person's own settings for single accounts (config.AccountPrefs),
// kept in gateway.json's "accounts" by "provider/account" id:
//
//   - Paused: plan() leaves the account out before anything else looks at
//     it, so it sets no "try again at" time, and a conversation stuck to
//     it moves on (stickiness only picks among the seats left). Its usage
//     is still read and shown.
//   - Priority: after the strategy, the ranking and the fallbacks are
//     ordered, the seats of one target (one provider and model) are
//     partitioned stably, "first" ones before the rest and "last" ones
//     after. Targets keep their places: a group's model order and an
//     automatic ranking are never changed by it. Stickiness still wins.
//   - Renews: a date shown on the Quotas page; routing does not read it.

// acctKey is an account's key in the settings.
func acctKey(provider, account string) string { return provider + "/" + account }

// prefsOf is the settings of provider's account.
func (g *Gateway) prefsOf(provider, account string) config.AccountPrefs {
	g.smu.RLock()
	defer g.smu.RUnlock()
	return g.cfg.Accounts[acctKey(provider, account)]
}

// priorityRank is where a priority sorts: first, normal, last.
func priorityRank(p string) int {
	switch p {
	case "first":
		return 0
	case "last":
		return 2
	}
	return 1
}

// byPriority partitions the seats of each target by their accounts'
// priority, stably, keeping every target's seats where that target's
// seats were: the positions a target held are refilled with its seats in
// priority order.
func (g *Gateway) byPriority(seats []seat) []seat {
	if len(seats) < 2 {
		return seats
	}
	g.smu.RLock()
	set := len(g.cfg.Accounts) > 0
	g.smu.RUnlock()
	if !set {
		return seats
	}
	pos := map[int][]int{} // target index -> its positions in seats
	for i, s := range seats {
		pos[s.ti] = append(pos[s.ti], i)
	}
	out := slices.Clone(seats)
	for _, at := range pos {
		mine := make([]seat, len(at))
		for j, i := range at {
			mine[j] = seats[i]
		}
		slices.SortStableFunc(mine, func(a, b seat) int {
			return priorityRank(g.prefsOf(a.t.Provider.ID(), a.a.ID).Priority) - priorityRank(g.prefsOf(b.t.Provider.ID(), b.a.ID).Priority)
		})
		for j, i := range at {
			out[i] = mine[j]
		}
	}
	return out
}

// putAccountPrefs sets one account's settings (PUT /paddock/settings
// {"account": "provider/account", "prefs": {...}}); zero prefs remove
// its entry.
func (g *Gateway) putAccountPrefs(w http.ResponseWriter, id string, prefs config.AccountPrefs) {
	if err := prefs.Valid(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	if !g.hasAccount(id) {
		http.Error(w, "no account "+id, http.StatusNotFound)
		return
	}
	all := g.cloneAccountPrefs()
	if prefs.Zero() {
		delete(all, id)
	} else {
		all[id] = prefs
	}
	if err := g.saveAccountPrefsLocked(all); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"account": id, "prefs": prefs})
}

func (g *Gateway) cloneAccountPrefs() map[string]config.AccountPrefs {
	g.smu.RLock()
	defer g.smu.RUnlock()
	all := make(map[string]config.AccountPrefs, len(g.cfg.Accounts))
	maps.Copy(all, g.cfg.Accounts)
	return all
}

// saveAccountPrefsLocked persists the settings before replacing the live copy.
// The caller holds settingsFileMu.
func (g *Gateway) saveAccountPrefsLocked(all map[string]config.AccountPrefs) error {
	if path := SettingsPath(); path != "" {
		if err := setJSONKeyLocked(path, "accounts", all); err != nil {
			return err
		}
	}
	g.smu.Lock()
	g.cfg.Accounts = all
	g.smu.Unlock()
	return nil
}

func (g *Gateway) dropAccountPrefsLocked(provider, account string) error {
	all := g.cloneAccountPrefs()
	before := len(all)
	if account == "" {
		maps.DeleteFunc(all, func(id string, _ config.AccountPrefs) bool {
			return strings.HasPrefix(id, provider+"/")
		})
	} else {
		delete(all, acctKey(provider, account))
	}
	if len(all) == before {
		return nil
	}
	return g.saveAccountPrefsLocked(all)
}

// hasAccount: id ("provider/account") is an account of the pool now.
func (g *Gateway) hasAccount(id string) bool {
	for _, p := range g.provs() {
		for _, a := range p.Accounts() {
			if acctKey(p.ID(), a.ID) == id {
				return true
			}
		}
	}
	return false
}

// pausedAccounts returns the account IDs when every candidate account is paused.
func (g *Gateway) pausedAccounts(targets []Target) []string {
	seen := map[string]bool{}
	var ids []string
	for _, t := range targets {
		provider := t.Provider.ID()
		for _, a := range t.Provider.Accounts() {
			if !g.prefsOf(provider, a.ID).Paused {
				return nil
			}
			id := acctKey(provider, a.ID)
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return ids
}
