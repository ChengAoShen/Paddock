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
// computer the Hub: Set as Hub, on this machine's card.

// nodeSwitch is the switch's work under way.
type nodeSwitch struct {
	busy bool
	err  string
}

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
// first) and makes this computer the Hub.
func useThisAsHub(p *nui.Page, st *state, w *client.Workspace, tn nui.ThisNode, ns nui.NodeState) {
	msg := nui.T("This machine leaves {0}'s network. Conversations and subscriptions on {0} stay there.", w.Hub.Name)
	if n := liveHere(w, ns.Name); ns.On && n > 0 {
		msg = nui.T("{0} conversations running here will stop.", n) + " " + msg
	}
	st.confirm(nui.T("Set this machine as the Hub?"), msg, nui.T("Use this machine"), func() {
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

// linkUp: this machine reaches the Hub it joined.
func linkUp(w *client.Workspace) bool { return w.Hub.Online && w.Hub.Link != "offline" }

// joinedStatus is this machine's dot and word: lit while it reaches the
// Hub, as a machine online is; grey when it does not; as a node's while
// it runs agents for the Hub.
func joinedStatus(w *client.Workspace, ns nui.NodeState) (client.Status, string) {
	switch {
	case !ns.On && !linkUp(w):
		return client.StatusDone, nui.T("Not connected")
	case !ns.On:
		return client.StatusRunning, nui.T("Connected")
	case ns.Status == "online":
		return client.StatusRunning, nui.T("Online")
	case ns.Status == "error":
		return client.StatusError, nui.T("Offline")
	}
	return client.StatusWaiting, nui.T("Connecting")
}

// thisComputerCard is this computer, joined to another computer's Hub.
func thisComputerCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, tn nui.ThisNode, ns nui.NodeState) {
	k := nui.Tok(c)
	set := func(on bool) {
		pageStateOf(p.App).thisSwitch = nodeSwitch{busy: true}
		run := func() {
			err := tn.SetThisNode(on)
			p.App.Update(func() {
				pageStateOf(p.App).thisSwitch.busy = false
				if err != nil {
					pageStateOf(p.App).thisSwitch.err = nui.ErrText(err)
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
		if m.Item(nui.T("Set as Hub")).Chosen() {
			useThisAsHub(p, st, w, tn, ns)
		}
	}, nui.ContextLook(c))
	card.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			nui.Icon(c, "device", 18).TextColor(k.Text2)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				// Its name, as the Hub knows it once it runs agents there,
				// then the tag; the tag alone when the name is unknown.
				name := w.Here
				if ns.On && ns.Name != "" {
					name = ns.Name
				}
				ui.Row(c).Gap(6).MinWidth(0).Height(20).Children(func() {
					if name != "" {
						ui.Text(c, nui.MachineName(name)).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					}
					nui.ThisMachineTag(c)
				})
				line := nui.T("Connected only")
				if ns.On {
					line = nui.T("Runs agents for {0}", w.Hub.Name)
				}
				if v := nui.ReleaseText(p.App.Platform().Release); v != "" {
					line += " · " + v
				}
				nui.Faint(c, line).SingleLine()
			})
			s, label := joinedStatus(w, ns)
			nui.Status(c, s, label)
		})
		// Running agents for the Hub needs full permission there; once on,
		// it can be turned off whatever the permission is now.
		if ns.Offered && (ns.On || can(w, "full")) {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					// What it means is the title's hover tip (SPEC §11.3); the
					// line under it says only its state.
					ui.Text(c, nui.T("Also run agents on this machine")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).
						Tooltip(nui.T("{0} can start agents here too", w.Hub.Name))
					var line string
					switch {
					case pageStateOf(p.App).thisSwitch.busy && !ns.On:
						line = nui.T("Stopping…")
					case !ns.On:
					case ns.Status == "online":
						line = nui.T("Online as \"{0}\"", ns.Name)
					case ns.Status == "error":
						line = ns.Error
					default:
						line = nui.T("Starting…")
					}
					if line != "" {
						t := ui.Text(c, line).FontSize(nui.FSSm).TextColor(k.Text2)
						if ns.Status == "error" && ns.On {
							t.TextColor(k.Red)
						}
					}
					if pageStateOf(p.App).thisSwitch.err != "" {
						nui.ErrorText(c, pageStateOf(p.App).thisSwitch.err)
					}
				})
				if pageStateOf(p.App).thisSwitch.busy {
					ui.Spinner(c).Size(14, 14)
				}
				on := ns.On
				tg := nui.Toggle(c, &on).Label(nui.T("Run agents here"))
				if pageStateOf(p.App).thisSwitch.busy || !ns.On && p.App.HubUnreachable() {
					tg.Disabled(true) // turning it on needs the Hub; off is here
				} else if tg.Changed() {
					if on {
						set(true)
					} else if n := liveHere(w, ns.Name); n > 0 {
						st.confirm(nui.T("Stop running agents here?"),
							nui.T("{0} conversations running here will stop.", n), nui.T("Stop"), func() { set(false) })
					} else {
						set(false)
					}
				}
			})
		}
		if nui.Btn(c, nui.T("Set as Hub"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			useThisAsHub(p, st, w, tn, ns)
		}
	})
}
