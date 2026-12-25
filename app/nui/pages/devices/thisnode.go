package devices

import (
	s "github.com/egoist/mygo/style"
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

// nodeSwitch is the switch's work under way; it is there again when the
// page is.
type nodeSwitch struct {
	busy *ui.Signal[bool]
	err  *ui.Signal[string]
}

func switchOf(a *nui.App) *nodeSwitch {
	return nui.StateOf(a, "pages.devices", func() *nodeSwitch { return &nodeSwitch{ui.NewSignal(false), ui.NewSignal("")} })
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
func useThisAsHub(p *nui.Page, tn nui.ThisNode, ns nui.NodeState) {
	w := p.Workspace()
	msg := nui.T("This machine leaves {0}'s network. Conversations and subscriptions on {0} stay there.", w.Hub.Name)
	n := liveHere(w, ns.Name)
	stops := ns.On && n > 0
	if stops {
		msg = nui.T("{0} conversations running here will stop.", n) + " " + msg
	}
	p.App.Confirm(nui.Question{Title: nui.T("Set this machine as the Hub?"), Text: msg, OK: nui.T("Use this machine"), Safe: !stops, Do: func() {
		run(p, func() error {
			if ns.On {
				return tn.SetThisNode(false)
			}
			return nil
		}, func(err error) {
			if err != nil {
				p.App.Toast(nui.ErrText(err))
				return
			}
			p.App.SetSource("live")
			p.App.Refresh()
		})
	}})
}

// linkUp: this machine reaches the Hub it joined.
func linkUp(w *client.Workspace) bool { return w.Hub.Online && w.Hub.Link != "offline" }

// joinedStatus is this machine's dot and word: lit while it reaches the
// Hub, as a machine online is; grey when it does not; as a node's while
// it runs agents for the Hub.
func joinedStatus(w *client.Workspace, ns nui.NodeState) (nui.Tone, string) {
	switch {
	case !ns.On && !linkUp(w):
		return nui.ToneGray, nui.T("Not connected")
	case !ns.On:
		return nui.ToneOK, nui.T("Connected")
	case ns.Status == "online":
		return nui.ToneOK, nui.T("Online")
	case ns.Status == "error":
		return nui.ToneError, nui.T("Offline")
	}
	return nui.ToneWarn, nui.T("Connecting")
}

// thisComputerCard is this computer, joined to another computer's Hub.
func thisComputerCard(p *nui.Page, tn nui.ThisNode, at *ui.Memo[nui.NodeState]) {
	k := nui.Tok()
	asHub := func() { useThisAsHub(p, tn, at.Get()) }
	card := machineCard("device", func() {
		type face struct {
			name, line string
			tone       nui.Tone
			status     string
		}
		ui.DynamicOn(nui.Pick(p, func(w *client.Workspace) face {
			// Its name, as the Hub knows it once it runs agents there, then
			// the tag; the tag alone when the name is unknown.
			ns := at.Get()
			f := face{name: w.Here, line: nui.T("Connected only")}
			if ns.On {
				f.line = nui.T("Runs agents for {0}", w.Hub.Name)
				if ns.Name != "" {
					f.name = ns.Name
				}
			}
			if f.name != "" {
				f.name = nui.MachineName(f.name)
			}
			if v := nui.ReleaseText(p.App.Platform().Release); v != "" {
				f.line += " · " + v
			}
			f.tone, f.status = joinedStatus(w, ns)
			return f
		}).Get, func(f face) {
			ui.Column().Style(s.Gap(3), s.MinWidth(0)).Children(func() {
				cardName(f.name, func() { nui.ThisMachineTag() }, func() { nui.Presence(f.tone, f.status) })
				nui.Faint(f.line).Style(s.SingleLine(true))
			})
		})
		// Running agents for the Hub needs full permission there; once on,
		// it can be turned off whatever the permission is now.
		ui.Show(func() bool { ns := at.Get(); return ns.Offered && (ns.On || full(p)) }, func() { runHere(p, tn, at) })
		nui.Btn(nui.T("Set as Hub"), "", nui.BtnGhost, nui.BtnSm).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 0, -10), s.TextColor(k.Text)).OnClick(asHub)
	})
	nui.ContextMenu(card, func(m *nui.Menu) { m.Item(nui.T("Set as Hub")).OnClick(asHub) })
}

// runHere is the switch that runs agents here too, for the joined Hub.
func runHere(p *nui.Page, tn nui.ThisNode, at *ui.Memo[nui.NodeState]) {
	k, st := nui.Tok(), switchOf(p.App)
	failed := func() bool { return at.Get().On && at.Get().Status == "error" }
	set := func(on bool) {
		st.busy.Set(true)
		st.err.Set("")
		run(p, func() error { return tn.SetThisNode(on) }, func(err error) {
			st.busy.Set(false)
			if err != nil {
				st.err.Set(nui.ErrText(err))
			}
			p.App.Refresh()
		})
	}
	ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			// What it means is the title's hover tip (SPEC §11.3); the line
			// under it says only its state.
			ui.Text(nui.T("Also run agents on this machine")).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text)).
				Tooltip(func() string { return nui.T("{0} can start agents here too", p.Workspace().Hub.Name) })
			nui.ShownLine(func() string {
				ns := at.Get()
				switch {
				case st.busy.Get() && !ns.On:
					return nui.T("Stopping…")
				case !ns.On:
					return ""
				case ns.Status == "online":
					return nui.T("Online as \"{0}\"", ns.Name)
				case ns.Status == "error":
					return ns.Error
				}
				return nui.T("Starting…")
			}, nil, s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.When(failed, s.TextColor(k.Red)))
			ui.Show(func() bool { return st.err.Get() != "" }, func() { nui.ErrorText(st.err) })
		})
		ui.Show(st.busy, func() { ui.Spinner().Style(s.Width(14), s.Height(14)) })
		nui.Toggle(func() bool { return at.Get().On }, func(on bool) {
			if n := liveHere(p.Workspace(), at.Get().Name); !on && n > 0 {
				confirm(p, nui.T("Stop running agents here?"), nui.T("{0} conversations running here will stop.", n), nui.T("Stop"), func() { set(false) })
				return
			}
			set(on)
		}).Label(nui.T("Run agents here")).Disabled(func() bool {
			return st.busy.Get() || !at.Get().On && p.App.HubUnreachable() // turning it on needs the Hub; off is here
		})
	})
}
