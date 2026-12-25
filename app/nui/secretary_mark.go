package nui

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/shellicons"
)

// secretaryTile is the Secretary Bot's tile: near black.
var secretaryTile = style.Hex("#1d1d1f")

// SecretaryAvatar is the Secretary Bot's avatar (.av.bot): the white
// Paddock mark on a near-black rounded square. It has no other look:
// the agent program it runs on is never its avatar.
func SecretaryAvatar(size float32) ui.Element {
	inner := size * 0.72
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(size*0.27), style.Background(secretaryTile), style.Align(style.Center), style.Justify(style.Center)).Label(T("Secretary Bot")).Children(func() {
		if s := shellicons.Logo(SecretaryIcon); s != nil {
			ui.Icon(s).Style(style.Width(inner), style.Height(inner), style.TextColor(style.RGB(255, 255, 255)))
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

// secretaryTreeRow is the project tree's first row: the Secretary Bot,
// pinned above the projects, opening its conversation. It is there only
// where it leads somewhere: the Bot's conversation, or, before it has one
// or while it is off, Settings' Bot section, where a full-access device
// switches it on. Under a filter only when its name matches.
func (a *App) secretaryTreeRow(w *client.Workspace, cur, q string) (treeRow, bool) {
	name := T("Secretary Bot")
	if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains("secretary bot", q) {
		return treeRow{}, false
	}
	full := Can(w, "full")
	if w.Secretary == nil || w.Secretary.Session == "" && !full {
		return treeRow{}, false
	}
	r := treeRow{Key: "secretary", Kind: rowSecretary, ID: w.Secretary.Session, Name: name, On: w.Secretary.Session != "" && cur == w.Secretary.Session}
	if !w.Secretary.Enabled && full {
		// Off, on a device that may turn it on: what turns it on, as the
		// Overview's Bot widget says it (SecretaryOffAction).
		r.Tip, _ = SecretaryOffAction(w)
	} else if r.ID != "" {
		r.Waiting = pendingFor(w, r.ID)
	}
	return r, true
}

func (a *App) secretaryRow(r *ui.Store[treeRow]) {
	k := Tok()
	on, off := r.Select(func(r *treeRow) bool { return r.On }), r.Select(func(r *treeRow) string { return r.Tip })
	waiting := r.Select(func(r *treeRow) int { return r.Waiting })
	ui.ButtonBase().Style(navRowLook, style.Height(30), style.Padding(0, 8, 0, 2), style.FontSize(FSXs), style.FontWeight(500), style.Hover(style.Background(k.Hover)),
		style.When(on, style.Background(k.AccentSoft), style.TextColor(k.AccentInk), style.FontWeight(600), style.Hover(style.Background(k.AccentSoft)))).
		Label(r.Peek().Name).Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true)) // a twisty's place
		SecretaryAvatar(17)
		ui.Text(r.Peek().Name).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		ui.Show(func() bool { return off.Get() != "" }, func() {
			Btn(off, "", BtnDefault, BtnXs).OnClick(func() {
				_, route := SecretaryOffAction(a.Workspace())
				a.Go(route)
			})
		}, func() {
			ui.Show(func() bool { return waiting.Get() > 0 }, func() {
				Badge(waiting, 16).Tooltip(func() string { return T("Awaiting approval · {0}", waiting.Get()) })
			})
		})
		ui.Box().Style(style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.TextColor(k.Text3)).Tooltip(T("Pinned to the top")).Children(func() {
			Icon("pin", 13)
		})
	}).OnClick(func() {
		x := r.Peek()
		if x.ID == "" || x.Tip != "" {
			a.Go("/settings?section=secretary")
		} else if ag, ok := secretaryAgent(a.Workspace()); ok {
			a.OpenAgent(ag)
		} else if !Beside(a, x.ID) {
			a.Go("/session/" + x.ID)
		}
	})
}

// SecretaryOffAction is what turns the Bot on (SPEC §8): "Turn it on" in
// Settings › Secretary Bot; with no subscription account in the pool
// (the Hub's SecretaryState.subscription, else an account listed that
// bills by plan, Account.BillsPlan) "Add
// subscription" on the quotas page, since it cannot be turned on without
// one. The Overview's Bot widget and the sidebar's pinned row say it.
func SecretaryOffAction(w *client.Workspace) (label, route string) {
	on, add := T("Turn it on"), T("Add an account")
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
