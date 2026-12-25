package quotaview

import (
	"cmp"
	"context"
	"maps"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The person's settings for one account (SPEC §6, the prototype's
// accPop): how early the pool uses it, when its plan renews, and pausing
// it. They are the Hub's (gateway.json "accounts"); a Hub without them,
// or a device without full permission, shows them and changes nothing.

// setPrefs sends a's settings changed by change.
func setPrefs(p *nui.Page, a client.Account, change func(*client.AccountPrefs)) {
	pr := a.Prefs()
	change(&pr)
	id := a.ID
	p.App.Do(func(ctx context.Context, src client.Source) error {
		set, ok := src.(client.AccountPrefsSetter)
		if !ok {
			return client.ErrUnsupported
		}
		return set.SetAccountPrefs(ctx, id, pr)
	}, nil)
}

// canSet: this device may change the account's settings here.
func (a account) canSet() bool {
	_, ok := a.p.App.Backend().Source().(client.AccountPrefsSetter)
	return ok && a.full.Get() && a.Get().Kind != client.KindLAN
}

// RenewText is a's renewal day in words ("12 月 26 日"), "" when unset.
func RenewText(a client.Account) string {
	d, err := time.Parse("2006-01-02", a.Renews)
	if err != nil {
		return ""
	}
	return nui.T("{0}/{1}", int(d.Month()), d.Day())
}

// prioState is an App's own: the accounts whose priority is being saved. A
// second choice waits for the first's answer.
type prioState struct{ busy *ui.Signal[map[string]bool] }

func prioBusy(a *nui.App) *ui.Signal[map[string]bool] {
	return nui.StateOf(a, "quotaview.priority", func() *prioState {
		return &prioState{ui.NewSignalFunc(map[string]bool{}, nil)}
	}).busy
}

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
	busy, id := prioBusy(p.App), a.ID
	mark := func(on bool) {
		m := maps.Clone(busy.Peek())
		if on {
			m[id] = true
		} else {
			delete(m, id)
		}
		busy.Set(m)
	}
	if busy.Peek()[id] {
		return
	}
	mark(true)
	pr := a.Prefs()
	pr.Priority = v
	done := nui.Choose(p.App, prioKey(id), a.Priority, v)
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		set, ok := src.(client.AccountPrefsSetter)
		if !ok {
			return client.ErrUnsupported
		}
		return set.SetAccountPrefs(ctx, id, pr)
	}, func(err error) {
		mark(false)
		done(err)
	})
}

// priorityRow is "Priority: First · Normal · Last".
func (a account) priorityRow() {
	k := nui.Tok()
	all := prioBusy(a.p.App)
	busy := func() bool { return all.Get()[a.Get().ID] }
	kit.Row().Children(func() {
		ui.Text(nui.T("Priority")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
		ui.Show(busy, func() { nui.Faint(nui.T("Saving…")).Style(s.SingleLine(true), s.NoShrink(true)) })
		kit.Segmented(func() string { return Priority(a.p.App, a.Get()) },
			nui.Opts("first", nui.T("Use first"), "", nui.T("Normal priority"), "last", nui.T("Use last")),
			func(v string) { setPriority(a.p, a.Get(), v) }).
			Disabled(func() bool { return busy() || !a.canSet() }).
			Tooltip(func() string {
				return nui.T("Among {0}'s accounts; a group's model order stays as it is", a.Get().Provider)
			})
	})
}

// renewRow is the renewal day: a button that opens a calendar where it can
// be set, else the day.
func (a account) renewRow() {
	k := nui.Tok()
	day := func() string { return RenewText(a.Get()) }
	ui.Show(a.canSet, func() {
		kit.Row().Children(func() {
			ui.Text(nui.T("Renews")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
			a.renewPick(func() string { return cmp.Or(day(), nui.T("Choose a day")) })
		})
	}, func() {
		ui.Show(func() bool { return day() != "" }, func() {
			kit.Row().Children(func() {
				ui.Text(nui.T("Renews")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
				ui.Text(day).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text))
			})
		})
	})
}

// renewPick is the button of the renewal day and its calendar: a day
// clicked is saved, Clear takes it away.
func (a account) renewPick(text func() string) {
	save := func(v string) {
		if now := a.Peek(); v != now.Renews {
			setPrefs(a.p, now, func(pr *client.AccountPrefs) { pr.Renews = v })
		}
	}
	open := ui.NewSignal(false)
	b := nui.Btn(text, "calendar", nui.BtnDefault, nui.BtnSm).
		Label(func() string { return nui.T("Renews") + ": " + text() }).OnClick(func() { open.Set(!open.Peek()) })
	kit.Popover(b, open, kit.PopoverOpts{Width: -1, Align: s.End, Title: nui.T("Renews")}, func(done func()) {
		at := time.Now()
		if d, err := time.ParseInLocation(time.DateOnly, a.Peek().Renews, time.Local); err == nil {
			at = d
		}
		ui.Calendar(ui.NewSignal(at)).Browse().OnChoose(func(d time.Time) {
			save(d.Format(time.DateOnly))
			done()
		}).Label(nui.T("Renews"))
		ui.Show(func() bool { return a.Get().Renews != "" }, func() {
			nui.Btn(nui.T("Clear"), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.End)).OnClick(func() {
				save("")
				done()
			})
		})
	})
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

// pausedFor pauses pr for d (PauseFor), from now.
func pausedFor(pr *client.AccountPrefs, d time.Duration, now time.Time) {
	pr.Paused, pr.PausedUntil = true, time.Time{}
	if d > 0 {
		pr.PausedUntil = now.Add(d).UTC().Truncate(time.Second)
	}
}

// pauseBtn is Pause (a menu: for how long) / Resume.
func (a account) pauseBtn() {
	ui.Show(a.canSet, func() {
		ui.Show(func() bool { return a.Get().Paused }, func() {
			nui.Btn(nui.T("Resume"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() {
				setPrefs(a.p, a.Get(), func(pr *client.AccountPrefs) { pr.Paused, pr.PausedUntil = false, time.Time{} })
			})
		}, func() {
			b := nui.Btn(nui.T("Pause"), "", nui.BtnDefault, nui.BtnSm).Tooltip(func() string {
				if x := a.Get(); x.Own {
					return nui.T("Paddock stops routing to it; {0} itself still uses this sign-in", OwnAgent(x.Kind))
				}
				return ""
			})
			nui.MenuButton(b, func(m *nui.Menu) {
				for _, f := range PauseFor {
					m.Item(nui.T(f.Label)).OnClick(func() {
						setPrefs(a.p, a.Get(), func(pr *client.AccountPrefs) { pausedFor(pr, f.For, time.Now()) })
					})
				}
			}, nui.MenuEnd)
		})
	})
}

// PausedText is the line under a paused account: until when, or until
// resumed.
func PausedText(a client.Account) string {
	if !a.PausedUntil.IsZero() {
		return nui.T("Paused: Paddock routes nothing to it; {0}, by itself.", nui.RecoverText(a.PausedUntil))
	}
	return nui.T("Paused: Paddock routes nothing to it until it is resumed.")
}
