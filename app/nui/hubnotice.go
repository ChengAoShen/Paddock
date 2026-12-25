package nui

import (
	"time"

	s "github.com/egoist/mygo/style"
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
			a.hubSeen.Set(w.Updated) // kept on this device: when it was read
		case w.Hub.Online:
			a.hubSeen.Set(time.Now()) // when what the pages show was last read
		}
	})
}

// HubUnreachable reports whether the workspace's Hub does not answer: the
// last read found neither of its services.
func (a *App) HubUnreachable() bool {
	w := a.Workspace()
	// ("none": a phone not paired yet has no Hub to be away)
	return w != nil && w.Source != "mock" && w.Source != "none" && !w.Hub.Online
}

// hubName is how the notice names the Hub.
func hubName(w *client.Workspace) string {
	if w.Source == "hub" && w.Hub.Name != "" {
		return w.Hub.Name
	}
	return T("this machine's Hub")
}

// hubNotice is the line over the page while the Hub cannot be reached.
func (a *App) hubNotice() {
	ui.Show(a.HubUnreachable, func() {
		k := Tok()
		title := func() string {
			if w := a.Workspace(); w != nil {
				return T("Cannot reach {0}", hubName(w))
			}
			return ""
		}
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(8, 10, 8, 14), s.Radius(RTile), s.Background(k.RedBG), s.NoShrink(true)).Label(title).Children(func() {
			Icon("bolt", 14).Style(s.TextColor(k.RedFG))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(FSSm), s.FontWeight(600), s.TextColor(k.RedFG), s.SingleLine(true))
				ui.Text(func() string {
					if seen := a.hubSeen.Get(); !seen.IsZero() {
						return T("What you see is from {0}. Reconnecting…", seen.Local().Format("15:04"))
					}
					if w := a.Workspace(); w != nil && w.Source != "hub" {
						return T("Paddock's services on this machine are not answering. Reconnecting…")
					}
					return T("Is it on, and on the same network or relay as this device? Reconnecting…")
				}).Style(s.FontSize(FSXs), s.TextColor(k.Text2))
			})
			ui.Show(a.fetching, func() { ui.Spinner().Style(s.Width(14), s.Height(14)) })
			again := Btn(T("Try again"), "", BtnDefault, BtnSm)
			if a.platform.Phone {
				again.Style(s.Height(PhoneTap))
			}
			again.Disabled(a.fetching).OnClick(func() {
				if r, ok := a.b.Source().(client.HubLink); ok {
					r.Retry()
				}
				a.reloadWorkspace()
			})
		})
	})
}

// HubNotice is hubNotice on a page that has the whole screen (a phone's
// conversation), whose frame draws none.
func HubNotice(p *Page) {
	ui.Show(p.App.HubUnreachable, func() { ui.Column().Style(s.Padding(8, 12, 0, 12), s.NoShrink(true)).Children(p.App.hubNotice) })
}

// updatingMark is a quiet line over the page while it shows the workspace
// this device kept from its last run and the Hub is being read: no banner,
// the pages are usable as they are. The Hub not answering says so instead
// (hubNotice).
func (a *App) updatingMark() {
	ui.Show(func() bool {
		w := a.Workspace()
		return w != nil && w.Cached && !a.HubUnreachable()
	}, func() {
		text := func() string {
			if w := a.Workspace(); w != nil && !w.Updated.IsZero() {
				return T("Updating · from {0}", w.Updated.Local().Format("15:04"))
			}
			return T("Updating…")
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Label(text).Children(func() {
			ui.Spinner().Style(s.Width(10), s.Height(10))
			ui.Text(text).Style(s.FontSize(FSXs), s.TextColor(tokens.Text2), s.SingleLine(true))
		})
	})
}
