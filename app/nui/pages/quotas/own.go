package quotas

import (
	"cmp"
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The programs' own sign-ins on this machine (Claude Code's, Codex's,
// Antigravity's...) are this machine's own logins: the pool uses one only
// when it is put in, so a /login in the program changes nothing unless
// the user chose so. They come first in the one list of cards, each with
// a switch: in, it is a card like any other; out, the card is dimmed and
// says who is signed in there.

// ownAgent names the program of an own login.
func ownAgent(kind string) string {
	switch kind {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "antigravity":
		return "Antigravity"
	case "gemini-cli":
		return "Gemini CLI"
	case "grok":
		return "Grok Build"
	case "copilot":
		return "GitHub Copilot"
	}
	return kind
}

// ownOnly: Paddock cannot sign in to kind itself; its own login is the
// way to use it in the pool.
func ownOnly(kind string) bool {
	return kind == "antigravity" || kind == "gemini-cli" || kind == "grok"
}

// ownChange is the line a change of person at an own login is told by;
// "" when there was none lately.
func ownChange(w *client.Workspace, o client.OwnLogin) string {
	if o.Changed.IsZero() {
		return ""
	}
	agent := ownAgent(o.Kind)
	if o.Was == "" {
		if o.Label == "" {
			return ""
		}
		return nui.T("This machine's {0} login is now {1}.", agent, o.Label)
	}
	inPool := !o.Pooled
	for _, a := range w.Accounts {
		inPool = inPool || a.Provider == o.Provider && a.Label == o.Was
	}
	switch {
	case o.Label == "" && !o.Pooled:
		return nui.T("This machine's {0} login is signed out.", agent)
	case o.Label == "":
		return nui.T("{0} left the pool: this machine's {1} login is signed out.", o.Was, agent)
	case inPool:
		return nui.T("This machine's {0} login changed from {1} to {2}.", agent, o.Was, o.Label)
	}
	return nui.T("{0} left the pool. This machine's {1} login is now {2}.", o.Was, agent, o.Label)
}

// ownShown are the own logins the page shows: those signed in, and those
// signed out lately (to say so).
func ownShown(w *client.Workspace) []client.OwnLogin {
	var out []client.OwnLogin
	for _, o := range w.OwnLogins {
		if o.Label != "" || ownChange(w, o) != "" {
			out = append(out, o)
		}
	}
	return out
}

// ownAccount is the pool's account of an own login in it, or nil.
func ownAccount(list []client.Account, o client.OwnLogin) *client.Account {
	if !o.Pooled || o.Account == "" {
		return nil
	}
	for i := range list {
		if list[i].ID == o.Account {
			return &list[i]
		}
	}
	return nil
}

// ownSwitch is an own login's switch, "In the pool", with the line of a
// change of person under it.
func ownSwitch(c *ui.Context, p *nui.Page, w *client.Workspace, o client.OwnLogin, full bool) {
	k := nui.Tok(c)
	set, ok := p.App.Backend().Source().(client.QuotaRoutingAPI)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, nui.T("In the pool")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
		on := o.Pooled
		sw := nui.Toggle(c, &on).Label(nui.T("Put this machine's {0} login in the pool", ownAgent(o.Kind)))
		if !full || !ok {
			sw.Disabled(true)
			return
		}
		if sw.Changed() {
			kind := o.Kind
			p.App.Do(func(ctx context.Context, _ client.Source) error { return set.SetOwnLoginPooled(ctx, kind, on) }, nil)
		}
	})
	if s := ownChange(w, o); s != "" {
		ui.Text(c, s).FontSize(nui.FSXs).TextColor(k.OrangeFG)
	}
}

// ownOutCard is an own login kept out of the pool: the size of an
// account's card, dimmed, with who is signed in and the switch.
func ownOutCard(c *ui.Context, p *nui.Page, w *client.Workspace, o client.OwnLogin, full bool) {
	k := nui.Tok(c)
	agent := ownAgent(o.Kind)
	// Its own height, not its row's: beside a full card it would be half empty.
	card := nui.Glass(c, ui.Column(c).Radius(nui.RPanel).Padding(12, 14).Gap(8).MinWidth(0).LineHeight(1.4).AlignSelf(ui.Start))
	card.Children(func() {
		ui.Row(c).Gap(10).Opacity(.55).Children(func() {
			nui.Mark(c, client.IconFor(o.Provider, o.Kind), o.Provider, 34)
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).LineHeight(1.25).Children(func() {
				ui.Text(c, cmp.Or(o.Label, nui.T("Signed out"))).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(o.Label)
				ui.Text(c, agent).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			})
			nui.Pill(c, nui.T("Not in the pool"), nui.ToneGray)
		})
		ownSwitch(c, p, w, o, full)
		// One line: the change of person is told by the switch's own line.
		if ownChange(w, o) == "" {
			note := nui.T("Paddock does not use it until it is in the pool.")
			if ownOnly(o.Kind) {
				note = nui.T("Paddock cannot sign in to {0} itself: this login is the way to use it.", agent)
			}
			ui.Text(c, note).FontSize(nui.FSXs).TextColor(k.Text3)
		}
	})
}

// ownChip marks an account signed in at this machine's own login.
func ownChip(c *ui.Context, a client.Account) {
	ownChipFor(c, cmp.Or(a.Kind, a.Provider))
}

func ownChipFor(c *ui.Context, kind string) {
	agent := ownAgent(kind)
	chip(c, nui.T("This machine's {0} login", agent)).
		Tooltip(nui.T("The sign-in {0} on this machine uses. In the pool, a /login there changes who the pool uses.", agent))
}

// groupLabel is the light label over a group of the list.
func groupLabel(c *ui.Context, s string) {
	k := nui.Tok(c)
	ui.Text(c, s).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).Shrink(0)
}
