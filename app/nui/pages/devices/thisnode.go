package devices

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// This computer as one of the Hub's machines (nui.ThisNode): on a desktop
// whose source is another computer's Hub, a switch runs agents here too,
// as a node of that Hub. Turning it off removes this computer from the
// Hub, whose sessions here stop: they are named first.

// nodeSwitch is the switch's work under way.
type nodeSwitch struct {
	busy bool
	err  string
}

var thisSwitch nodeSwitch

// liveHere counts the conversations running on the machine the Hub calls
// name.
func liveHere(w *client.Workspace, name string) int {
	n := 0
	for _, a := range w.Agents {
		if a.Device != name || name == "" {
			continue
		}
		switch a.Status {
		case client.StatusDone, client.StatusError, client.StatusStopped:
		default:
			n++
		}
	}
	return n
}

func thisNodeSection(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, tn nui.ThisNode) {
	ns := tn.ThisNodeState()
	// Joining needs full permission on the Hub; once on, it can be turned
	// off whatever the permission is now.
	if !ns.Offered || (!ns.On && !can(w, "full")) {
		return
	}
	k := nui.Tok(c)
	set := func(on bool) {
		thisSwitch = nodeSwitch{busy: true}
		run := func() {
			err := tn.SetThisNode(on)
			p.App.Update(func() {
				thisSwitch.busy = false
				if err != nil {
					thisSwitch.err = nui.ErrText(err)
				}
				p.App.Refresh()
			})
		}
		if nui.SyncReads {
			run()
			return
		}
		go run()
	}
	nui.Card(c).Padding(12, 16).Margin(0, 0, 22, 0).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "device", 18).TextColor(k.Text2)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, nui.T("Also run agents on this computer")).FontWeight(600).TextColor(k.Text)
				var line string
				switch {
				case thisSwitch.busy && !ns.On:
					line = nui.T("Stopping…")
				case !ns.On:
					line = nui.T("{0} can start agents here too, as one of its machines.", w.Hub.Name)
				case ns.Status == "online":
					line = nui.T("Online as \"{0}\"", ns.Name)
				case ns.Status == "error":
					line = ns.Error
				default:
					line = nui.T("Starting…")
				}
				t := ui.Text(c, line).FontSize(nui.FSSm).TextColor(k.Text2)
				if ns.Status == "error" && ns.On {
					t.TextColor(k.Red)
				}
				if thisSwitch.err != "" {
					nui.ErrorText(c, thisSwitch.err)
				}
			})
			if thisSwitch.busy {
				ui.Spinner(c).Size(14, 14)
			}
			on := ns.On
			tg := nui.Toggle(c, &on).Label(nui.T("Run agents here"))
			if thisSwitch.busy {
				tg.Disabled(true)
			} else if tg.Changed() {
				if on {
					set(true)
				} else if n := liveHere(w, ns.Name); n > 0 {
					st.confirm(nui.T("Stop running agents here?"),
						nui.T("{0} conversations are running on this computer and will stop.", n), nui.T("Stop"), func() { set(false) })
				} else {
					set(false)
				}
			}
		})
	})
}
