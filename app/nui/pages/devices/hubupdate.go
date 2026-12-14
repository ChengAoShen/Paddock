package devices

import (
	"errors"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Hub's card, on a machine that joined it: how its Paddock compares
// with this machine's, and, with full permission there, updating it. The
// Hub updates itself from its own update feed and restarts; this machine
// follows it until it is back on the new version.

// hubUpdState is the Hub's update as this page follows it.
type hubUpdState struct {
	asked   bool
	info    *nui.HubUpdateInfo
	running bool
	step    nui.HubUpdateStep
	done    string // the version it came back on
	fail    string
}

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
		return nui.T("Paddock is restarting (the computer is not)")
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

// hubUpdateArea is the update part of the Hub's card.
func hubUpdateArea(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, hub string) {
	hu, ok := p.App.Backend().(nui.HubUpdates)
	if !ok || w.Source != "hub" || !can(w, "full") || p.App.HubUnreachable() {
		return // a view or approve device sees the versions only; nothing to ask a Hub away
	}
	k := nui.Tok(c)
	u := &st.upd
	older := nui.HubOlder(w, p.App.Platform().Release) < 0
	if nui.HubRelease(w) == "" {
		// before 0.0.6 a Hub cannot be updated from another machine
		if older {
			nui.Faint(c, nui.T("{0} is too old to update from here; update Paddock on it directly", hub))
		}
		return
	}
	load := func() {
		run := func() {
			info, err := hu.HubUpdateInfo()
			p.App.Update(func() {
				if err == nil {
					u.info = &info
				}
			})
		}
		if nui.SyncReads {
			run()
			return
		}
		go run()
	}
	if !u.asked {
		u.asked = true
		load()
	}
	start := func() {
		u.running, u.fail, u.done, u.step = true, "", "", nui.HubUpdateStep{Step: "checking"}
		run := func() {
			v, err := hu.UpdateHub(func(s nui.HubUpdateStep) { p.App.Update(func() { u.step = s }) })
			p.App.Update(func() {
				u.running = false
				var stayed *nui.HubStayed
				switch {
				case errors.As(err, &stayed):
					u.fail = nui.T("{0} stayed on {1}: {2}", hub, nui.ShownRelease(stayed.From), stayed.Reason)
				case err != nil:
					u.fail = nui.ErrText(err)
				default:
					u.done = v
				}
				u.info, u.asked = nil, false
				p.App.Refresh()
			})
		}
		if nui.SyncReads {
			run()
			return
		}
		go run()
	}
	switch {
	case u.running:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, stepText(u.step, hub)).FontSize(nui.FSSm).TextColor(k.Text2)
		})
		return
	case u.done != "":
		ui.Text(c, nui.T("{0} now runs {1}", hub, nui.ShownRelease(u.done))).FontSize(nui.FSSm).TextColor(k.Green)
	}
	if u.fail != "" {
		nui.ErrorText(c, u.fail)
	}
	info := u.info
	if info == nil {
		return
	}
	switch {
	case info.Available && info.CanUpdate:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if nui.Btn(c, nui.T("Update {0}", hub), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.confirm(nui.T("Update {0}", hub), confirmText(hub, *info), nui.T("Update"), start)
			}
			nui.Faint(c, nui.T("{0} is available", nui.ShownRelease(info.Latest)))
		})
	case info.Available && info.Manual != "":
		nui.Faint(c, info.Manual)
	case older && info.Error == "":
		nui.Faint(c, nui.T("No newer release is available to {0} yet", hub))
	case older:
		nui.Faint(c, nui.T("{0} cannot check for updates now", hub))
	}
}
