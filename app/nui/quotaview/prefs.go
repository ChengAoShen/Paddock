package quotaview

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The person's settings for one account (SPEC §6, the prototype's
// accPop): how early the pool uses it, when its plan renews, and pausing
// it. They are the Hub's (gateway.json "accounts"); a Hub without them,
// or a device without full permission, shows them and changes nothing.

// prefsEdit is the renewal field being typed, by account.
type prefsEdit struct {
	id, renews string
	bad        bool
}

func prefsEditOf(a *nui.App) *prefsEdit {
	return nui.StateOf[prefsEdit](a, "quotaview.prefs", nil)
}

// setPrefs sends a's settings changed by change.
func setPrefs(p *nui.Page, a client.Account, change func(*client.AccountPrefs)) {
	pr := a.Prefs()
	change(&pr)
	id := a.ID
	p.App.Do(func(ctx context.Context, s client.Source) error {
		set, ok := s.(client.AccountPrefsSetter)
		if !ok {
			return client.ErrUnsupported
		}
		return set.SetAccountPrefs(ctx, id, pr)
	}, nil)
}

// canSetPrefs: this device may change a's settings here.
func canSetPrefs(p *nui.Page, w *client.Workspace, a client.Account) bool {
	_, ok := p.App.Backend().Source().(client.AccountPrefsSetter)
	return ok && CanManage(w) && a.Kind != client.KindLAN
}

// RenewText is a's renewal day in words ("12 月 26 日"), "" when unset.
func RenewText(a client.Account) string {
	d, err := time.Parse("2006-01-02", a.Renews)
	if err != nil {
		return ""
	}
	return nui.T("{0}/{1}", int(d.Month()), d.Day())
}

// priorityRow is "Priority: First · Normal · Last".
func priorityRow(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	k := nui.Tok(c)
	kit.Row(c).Children(func() {
		ui.Text(c, nui.T("Priority")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
		v := a.Priority
		seg := kit.Segmented(c, &v, nui.Opts("first", nui.T("Use first"), "", nui.T("Normal priority"), "last", nui.T("Use last")))
		seg.Tooltip(nui.T("Among {0}'s accounts; a group's model order stays as it is", a.Provider))
		if !canSetPrefs(p, w, a) {
			seg.Disabled(true)
			return
		}
		if seg.Changed() {
			setPrefs(p, a, func(pr *client.AccountPrefs) { pr.Priority = v })
		}
	})
}

// renewRow is the renewal day: a field (YYYY-MM-DD) where it can be set,
// else the day.
func renewRow(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	k := nui.Tok(c)
	if !canSetPrefs(p, w, a) {
		if s := RenewText(a); s != "" {
			kit.Row(c).Children(func() {
				ui.Text(c, nui.T("Renews")).FontSize(nui.FSSm).TextColor(k.Text3)
				ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text)
			})
		}
		return
	}
	ed := prefsEditOf(p.App)
	if ed.id != a.ID {
		*ed = prefsEdit{id: a.ID, renews: a.Renews}
	}
	kit.Row(c).Children(func() {
		ui.Text(c, nui.T("Renews")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
		in := nui.TextBox(c, &ed.renews, "YYYY-MM-DD").Width(130).Shrink(0)
		if in.Changed() {
			ed.bad = false
		}
		if in.Submitted() || (!in.Focused() && ed.renews != a.Renews && !ed.bad) {
			v := strings.TrimSpace(ed.renews)
			if _, err := time.Parse("2006-01-02", v); v != "" && err != nil {
				ed.bad = true
				return
			}
			if v != a.Renews {
				setPrefs(p, a, func(pr *client.AccountPrefs) { pr.Renews = v })
			}
		}
	})
	if ed.bad {
		ui.Text(c, nui.T("A date, as 2026-12-26")).FontSize(nui.FSXs).TextColor(k.RedFG)
	}
}

// pauseBtn is Pause / Resume.
func pauseBtn(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	if !canSetPrefs(p, w, a) {
		return
	}
	label := nui.T("Pause")
	if a.Paused {
		label = nui.T("Resume")
	}
	b := nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Shrink(0)
	if a.Own {
		b.Tooltip(nui.T("Paddock stops routing to it; {0} itself still uses this sign-in", OwnAgent(a.Kind)))
	}
	if b.Clicked() {
		setPrefs(p, a, func(pr *client.AccountPrefs) { pr.Paused = !a.Paused })
	}
}
