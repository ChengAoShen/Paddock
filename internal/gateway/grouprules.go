package gateway

// A group's own rules beyond its strategy (the Routing page's drawer,
// SPEC §7):
//
//   - Seats: candidates as model + account. A model listed with accounts
//     is served, in this group, by those accounts only; candidates are
//     tried in the order listed where the strategy keeps an order
//     (order, rotate) and break ties otherwise.
//   - SwitchBelow / SwitchAfter: when to move on to the next candidate.
//     An account with less than SwitchBelow % of its allowance left, or
//     SwitchAfter errors in a row, goes behind the group's other members
//     (still before its Fallback, which is for when members cannot serve
//     at all), and a conversation stuck to it moves on.
//   - DefaultFor: a request for group/auto ("let Paddock pick") from a
//     team's lead, from its other members, or a title / summary request
//     goes to the group that is the default for it. A model or another
//     group asked for by name is never changed.

import (
	"net/http"
	"slices"
	"strings"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/pricing"
)

// Why a group's rules moved an account (TrySeat.Moved), or left it out
// (TrySeat.Skip).
const (
	SkipNotListed = "not_listed" // the group lists other accounts of the model
	MovedLow      = "low"        // less allowance left than SwitchBelow
	MovedErrors   = "errors"     // SwitchAfter errors in a row
)

// checkGroupRules validates and tidies gr's rules (checkGroup).
func (g *Gateway) checkGroupRules(gr *config.Group) error {
	if gr.SwitchBelow < 0 || gr.SwitchBelow > 99 {
		return bad("switch below is a percent from 0 to 99")
	}
	if gr.SwitchAfter < 0 || gr.SwitchAfter > 50 {
		return bad("switch after is from 0 to 50 errors")
	}
	var roles []string
	for _, r := range gr.DefaultFor {
		if !slices.Contains(config.DefaultRoles, r) {
			return bad("a group is the default for lead, teammates or titles, not %s", r)
		}
		if !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	gr.DefaultFor = roles
	if len(gr.Seats) == 0 {
		gr.Seats = nil
		return nil
	}
	if gr.Tiers != nil || gr.Auto || IsAutomatic(gr.ID) {
		return bad("only a group of members lists candidates with accounts")
	}
	var seats []config.GroupSeat
	var refs []string
	for _, s := range gr.Seats {
		s.Ref, s.Account = strings.TrimSpace(s.Ref), strings.TrimSpace(s.Account)
		if s.Ref == "" {
			continue
		}
		if s.Account != "" {
			pid, _, _ := strings.Cut(s.Ref, "/")
			if strings.HasPrefix(s.Ref, "group/") {
				return bad("%s is a group: its candidates choose their own accounts", s.Ref)
			}
			if !g.hasAccount(acctKey(pid, s.Account)) {
				return bad("no account %s of %s", s.Account, pid)
			}
		}
		if slices.Contains(seats, s) {
			continue
		}
		seats = append(seats, s)
		refs = append(refs, s.Ref)
	}
	gr.Seats = seats
	gr.Models = dedupe(refs)
	return nil
}

// rulesGroup is the configured group whose rules route in, if any: the
// group asked for, or the tier's group it was routed as.
func (g *Gateway) rulesGroup(in *inbound) (config.Group, bool) {
	id, ok := strings.CutPrefix(g.unalias(in.routeAs()), "group/")
	if !ok {
		return config.Group{}, false
	}
	gr, ok := g.configured(id)
	if !ok || (len(gr.Seats) == 0 && gr.SwitchBelow == 0 && gr.SwitchAfter == 0) {
		return config.Group{}, false
	}
	return gr, true
}

// seatRank is where gr's candidates put an account of target t: the
// first seat naming it (its account, or the model with no account), and
// whether the group lets the account serve at all.
func seatRank(gr config.Group, t Target, account string) (int, bool) {
	ref, listed := t.String(), false
	for i, s := range gr.Seats {
		if s.Ref != ref {
			continue
		}
		listed = true
		if s.Account == "" || s.Account == account {
			return i, true
		}
	}
	if listed {
		return 0, false // its model is listed, with other accounts
	}
	return -1, true // reached through a group the candidates name
}

// pickSeats keeps the seats gr's candidates allow, in the candidates'
// order (stable: seats a nested group brought stay after the seat
// before them), and marks the others SkipNotListed.
func pickSeats(gr config.Group, seats []seat, skip func(seat, string)) []seat {
	if len(gr.Seats) == 0 {
		return seats
	}
	type ranked struct {
		s seat
		r int
	}
	var rs []ranked
	last := 0
	for _, s := range seats {
		r, ok := seatRank(gr, s.t, s.a.ID)
		if !ok {
			skip(s, SkipNotListed)
			continue
		}
		if r < 0 {
			r = last
		}
		last = r
		rs = append(rs, ranked{s, r})
	}
	slices.SortStableFunc(rs, func(a, b ranked) int { return a.r - b.r })
	out := make([]seat, len(rs))
	for i, r := range rs {
		out[i] = r.s
	}
	return out
}

// movedBy is why gr's thresholds move seat s back, or "".
func movedBy(gr config.Group, s seat) string {
	if gr.SwitchBelow > 0 {
		if used, _ := s.a.State.UsedFor(s.t.Model); used >= 0 && 100-used < float64(gr.SwitchBelow) {
			return MovedLow
		}
	}
	if gr.SwitchAfter > 0 && s.a.State.FailStreak(pool.Now()) >= gr.SwitchAfter {
		return MovedErrors
	}
	return ""
}

// moveBack puts the seats gr's thresholds move back behind the group's
// other members, before its fallbacks, keeping each part's order. It
// returns why each moved, by seatKey.
func moveBack(gr config.Group, seats []seat) ([]seat, map[string]string) {
	if gr.SwitchBelow == 0 && gr.SwitchAfter == 0 {
		return seats, nil
	}
	why := map[string]string{}
	var ok, back, fb []seat
	for _, s := range seats {
		switch m := movedBy(gr, s); {
		case s.t.fallback:
			fb = append(fb, s)
		case m != "":
			why[seatKey(s.t, s.a)] = m
			back = append(back, s)
		default:
			ok = append(ok, s)
		}
	}
	if len(back) == 0 {
		return seats, nil
	}
	return append(append(ok, back...), fb...), why
}

// ListPrice is the seat's model's list price, USD per million tokens in
// and out (pool.Priced); -1 when unpriced.
func (s seat) ListPrice() float64 { return s.price }

// listPrice is model's list price for seat.price.
func listPrice(t *pricing.Table, model string) float64 {
	if t == nil {
		return -1
	}
	usd, ok := t.Cost(model, pricing.Tokens{Input: 1_000_000, Output: 1_000_000})
	if !ok {
		return -1
	}
	return usd
}

// ---- who a group is the default for ----

// roleOf is the role of the request's caller, for DefaultFor: the
// x-paddock-role header (lead, teammates, titles), else the Hub's
// answer for its Paddock session (SetRoleOf).
func (g *Gateway) roleOf(r *http.Request, in *inbound) string {
	if r != nil {
		if v := strings.ToLower(strings.TrimSpace(r.Header.Get("x-paddock-role"))); slices.Contains(config.DefaultRoles, v) {
			return v
		}
	}
	if f, _ := g.roleHook.Load().(func(string) string); f != nil && in.paddock != "" {
		return f(in.paddock)
	}
	return ""
}

// SetRoleOf tells the gateway how to learn a Paddock session's role in its
// team (config.DefaultLead, config.DefaultTeammates or ""), for groups'
// DefaultFor.
func (g *Gateway) SetRoleOf(f func(session string) string) { g.roleHook.Store(f) }

// defaultGroup is the configured group that is the default for role.
func (g *Gateway) defaultGroup(role string) (string, bool) {
	if role == "" {
		return "", false
	}
	g.gmu.RLock()
	defer g.gmu.RUnlock()
	ids := make([]string, 0, len(g.groups))
	for id := range g.groups {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if slices.Contains(g.groups[id].DefaultFor, role) {
			return id, true
		}
	}
	return "", false
}

// applyDefault sends a request for group/auto to the group that is the
// default for its caller: a title or summary request to the titles
// group, else the lead's or teammates' group. role is the caller's
// (roleOf); it reports the role used, or "".
func (g *Gateway) applyDefault(in *inbound, role string) string {
	if g.unalias(in.model) != "group/"+AutoGroup {
		return ""
	}
	if in.background || role == config.DefaultTitles {
		if id, ok := g.defaultGroup(config.DefaultTitles); ok {
			in.defaulted, in.model = config.DefaultTitles, "group/"+id
			return config.DefaultTitles
		}
		if role == config.DefaultTitles {
			return ""
		}
	}
	if id, ok := g.defaultGroup(role); ok {
		in.defaulted, in.model = role, "group/"+id
		return role
	}
	return ""
}

// onlyDefault takes the roles group id is now the default for away from
// every other group (one group at most is the default for each).
func onlyDefault(gs []config.Group, keep config.Group) []config.Group {
	if len(keep.DefaultFor) == 0 {
		return gs
	}
	out := slices.Clone(gs)
	for i, gr := range out {
		if gr.ID == keep.ID || len(gr.DefaultFor) == 0 {
			continue
		}
		gr.DefaultFor = slices.DeleteFunc(slices.Clone(gr.DefaultFor), func(r string) bool { return slices.Contains(keep.DefaultFor, r) })
		if len(gr.DefaultFor) == 0 {
			gr.DefaultFor = nil
		}
		out[i] = gr
	}
	return out
}

// dropSeatsOf removes account (every account of provider when "") from
// the groups' candidates, in gateway.json and in force: a removed account
// leaves no entry behind. A candidate held to a removed account goes with
// it, and so does its model when no other candidate names it: the group
// never widens to accounts the person left out (another account of that
// model may be one they keep off this group, a paid key say). A group left
// with no account named keeps its remaining models, any account of them.
// The caller holds settingsFileMu.
func (g *Gateway) dropSeatsOf(provider, account string) error {
	gone := func(s config.GroupSeat) bool {
		pid, _, _ := strings.Cut(s.Ref, "/")
		return s.Account != "" && pid == provider && (account == "" || s.Account == account)
	}
	if !slices.ContainsFunc(g.groupList(), func(gr config.Group) bool { return slices.ContainsFunc(gr.Seats, gone) }) {
		return nil // nothing names it: gateway.json is left as it is
	}
	return g.saveGroupsLocked(func(gs []config.Group) ([]config.Group, error) {
		out := slices.Clone(gs)
		for i, gr := range out {
			if !slices.ContainsFunc(gr.Seats, gone) {
				continue
			}
			var seats []config.GroupSeat
			var refs []string
			for _, s := range gr.Seats {
				if gone(s) || slices.Contains(seats, s) {
					continue
				}
				seats = append(seats, s)
				refs = append(refs, s.Ref)
			}
			gr.Seats, gr.Models = seats, dedupe(refs)
			if gr.Models == nil {
				gr.Models = []string{}
			}
			if !slices.ContainsFunc(seats, func(x config.GroupSeat) bool { return x.Account != "" }) {
				gr.Seats = nil // nothing left to say which accounts: its models, any account
			}
			out[i] = gr
		}
		return out, nil
	})
}

// dropGoneLocked removes from gateway.json what names an account of
// provider that is no longer in the pool (its key replaced by one): its
// settings and its groups' candidates. The caller holds settingsFileMu.
func (g *Gateway) dropGoneLocked(provider string) error {
	var gone []string
	for id := range g.cloneAccountPrefs() {
		if pid, acct, _ := strings.Cut(id, "/"); pid == provider && !g.hasAccount(id) {
			gone = append(gone, acct)
		}
	}
	for _, gr := range g.groupList() {
		for _, s := range gr.Seats {
			if pid, _, _ := strings.Cut(s.Ref, "/"); pid == provider && s.Account != "" && !g.hasAccount(acctKey(pid, s.Account)) && !slices.Contains(gone, s.Account) {
				gone = append(gone, s.Account)
			}
		}
	}
	for _, acct := range gone {
		if err := g.dropAccountPrefsLocked(provider, acct); err != nil {
			return err
		}
		if err := g.dropSeatsOf(provider, acct); err != nil {
			return err
		}
	}
	return nil
}
