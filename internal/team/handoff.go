package team

import (
	"sort"

	"paddock/internal/store"
)

// Closed is agentd.Closer: a session handed off is not resumed or prompted
// again (its work goes on in the session that took it over).
func (h *Hub) Closed(id string) error {
	x, err := h.db.Session(id)
	if err != nil {
		return nil
	}
	return h.handedOff(x)
}

// tidyHandoffs brings hand-offs recorded before 0.0.7 to one current
// session plus history. Then the new session was put under the old one
// (Parent = old, Role = old's), and a session handed off could be handed
// off again: a team could have several leads (the old one, and two that
// took its work). Each such family becomes: its most recently active
// session (one not handed off, the team's lead on a tie) in the place of
// the family's first, every other one hand-off history (handed_off,
// RoleHistory) below the one that took its work over, or below the current
// one for a second successor; teammates of any of them move under the
// current one, and the team's lead is it. Run on every start: a store
// already tidied has no such family, so it changes nothing.
func (h *Hub) tidyHandoffs() {
	all, err := h.db.AllSessions()
	if err != nil {
		return
	}
	byID := map[string]store.Session{}
	for _, x := range all {
		byID[x.ID] = x
	}
	// An edge of the old shape: y took over x and sits under it.
	took := func(x, y store.Session) bool {
		return y.Origin == "handoff" && y.Parent == x.ID && x.Status == "handed_off" && x.Role != RoleHistory && x.Parent != y.ID
	}
	succ := map[string][]store.Session{}
	pred := map[string]string{}
	for _, y := range all {
		if x, ok := byID[y.Parent]; ok && took(x, y) {
			succ[x.ID] = append(succ[x.ID], y)
			pred[y.ID] = x.ID
		}
	}
	leads := map[string]string{}
	if teams, err := h.db.Teams(); err == nil {
		for _, t := range teams {
			leads[t.ID] = t.Lead
		}
	}
	for rootID := range succ {
		if pred[rootID] != "" {
			continue // not the family's first
		}
		root := byID[rootID]
		var family []store.Session
		var walk func(x store.Session)
		walk = func(x store.Session) {
			family = append(family, x)
			for _, y := range succ[x.ID] {
				walk(y)
			}
		}
		walk(root)
		// The current one: a leaf, preferably not handed off, the most
		// recently active; on a tie the team's lead.
		var leaves []store.Session
		for _, x := range family {
			if len(succ[x.ID]) == 0 {
				leaves = append(leaves, x)
			}
		}
		lead := leads[root.Team]
		sort.SliceStable(leaves, func(i, j int) bool {
			a, b := leaves[i], leaves[j]
			if (a.Status == "handed_off") != (b.Status == "handed_off") {
				return b.Status == "handed_off"
			}
			if !a.Updated.Equal(b.Updated) {
				return a.Updated.After(b.Updated)
			}
			return a.ID == lead
		})
		cur := leaves[0]
		// Who took each one's work over: its successor on the way to the
		// current one; the current one for any other.
		next := map[string]string{}
		for id := cur.ID; pred[id] != ""; id = pred[id] {
			next[pred[id]] = id
		}
		in := map[string]bool{}
		for _, x := range family {
			in[x.ID] = true
		}
		role := root.Role
		if role == "" || role == RoleHistory {
			role = cur.Role
		}
		_, _ = h.db.UpdateSession(cur.ID, func(x *store.Session) { x.Parent, x.Role = root.Parent, role })
		for _, m := range family {
			if m.ID == cur.ID {
				continue
			}
			to := next[m.ID]
			if to == "" {
				to = cur.ID
			}
			_, _ = h.db.UpdateSession(m.ID, func(x *store.Session) { x.Status, x.Role, x.Parent = "handed_off", RoleHistory, to })
			if kids, err := h.db.Children(m.ID); err == nil {
				for _, k := range kids {
					if in[k.ID] || !movesWith(k, m) {
						continue
					}
					_, _ = h.db.UpdateSession(k.ID, func(x *store.Session) { x.Parent = cur.ID })
				}
			}
		}
		ids := make([]string, 0, len(family))
		for _, m := range family {
			ids = append(ids, m.ID)
		}
		if err := h.db.JoinSeat(cur.ID, ids); err != nil {
			h.log.Warn("hand-off seat", "current", cur.ID, "err", err)
		}
		if root.Team != "" && in[lead] && lead != cur.ID {
			_, _ = h.db.UpdateTeam(root.Team, func(t *store.Team) { t.Lead = cur.ID })
		}
		h.log.Info("hand-offs tidied", "team", root.Team, "current", cur.ID, "history", len(family)-1)
	}
}

// movesWith reports whether k, a session below old, moves with old's work
// to the session that takes it over: a teammate of old's team it delegated
// to or split off. Not a fork (a branch of old's own conversation), a
// sub-agent or side thread (old's agent's own), nor hand-off history.
func movesWith(k, old store.Session) bool {
	return k.Kind == store.KindAgent && k.Role != RoleHistory && k.Origin != "fork" && old.Team != "" && k.Team == old.Team
}
