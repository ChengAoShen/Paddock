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

// prioBusy are the accounts whose priority is being saved (the main
// thread only): a second choice waits for the first's answer.
var prioBusy = map[string]bool{}

func prioKey(id string) string { return "quota:priority:" + id }

// Priority is a's priority as the person last chose it while its save
// runs (nui.Chosen), so the cards reorder at once; the source's when
// none is.
func Priority(app *nui.App, a client.Account) string {
	return nui.Chosen(app, prioKey(a.ID), a.Priority)
}

// PriorityRank orders accounts: first, normal, last.
func PriorityRank(pri string) int {
	switch pri {
	case "first":
		return 0
	case "last":
		return 2
	}
	return 1
}

// setPriority saves a's priority; the choice shows at once and is given
// back, with a toast, if the save fails (DoErr toasts; Choose's answer
// drops the choice).
func setPriority(p *nui.Page, a client.Account, v string) {
	if prioBusy[a.ID] {
		return
	}
	prioBusy[a.ID] = true
	pr := a.Prefs()
	pr.Priority = v
	id := a.ID
	done := nui.Choose(p.App, prioKey(id), a.Priority, v)
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		set, ok := s.(client.AccountPrefsSetter)
		if !ok {
			return client.ErrUnsupported
		}
		return set.SetAccountPrefs(ctx, id, pr)
	}, func(err error) {
		delete(prioBusy, id)
		done(err)
	})
}

// priorityRow is "Priority: First · Normal · Last".
func priorityRow(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	k := nui.Tok(c)
	kit.Row(c).Children(func() {
		ui.Text(c, nui.T("Priority")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
		busy := prioBusy[a.ID]
		if busy {
			nui.Faint(c, nui.T("Saving…")).SingleLine().Shrink(0)
		}
		v := Priority(p.App, a)
		seg := kit.Segmented(c, &v, nui.Opts("first", nui.T("Use first"), "", nui.T("Normal priority"), "last", nui.T("Use last")))
		seg.Tooltip(nui.T("Among {0}'s accounts; a group's model order stays as it is", a.Provider))
		if !canSetPrefs(p, w, a) || busy {
			seg.Disabled(true)
			return
		}
		if seg.Changed() {
			setPriority(p, a, v)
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

// PauseFor are the pause menu's choices, as magpie's (offfor.js): how
// long, then the account is used again by itself; 0 is until resumed.
var PauseFor = []struct {
	For   time.Duration
	Label string
}{
	{time.Hour, "For 1 hour"},
	{24 * time.Hour, "For 1 day"},
	{7 * 24 * time.Hour, "For 7 days"},
	{30 * 24 * time.Hour, "For 30 days"},
	{0, "Until resumed"},
}

// Paused prefs pr for d (PauseFor), from now.
func pausedFor(pr *client.AccountPrefs, d time.Duration, now time.Time) {
	pr.Paused, pr.PausedUntil = true, time.Time{}
	if d > 0 {
		pr.PausedUntil = now.Add(d).UTC().Truncate(time.Second)
	}
}

// pauseBtn is Pause (a menu: for how long) / Resume.
func pauseBtn(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	if !canSetPrefs(p, w, a) {
		return
	}
	if a.Paused {
		if nui.Btn(c, nui.T("Resume"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Clicked() {
			setPrefs(p, a, func(pr *client.AccountPrefs) { pr.Paused, pr.PausedUntil = false, time.Time{} })
		}
		return
	}
	b := nui.Btn(c, nui.T("Pause"), "", nui.BtnDefault, nui.BtnSm).Shrink(0)
	if a.Own {
		b.Tooltip(nui.T("Paddock stops routing to it; {0} itself still uses this sign-in", OwnAgent(a.Kind)))
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, f := range PauseFor {
			if m.Item(nui.T(f.Label)).Chosen() {
				d := f.For
				setPrefs(p, a, func(pr *client.AccountPrefs) { pausedFor(pr, d, time.Now()) })
			}
		}
	}, MenuLook(c))
}

// PausedText is the line under a paused account: until when, or until
// resumed.
func PausedText(a client.Account) string {
	if !a.PausedUntil.IsZero() {
		return nui.T("Paused: Paddock routes nothing to it; {0}, by itself.", nui.RecoverText(a.PausedUntil))
	}
	return nui.T("Paused: Paddock routes nothing to it until it is resumed.")
}

// PriorityNames are the priorities' names, English: 先用 / 正常 / 最后用.
var PriorityNames = map[string]string{"first": "Use first", "": "Normal priority", "last": "Use last"}

// PriorityMenu is a's priority as a small menu button (an account's row
// on the Quotas page): it shows the choice and changes it.
func PriorityMenu(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) ui.Element {
	k := nui.Tok(c)
	v := Priority(p.App, a)
	b := ui.ButtonBase(c.Key("prio:"+a.ID)).Height(24).Padding(0, 8).Gap(4).Radius(6).Background(k.Well).Shrink(0).
		Label(nui.T("Priority")).Tooltip(nui.T("Among {0}'s accounts; a group's model order stays as it is", a.Provider))
	if v != "" {
		b.Background(k.AccentSoft)
	}
	b.Children(func() {
		col := k.Text2
		if v != "" {
			col = k.AccentInk
		}
		ui.Text(c, nui.T(PriorityNames[v])).FontSize(nui.FS2xs).FontWeight(600).TextColor(col).SingleLine()
		if canSetPrefs(p, w, a) {
			nui.Icon(c, "chevron.down", 9).TextColor(k.Text3)
		}
	})
	if !canSetPrefs(p, w, a) || prioBusy[a.ID] {
		b.Disabled(true)
		return b
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, pr := range []string{"first", "", "last"} {
			if m.Item(nui.T(PriorityNames[pr])).Checked(pr == v).Chosen() && pr != v {
				setPriority(p, a, pr)
			}
		}
	}, MenuLook(c))
	return b
}
