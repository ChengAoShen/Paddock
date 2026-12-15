package nui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The Hub cannot be reached (stopped, asleep, off the network): every page
// says so in one line above it, with when what it shows was last read and
// a button to try now. Without it the pages stood still as if nothing
// changed. The workspace watcher keeps trying by itself.

func init() {
	workspaceWatchers = append(workspaceWatchers, func(a *App, w *client.Workspace) {
		switch {
		case w.Cached:
			a.hubSeen = w.Updated // kept on this device: when it was read
		case w.Hub.Online:
			a.hubSeen = time.Now() // when what the pages show was last read
		}
	})
}

// HubUnreachable reports whether the workspace's Hub does not answer: the
// last read found neither of its services.
func (a *App) HubUnreachable() bool {
	w := a.ws
	return w != nil && w.Source != "mock" && !w.Hub.Online
}

// hubName is how the notice names the Hub.
func hubName(w *client.Workspace) string {
	if w.Source == "hub" && w.Hub.Name != "" {
		return w.Hub.Name
	}
	return T("this machine's Hub")
}

// hubNotice is the line over the page while the Hub cannot be reached.
func (a *App) hubNotice(c *ui.Context) {
	if !a.HubUnreachable() {
		return
	}
	k := Tok(c)
	w := a.ws
	small := T("Is it on, and on the same network or relay as this device? Paddock keeps trying.")
	if w.Source != "hub" {
		small = T("Paddock's services on this machine are not answering. Paddock keeps trying.")
	}
	if !a.hubSeen.IsZero() {
		small = T("What you see is from {0}. Paddock keeps trying.", a.hubSeen.Local().Format("15:04"))
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(8, 10, 8, 14).Radius(RTile).Background(k.RedBG).Shrink(0).Label(T("Cannot reach {0}", hubName(w))).Children(func() {
		Icon(c, "bolt", 14).TextColor(k.RedFG)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, T("Cannot reach {0}", hubName(w))).FontSize(FSSm).FontWeight(600).TextColor(k.RedFG).SingleLine()
			ui.Text(c, small).FontSize(FSXs).TextColor(k.Text2).Wrap()
		})
		if a.fetching {
			ui.Spinner(c).Size(14, 14)
		}
		b := Btn(c, T("Try again"), "", BtnDefault, BtnSm)
		if a.fetching {
			b.Disabled(true)
		} else if b.Clicked() {
			if r, ok := a.b.Source().(client.HubLink); ok {
				r.Retry()
			}
			a.reloadWorkspace()
		}
	})
}

// updatingMark is a quiet line over the page while it shows the workspace
// this device kept from its last run and the Hub is being read: no banner,
// the pages are usable as they are. The Hub not answering says so instead
// (hubNotice).
func (a *App) updatingMark(c *ui.Context) {
	w := a.ws
	if w == nil || !w.Cached || a.HubUnreachable() {
		return
	}
	k := Tok(c)
	text := T("Updating…")
	if !w.Updated.IsZero() {
		text = T("Updating · from {0}", w.Updated.Local().Format("15:04"))
	}
	ui.Row(c.Key("updating")).Gap(6).AlignItems(ui.Center).Padding(0, 4).Shrink(0).Label(text).Children(func() {
		ui.Spinner(c).Size(10, 10)
		ui.Text(c, text).FontSize(FSXs).TextColor(k.Text2).SingleLine()
	})
}
