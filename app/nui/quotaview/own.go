package quotaview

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
func OwnAgent(kind string) string {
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
func OwnOnly(kind string) bool {
	return kind == "antigravity" || kind == "gemini-cli" || kind == "grok"
}

// ownChange is the line a change of person at an own login is told by;
// "" when there was none lately.
func OwnChange(w *client.Workspace, o client.OwnLogin) string {
	if o.Changed.IsZero() {
		return ""
	}
	agent := OwnAgent(o.Kind)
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
func OwnShown(w *client.Workspace) []client.OwnLogin {
	var out []client.OwnLogin
	for _, o := range w.OwnLogins {
		if o.Label != "" || OwnChange(w, o) != "" {
			out = append(out, o)
		}
	}
	return out
}

// ownAccount is the pool's account of an own login in it, or nil.
func OwnAccount(list []client.Account, o client.OwnLogin) *client.Account {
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
func OwnSwitch(c *ui.Context, p *nui.Page, w *client.Workspace, o client.OwnLogin, full bool) {
	k := nui.Tok(c)
	set, ok := p.App.Backend().Source().(client.QuotaRoutingAPI)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, nui.T("In the pool")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
		on := o.Pooled
		sw := nui.Toggle(c, &on).Label(nui.T("Put this machine's {0} login in the pool", OwnAgent(o.Kind)))
		if !full || !ok {
			sw.Disabled(true)
			return
		}
		if sw.Changed() {
			kind := o.Kind
			p.App.Do(func(ctx context.Context, _ client.Source) error { return set.SetOwnLoginPooled(ctx, kind, on) }, nil)
		}
	})
	if s := OwnChange(w, o); s != "" {
		ui.Text(c, s).FontSize(nui.FSXs).TextColor(k.OrangeFG)
	}
}

// ownChip marks an account signed in at this machine's own login.
func OwnChip(c *ui.Context, a client.Account) {
	ownChipFor(c, cmp.Or(a.Kind, a.Provider))
}

func ownChipFor(c *ui.Context, kind string) {
	agent := OwnAgent(kind)
	Chip(c, nui.T("This machine's {0} login", agent)).
		Tooltip(nui.T("The sign-in {0} on this machine uses. In the pool, a /login there changes who the pool uses.", agent))
}
