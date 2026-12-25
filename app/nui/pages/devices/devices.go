// Package devices is the native Devices page (frontend/src/pages/
// resources.tsx, Devices): the machines that run agents (this one, SSH
// nodes, nodes dialled in from behind NAT) and adding them, the phones
// and computers paired with this Hub and pairing another, and the Hubs
// this device can reach.
package devices

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "devices", Title: "Devices", MaxWidth: 100000, View: view})
}

// confirm asks before do: revoke, remove, forget.
func confirm(p *nui.Page, title, msg, button string, do func()) {
	p.App.Confirm(nui.Question{Title: title, Text: msg, OK: button, Do: do})
}

// run does work off the main thread; then, on it, gets its error.
func run(p *nui.Page, work func() error, then func(error)) {
	p.App.Background(func() {
		err := work()
		p.App.Update(func() { then(err) })
	})
}

// toastAnd shows an error, and reads the workspace again either way.
func toastAnd(p *nui.Page) func(error) {
	return func(err error) {
		if err != nil {
			p.App.Toast(nui.ErrText(err))
		}
		p.App.Refresh()
	}
}

// inShell: the app itself, not the browser build.
func inShell(p *nui.Page) bool { return !p.App.Platform().Browser }

func full(p *nui.Page) bool { return nui.Can(p.Workspace(), "full") }

// sectHead is the label over one of the page's lists.
func sectHead(label string) { nui.SectLabel(label).Style(s.Margin(4, 0, 8, 0)) }

// section is one of the page's parts under the cards.
func section(fn func()) { ui.Column().Style(s.Margin(22, 0, 0, 0)).Children(fn) }

// errUnder is what went wrong with the list above it.
func errUnder(err *ui.Signal[string]) {
	ui.Show(func() bool { return err.Get() != "" }, func() { nui.ErrorText(err).Style(s.Margin(8, 0, 0, 0)) })
}

func view(p *nui.Page) {
	links(p)
	ui.Column().Children(func() {
		ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
			if p.Phone {
				nui.PhoneTitle(p, nui.T("Devices"))
				machinesArea(p)
				return
			}
			nui.PageHeadBy(nui.T("Devices"), func() { hubLine(p) }, nil)
			// Two areas on a computer: the machines that run agents, and
			// the phones and other clients paired to follow along.
			area := func() string {
				if p.Query("area") == "phones" {
					return "phones"
				}
				return "machines"
			}
			// The areas' switch, and the area's main action at its right.
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(0, 0, 14, 0)).Children(func() {
				nui.Seg(area, nui.Opts("machines", nui.T("Machines"), "phones", nui.T("Phones")), func(v string) { p.Replace("/devices?area=" + v) })
				ui.Spacer()
				ui.Show(func() bool { return area() == "machines" && manageNodes(p) }, func() {
					nui.Btn(nui.T("Add a machine"), "plus", nui.BtnDefault, nui.BtnSm).Disabled(p.App.HubUnreachable).OnClick(func() { openAdd(p, "") })
				})
			})
			ui.DynamicOn(area, func(area string) {
				if area == "phones" {
					phonesArea(p)
				} else {
					machinesArea(p)
				}
			})
		})
	})
}

// manageNodes: machines can be added and changed from here (while the Hub
// answers: HubUnreachable).
func manageNodes(p *nui.Page) bool {
	w := p.Workspace()
	return inShell(p) && w != nil && (w.Source == "mock" || nui.Can(w, "full"))
}

// links follows the page's deep links: ?rename=<machine> opens its rename
// sheet, ?add=ssh (the sidebar's Add a machine over SSH) and ?add=invite
// the form.
func links(p *nui.Page) {
	ui.Watch(func() string {
		if p.Workspace() == nil {
			return ""
		}
		return p.Query("rename")
	}, func(id, _ string) {
		if id == "" {
			return
		}
		for _, d := range p.Workspace().Devices {
			if renameID(d) == id {
				renameDialog(p, d)
			}
		}
		p.Replace("/devices")
	})
	ui.Watch(func() string { return p.Query("add") }, func(how, _ string) {
		if how == "ssh" || how == "invite" {
			openAdd(p, how)
		}
	})
}

// hubLine is the page's fact line: the Hub, and how this device reaches it.
func hubLine(p *nui.Page) {
	k := nui.Tok()
	soft := s.TextColor(k.Text2)
	ui.Row().Style(s.Wrap(true)).Children(func() {
		ui.Text("Hub\u00a0").Style(soft)
		ui.Text(nui.Pick(p, func(w *client.Workspace) string { return w.Hub.Name })).Style(s.FontWeight(600), s.TextColor(k.Text))
		ui.Text(nui.Pick(p, func(w *client.Workspace) string {
			line := " · " + nui.LinkName(w.Hub.Link)
			if w.Hub.Encrypted {
				line += " · " + nui.T("encrypted")
			}
			return line
		})).Style(soft)
		ui.Show(nui.Pick(p, func(w *client.Workspace) bool { return w.Hub.RelayLimit }), func() {
			ui.Text(" · " + nui.RelayBusy()).Style(s.TextColor(k.OrangeFG))
		})
	})
}

// machinesArea is Devices › Machines, and all of the page on a phone.
func machinesArea(p *nui.Page) {
	// This computer, joined to another computer's Hub, has a card of its
	// own (it can run agents for it too), before the others.
	tn, hasTN := p.App.Backend().(nui.ThisNode)
	joined := func() bool {
		w := p.Workspace()
		return hasTN && inShell(p) && !p.Phone && w != nil && w.Source == "hub"
	}
	here := ui.NewMemo(func() nui.NodeState {
		if !joined() {
			return nui.NodeState{}
		}
		return tn.ThisNodeState()
	})
	ids := nui.PickList(p, func(w *client.Workspace) []string {
		var first, rest []string
		name := here.Get().Name
		for _, d := range w.Devices {
			switch {
			case d.Perm != "", name != "" && strings.TrimPrefix(d.ID, "node:") == name:
				// a paired client; or this computer, shown first
			case d.This:
				first = append(first, d.ID)
			default:
				rest = append(rest, d.ID)
			}
		}
		return append(first, rest...)
	})
	hl, hasHubs := p.App.Backend().(nui.HubLinks)
	if p.Phone {
		// First what the phone follows and how it reaches it, and pairing
		// with another: Me's row of this page says the Hub's name.
		if hasHubs {
			hubsSection(p, hl)
		}
		sectHead(nui.T("Machines"))
	}
	nui.ShownLine(func() string {
		if !p.App.HubUnreachable() || !manageNodes(p) {
			return ""
		}
		return nui.T("Machines can be added or changed once {0} answers.", p.Workspace().Hub.Name)
	}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.Margin(0, 0, 10, 0))
	// The cards of a row are as tall as its tallest.
	grid := nui.CardGrid(290, 0, 12).Style(s.Margin(0, 0, 22, 0))
	if p.Phone {
		grid.Style(s.Columns(s.Repeat(1, s.Fr(1))))
	}
	grid.Children(func() {
		ui.Show(joined, func() { thisComputerCard(p, tn, here) })
		ui.For(ids, func(id string) string { return id }, func(id string) { nodeCard(p, id) })
	})
	if p.Phone {
		// Who else follows the Hub, read-only.
		pairedList(p, nui.T("Paired devices"), func(*client.Workspace, client.Device) bool { return true }, false)
	}
	if pf, ok := p.App.Backend().(nui.PortForwards); ok && !p.Phone {
		forwardsSection(p, pf)
	}
	if hasHubs && inShell(p) && !p.Phone {
		hubsSection(p, hl)
	}
	lanSection(p) // poollend.go
}

// device is the machine or paired device id of the workspace, followed.
func device(p *nui.Page, id string) *ui.Memo[client.Device] {
	return nui.PickList(p, func(w *client.Workspace) client.Device {
		i := slices.IndexFunc(w.Devices, func(d client.Device) bool { return d.ID == id })
		if i < 0 {
			return client.Device{}
		}
		return w.Devices[i]
	})
}
