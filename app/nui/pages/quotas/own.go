package quotas

import (
	"cmp"
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The agents' own default sign-ins (the user's own Claude Code and Codex
// logins) are in the pool unless kept out: the page names them, says when
// the person signed in there changed (a /login elsewhere changes the
// pool), and offers to keep them out or put them back.

// ownAgent names the agent of an own login.
func ownAgent(kind string) string {
	switch kind {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	}
	return kind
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
		return nui.T("Your own {0} login is now {1}.", agent, o.Label)
	}
	inPool := false
	for _, a := range w.Accounts {
		inPool = inPool || a.Provider == o.Provider && a.Label == o.Was
	}
	switch {
	case o.Label == "":
		return nui.T("{0} left the pool: your own {1} login is signed out.", o.Was, agent)
	case inPool:
		return nui.T("Your own {0} login changed from {1} to {2}.", agent, o.Was, o.Label)
	}
	return nui.T("{0} left the pool. Your own {1} login is now {2}.", o.Was, agent, o.Label)
}

// ownNotes are the lines about the own logins over the cards.
func ownNotes(c *ui.Context, p *nui.Page, w *client.Workspace, full bool) {
	if len(w.OwnLogins) == 0 {
		return
	}
	k := nui.Tok(c)
	set, _ := p.App.Backend().Source().(client.OwnLoginSetter)
	ui.Column(c).Gap(4).Shrink(0).Children(func() {
		for _, o := range w.OwnLogins {
			if s := ownChange(w, o); s != "" {
				nui.Notice(c.Key("own-change-"+o.Provider), s)
			}
			if o.Pooled {
				continue
			}
			ui.Row(c.Key("own-out-" + o.Provider)).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("Your own {0} login is kept out of the pool.", ownAgent(o.Kind))).FontSize(nui.FSSm).TextColor(k.Text2).MinWidth(0)
				if full && set != nil && nui.Btn(c, nui.T("Put it in the pool"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Clicked() {
					kind := o.Kind
					p.App.Do(func(ctx context.Context, _ client.Source) error { return set.SetOwnLoginPooled(ctx, kind, true) }, nil)
				}
			})
		}
	})
}

// ownChip marks an account signed in as the user's own login.
func ownChip(c *ui.Context, a client.Account) {
	agent := ownAgent(cmp.Or(a.Kind, a.Provider))
	chip(c, nui.T("Your own {0} login", agent)).Tooltip(nui.T("The sign-in your own {0} uses. A /login there changes the pool.", agent))
}
