package client

import (
	"fmt"
	"slices"
	"time"
)

// accountSwitches reads the gateway's routing log for session id: the
// account that answered it last, and a notice where it moved from one
// account (or model) to another, placed among items by time.
func accountSwitches(routes []gwRoute, id string, items []Item) (string, []Item) {
	var mine []gwRoute
	for i := len(routes) - 1; i >= 0; i-- { // the log is newest first
		r := routes[i]
		if r.Session == id && r.Status < 400 && (r.Account != "" || r.Provider != "") {
			mine = append(mine, r)
		}
	}
	if len(mine) == 0 {
		return "", items
	}
	label := func(r gwRoute) string {
		if r.Own {
			return Zh(ownSignIn)
		}
		if r.Account == "" {
			return r.Provider
		}
		return r.Provider + " · " + r.Account
	}
	insert := func(n Item) {
		at, _ := slices.BinarySearchFunc(items, n.Time, func(it Item, t time.Time) int { return it.Time.Compare(t) })
		items = slices.Insert(items, at, n)
	}
	for i := range mine {
		cur := mine[i]
		// what the account did otherwise than asked (a 1M context or fast
		// mode its plan lacks), said once while it stays the same
		if len(cur.Notices) > 0 && (i == 0 || !slices.Equal(cur.Notices, mine[i-1].Notices)) {
			for j, s := range cur.Notices {
				insert(Item{ID: fmt.Sprintf("pn%d-%d", cur.Time.UnixNano(), j), Kind: "notice", Time: cur.Time, Text: s})
			}
		}
		// The request before in the same tier: a difficulty-routed group
		// sends a light request (a title) to one account and the work to
		// another, which is the tiers, not a switch of account.
		// Nor is a request for another model than before: the person
		// switched the model (fakeq/fake-1 after claude-opus-5-5 was said
		// as "Switched account … (your account order)").
		// Nor are two streams of one session: the main conversation and a
		// sub-agent (AgentSession) each stay on their own account for their
		// prompt cache, and took turns, which read as a switch at every
		// request. A gateway that says why (Why) names a real switch
		// (SwitchedFrom); a request kept on its account is none.
		if cur.Why != "" && cur.SwitchedFrom == "" {
			continue
		}
		j := i - 1
		for j >= 0 && (mine[j].Model != cur.Model || mine[j].AgentSession != cur.AgentSession ||
			cur.Tier != "" && mine[j].Tier != "" && mine[j].Tier != cur.Tier) {
			j--
		}
		if j < 0 {
			continue
		}
		prev := mine[j]
		if label(prev) == label(cur) {
			continue
		}
		text := fmt.Sprintf(Zh("Switched account: %s → %s"), label(prev), label(cur))
		if why := switchWhy(cur); why != "" {
			text += " (" + why + ")"
		}
		insert(Item{ID: fmt.Sprintf("sw%d", cur.Time.UnixNano()), Kind: "notice", Time: cur.Time, Text: text})
	}
	last := mine[len(mine)-1]
	if tier := tierLabel[last.Tier]; tier != "" {
		return label(last) + " · " + Zh(tier), items
	}
	return label(last), items
}

// whyNames say why the gateway moved a session to another account.
var whyNames = map[string]string{"used_up": "used up", "error": "it failed", "order": "your account order", "sticky": "kept for the prompt cache"}

// switchWhy is why the session moved to r's account: the gateway's reason
// (used up, an error, the account order), else, from a gateway that does
// not say, its routing note.
func switchWhy(r gwRoute) string {
	if s := whyNames[r.Why]; s != "" {
		return Zh(s)
	}
	return r.Reason
}

// ownSignIn names the account of a request the gateway passed through on
// the agent's own sign-in (the user's login), not a pool account.
const ownSignIn = "Your own sign-in"

// tierLabel names a difficulty tier for the session's account line.
var tierLabel = map[string]string{"light": "Light tier", "standard": "Standard tier", "heavy": "Heavy tier"}
