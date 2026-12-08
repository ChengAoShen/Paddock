package devices

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// This computer in another computer's network (nui.ThisNode): on a
// desktop whose source is another computer's Hub, its card comes first
// among the computers; a switch runs agents here too, for that Hub.
// Turning it off takes this computer out of the Hub's computers, whose
// conversations here stop: they are named first. Its menu makes this
// computer the Hub again (Settings › Data › Source › This computer).

// nodeSwitch is the switch's work under way.
type nodeSwitch struct {
	busy bool
	err  string
}

var thisSwitch nodeSwitch

// liveHere counts the conversations running on the computer the Hub
// calls name.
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

// useThisAsHub asks, then leaves the other network (its agents here stop
// first) and makes this computer the Hub again.
func useThisAsHub(p *nui.Page, st *state, w *client.Workspace, tn nui.ThisNode, ns nui.NodeState) {
	msg := nui.T("This computer leaves {0}'s network and is the Hub again. Conversations and subscriptions on {0} stay there.", w.Hub.Name)
	if n := liveHere(w, ns.Name); ns.On && n > 0 {
		msg = nui.T("{0} conversations are running on this computer and will stop.", n) + " " + msg
	}
	st.confirm(nui.T("Use this computer as the Hub again?"), msg, nui.T("Use this computer"), func() {
		work := func() {
			var err error
			if ns.On {
				err = tn.SetThisNode(false)
			}
			p.App.Update(func() {
				if err != nil {
					p.App.Toast(nui.ErrText(err))
					return
				}
				p.App.SetSource("live")
				p.App.Refresh()
			})
		}
		if nui.SyncReads {
			work()
			return
		}
		go work()
	})
}

// thisComputerCard is this computer, joined to another computer's Hub.
func thisComputerCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, tn nui.ThisNode, ns nui.NodeState) {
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
	card := nui.Card(c).Padding(14, 16).Gap(8).MinWidth(0)
	card.PopoverMenu(func(m *ui.Menu) {
		if m.Item(nui.T("Use this computer as the Hub again")).Chosen() {
			useThisAsHub(p, st, w, tn, ns)
		}
	}, nui.ContextLook(c))
	card.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			nui.Icon(c, "device", 18).TextColor(k.Text2)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).MinWidth(0).Height(20).Children(func() {
					ui.Text(c, nui.T("This computer")).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
				})
				line := nui.T("This computer · connected only")
				if ns.On {
					line = nui.T("This computer · runs agents for {0}", w.Hub.Name)
				}
				nui.Faint(c, line).SingleLine()
			})
			switch {
			case !ns.On:
				nui.Status(c, client.StatusDone, nui.T("Connected"))
			case ns.Status == "online":
				nui.Status(c, client.StatusRunning, nui.T("Online"))
			case ns.Status == "error":
				nui.Status(c, client.StatusError, nui.T("Offline"))
			default:
				nui.Status(c, client.StatusWaiting, nui.T("Connecting"))
			}
		})
		// Running agents for the Hub needs full permission there; once on,
		// it can be turned off whatever the permission is now.
		if ns.Offered && (ns.On || can(w, "full")) {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, nui.T("Also run agents on this computer")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
					var line string
					switch {
					case thisSwitch.busy && !ns.On:
						line = nui.T("Stopping…")
					case !ns.On:
						line = nui.T("{0} can start agents here too, as one of its computers.", w.Hub.Name)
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
		}
		if nui.Btn(c, nui.T("Use this computer as the Hub again"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			useThisAsHub(p, st, w, tn, ns)
		}
	})
}
