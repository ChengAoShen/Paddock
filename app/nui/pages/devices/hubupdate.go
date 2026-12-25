package devices

import (
	"errors"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Hub's card, on a machine that joined it: how its Paddock compares
// with this machine's, and, with full permission there, updating it. The
// Hub updates itself from its own update feed and restarts; this machine
// follows it until it is back on the new version.

// hubRelation is the Hub's card's word on its version: older or newer
// than this machine's, "" when the same or not comparable.
func hubRelation(w *client.Workspace, this string) string {
	switch nui.HubOlder(w, this) {
	case -1:
		return nui.T("Older than this machine")
	case 1:
		return nui.T("Newer than this machine")
	}
	return ""
}

// stepText is how far the Hub's update is, in words.
func stepText(s nui.HubUpdateStep, hub string) string {
	switch s.Step {
	case "downloading":
		if s.Percent > 0 {
			return nui.T("Downloading {0}%", s.Percent)
		}
		return nui.T("Downloading")
	case "verifying":
		return nui.T("Verifying")
	case "installing":
		return nui.T("Installing")
	case "restarting":
		return nui.T("Paddock is restarting")
	case "reconnecting":
		return nui.T("Reconnecting to {0}", hub)
	}
	return nui.T("Checking for updates")
}

// confirmText is the update's confirmation: the version it goes to and
// the agents it stops.
func confirmText(hub string, info nui.HubUpdateInfo) string {
	msg := nui.T("{0} goes to {1} and restarts.", hub, nui.ShownRelease(info.Latest))
	switch {
	case info.Running == 1:
		msg += " " + nui.T("1 agent running on {0} will be stopped; its conversation can be resumed.", hub)
	case info.Running > 1:
		msg += " " + nui.T("{0} agents running on {1} will be stopped; conversations can be resumed.", info.Running, hub)
	}
	return msg
}

// hubUpdate is the Hub's update as its card follows it.
type hubUpdate struct {
	p       *nui.Page
	hu      nui.HubUpdates
	hub     func() string // its name
	info    *ui.Signal[*nui.HubUpdateInfo]
	running *ui.Signal[bool]
	step    *ui.Signal[nui.HubUpdateStep]
	done    *ui.Signal[string] // the version it came back on
	fail    *ui.Signal[string]
}

// hubUpdateArea is the update part of the Hub's card. A view or approve
// device sees the versions only; a Hub away is asked nothing.
func hubUpdateArea(p *nui.Page, hub func() string) {
	hu, ok := p.App.Backend().(nui.HubUpdates)
	if !ok {
		return
	}
	ui.Show(func() bool { return p.Workspace().Source == "hub" && full(p) && !p.App.HubUnreachable() }, func() {
		older := func() bool { return nui.HubOlder(p.Workspace(), p.App.Platform().Release) < 0 }
		// before 0.0.6 a Hub cannot be updated from another machine
		ui.Show(func() bool { return nui.HubRelease(p.Workspace()) == "" }, func() {
			ui.Show(older, func() {
				nui.Faint(func() string {
					return nui.T("{0} is too old to update from here; update Paddock on it directly", hub())
				})
			})
		}, func() {
			u := &hubUpdate{p: p, hu: hu, hub: hub, info: ui.NewSignal[*nui.HubUpdateInfo](nil), running: ui.NewSignal(false),
				step: ui.NewSignal(nui.HubUpdateStep{}), done: ui.NewSignal(""), fail: ui.NewSignal("")}
			ui.Watch(func() bool { return u.running.Get() }, func(running, _ bool) {
				if !running {
					u.ask()
				}
			})
			u.view(older)
		})
	})
}

// ask asks the Hub what there is to update to.
func (u *hubUpdate) ask() {
	var info nui.HubUpdateInfo
	run(u.p, func() (err error) { info, err = u.hu.HubUpdateInfo(); return err }, func(err error) {
		if err == nil {
			u.info.Set(&info)
		}
	})
}

func (u *hubUpdate) start() {
	u.running.Set(true)
	u.fail.Set("")
	u.done.Set("")
	u.step.Set(nui.HubUpdateStep{Step: "checking"})
	var version string
	run(u.p, func() (err error) {
		version, err = u.hu.UpdateHub(func(s nui.HubUpdateStep) { u.p.App.Update(func() { u.step.Set(s) }) })
		return err
	}, func(err error) {
		var stayed *nui.HubStayed
		switch {
		case errors.As(err, &stayed):
			u.fail.Set(nui.T("{0} stayed on {1}: {2}", u.hub(), nui.ShownRelease(stayed.From), stayed.Reason))
		case err != nil:
			u.fail.Set(nui.ErrText(err))
		default:
			u.done.Set(version)
		}
		u.info.Set(nil)
		u.running.Set(false)
		u.p.App.Refresh()
	})
}

func (u *hubUpdate) view(older func() bool) {
	k := nui.Tok()
	small := s.FontSize(nui.FSSm)
	ui.Show(u.running, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
			ui.Text(func() string { return stepText(u.step.Get(), u.hub()) }).Style(small, s.TextColor(k.Text2))
		})
	}, func() {
		nui.ShownLine(func() string {
			if u.done.Get() == "" {
				return ""
			}
			return nui.T("{0} now runs {1}", u.hub(), nui.ShownRelease(u.done.Get()))
		}, nil, small, s.TextColor(k.Green))
		ui.Show(func() bool { return u.fail.Get() != "" }, func() { nui.ErrorText(u.fail) })
		ui.Show(func() bool { i := u.info.Get(); return i != nil && i.Available && i.CanUpdate }, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				update := func() string { return nui.T("Update {0}", u.hub()) }
				nui.Btn(update, "", nui.BtnDefault, nui.BtnSm).OnClick(func() {
					u.p.App.Confirm(nui.Question{Title: update(), Text: confirmText(u.hub(), *u.info.Get()), OK: nui.T("Update"), Safe: true, Do: u.start})
				})
				nui.Faint(func() string {
					if i := u.info.Get(); i != nil {
						return nui.T("{0} is available", nui.ShownRelease(i.Latest))
					}
					return ""
				})
			})
		}, func() {
			nui.ShownLine(func() string {
				i := u.info.Get()
				switch {
				case i == nil:
					return ""
				case i.Available && i.Manual != "":
					return i.Manual
				case !older():
					return ""
				case i.Error == "":
					return nui.T("No newer release is available to {0} yet", u.hub())
				}
				return nui.T("{0} cannot check for updates now", u.hub())
			}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3))
		})
	})
}
