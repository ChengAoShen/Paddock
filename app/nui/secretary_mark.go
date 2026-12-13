package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/shellicons"
)

// secretaryTile is the Secretary Bot's tile: near black.
var secretaryTile = ui.Hex("#1d1d1f")

// SecretaryMark is the Secretary Bot's avatar (.av.bot): the white
// Paddock mark on a near-black rounded square. It has no other look
// (kit.SecretaryAvatar is this).
func SecretaryMark(c *ui.Context, size float32) ui.Element {
	inner := size * 0.72
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.27).Background(secretaryTile).Center().Label(T("Secretary Bot")).Children(func() {
		if s := shellicons.Logo(SecretaryIcon); s != nil {
			ui.Icon(c, s).Size(inner, inner).TextColor(ui.RGB(255, 255, 255))
		}
	})
}

// secretaryAgent is the Secretary Bot's conversation as an agent, when
// the workspace lists it.
func secretaryAgent(w *client.Workspace) (client.Agent, bool) {
	id := w.Secretary.Session
	for _, ag := range w.Agents {
		if ag.ID == id {
			return ag, true
		}
	}
	for _, ag := range w.Agents {
		if ag.Role == client.RoleSecretary {
			return ag, true
		}
	}
	return client.Agent{}, false
}

// secretaryRow is the project tree's first row: the Secretary Bot, pinned
// above the projects, opening its conversation. It shows once the
// secretary has a conversation; off or not started yet, it opens the
// secretary's settings, where it is switched on. Under a filter only when its name
// matches; it reports whether it showed.
func (a *App) secretaryRow(c *ui.Context, k *Tokens, w *client.Workspace, cur, q string) bool {
	name := T("Secretary Bot")
	if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains("secretary bot", q) {
		return false
	}
	// Only where it leads somewhere: the Bot's conversation, or, before it
	// has one, Settings' Bot section (shown only for a Bot to set up and a
	// full-access device; otherwise ?section=secretary would land on
	// General and the row would seem to do nothing).
	if w.Secretary == nil {
		return false
	}
	id := w.Secretary.Session
	if id == "" && !Can(w, "full") {
		return false
	}
	// Off, on a device that may turn it on: "Not on" and what turns it on,
	// as the Overview's Bot widget says it (SecretaryOffAction).
	off := !w.Secretary.Enabled && Can(w, "full")
	on := id != "" && cur == id
	row := ui.ButtonBase(c.Key("secretary")).Height(30).MinWidth(0).Padding(0, 8, 0, 2).Gap(6).Radius(RItem).Justify(ui.Start).Label(name)
	if on {
		row.Background(k.AccentSoft).TextColor(k.AccentInk)
	} else if row.Hovered() {
		row.Background(k.Hover)
	}
	row.Children(func() {
		twisty(c, k, false, false, "")
		SecretaryMark(c, 17)
		t := ui.Text(c, name).FontSize(FSXs).SingleLine().Grow(1).MinWidth(0).FontWeight(500)
		if on {
			t.FontWeight(600)
		}
		if off {
			ui.Text(c, T("Not on")).FontSize(FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
			label, route := SecretaryOffAction(w)
			if Btn(c, label, "", BtnDefault, BtnXs).Shrink(0).Clicked() {
				a.Go(route)
			}
		} else if n := pendingFor(w, id); n > 0 {
			Badge(c, n, 16).Tooltip(T("Awaiting approval · {0}", n))
		}
		ui.Box(c).Shrink(0).Center().TextColor(k.Text3).Tooltip(T("Pinned to the top")).Children(func() {
			Icon(c, "pin", 13)
		})
	})
	if row.Clicked() {
		if id == "" || off {
			a.Go("/settings?section=secretary")
		} else if ag, ok := secretaryAgent(w); ok {
			a.OpenAgent(row, ag)
		} else if !Beside(a, row, id) {
			a.Go("/session/" + id)
		}
	}
	return true
}

// SecretaryOffAction is what turns the Bot on (SPEC §8): "Turn it on" in
// Settings › Secretary Bot; with no subscription account in the pool
// (the Hub's SecretaryState.subscription, else an account listed that
// bills by plan, Account.BillsPlan) "Add
// subscription" on the quotas page, since it cannot be turned on without
// one. The Overview's Bot widget and the sidebar's pinned row say it.
func SecretaryOffAction(w *client.Workspace) (label, route string) {
	on, add := T("Turn it on"), T("Add subscription")
	if w == nil {
		return add, "/quotas"
	}
	if s := w.Secretary; s != nil && s.Subscription != nil {
		if s.NeedsSubscription() {
			return add, "/quotas"
		}
		return on, "/settings?section=bot"
	}
	for _, a := range w.Accounts {
		if a.BillsPlan() {
			return on, "/settings?section=bot"
		}
	}
	return add, "/quotas"
}
