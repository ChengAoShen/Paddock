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
			return zh(ownSignIn)
		}
		if r.Account == "" {
			return r.Provider
		}
		return r.Provider + " · " + r.Account
	}
	for i := 1; i < len(mine); i++ {
		prev, cur := mine[i-1], mine[i]
		if label(prev) == label(cur) {
			continue
		}
		text := fmt.Sprintf(zh("Switched account: %s → %s"), label(prev), label(cur))
		if cur.Reason != "" {
			text += " (" + cur.Reason + ")"
		}
		n := Item{ID: fmt.Sprintf("sw%d", cur.Time.UnixNano()), Kind: "notice", Time: cur.Time, Text: text}
		at, _ := slices.BinarySearchFunc(items, n.Time, func(it Item, t time.Time) int { return it.Time.Compare(t) })
		items = slices.Insert(items, at, n)
	}
	last := mine[len(mine)-1]
	if tier := tierLabel[last.Tier]; tier != "" {
		return label(last) + " · " + zh(tier), items
	}
	return label(last), items
}

// ownSignIn names the account of a request the gateway passed through on
// the agent's own sign-in (the user's login), not a pool account.
const ownSignIn = "Your own sign-in"

// tierLabel names a difficulty tier for the session's account line.
var tierLabel = map[string]string{"light": "Light tier", "standard": "Standard tier", "heavy": "Heavy tier"}
