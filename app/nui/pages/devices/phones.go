package devices

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// phonesArea is Devices › Phones: Pair a phone beside the paired phones,
// and the other paired clients under their own heading.
func phonesArea(p *nui.Page) {
	// Pairing and managing devices: on this computer's own Hub, or through
	// the Hub of another computer this one joined, which makes the code
	// (the device then pairs with that Hub) and needs this computer to
	// have full permission there. While the Hub does not answer, what it
	// does waits.
	_, hasPairing := p.App.Backend().(nui.DevicePairing)
	manage := func() bool { return inShell(p) && hasPairing && full(p) && !p.App.HubUnreachable() }
	waits := func() bool { return p.App.HubUnreachable() && p.Workspace().Source == "hub" }
	anyPaired := nui.Pick(p, func(w *client.Workspace) bool {
		return slices.ContainsFunc(w.Devices, func(d client.Device) bool { return d.Perm != "" })
	})
	ui.Row().Style(s.Wrap(true), s.Gap(20), s.Align(s.Start), s.Margin(0, 0, 22, 0)).Children(func() {
		// No column where there is nothing to pair with (the sample).
		ui.Show(func() bool { ok, why := p.App.CanPairPhone(); return ok || why != "" || waits() }, func() {
			ui.Column().Style(s.Grow(.01), s.Basis(440), s.MinWidth(0)).Children(func() {
				ui.Show(waits, func() {
					nui.Card().Style(s.Padding(18, 20)).Children(func() {
						nui.Faint(func() string { return nui.T("A phone can be paired once {0} answers.", p.Workspace().Hub.Name) })
					})
				}, func() { p.App.PairBlock(p) })
			})
		})
		ui.Show(anyPaired, func() {
			ui.Column().Style(s.Grow(1), s.Basis(380), s.MinWidth(0), s.Gap(8)).Children(func() {
				phone := func(_ *client.Workspace, d client.Device) bool { return d.Kind == "phone" }
				other := func(w *client.Workspace, d client.Device) bool {
					// One that runs agents too is under Machines, once.
					return d.Kind != "phone" && nodeNamed(w, d.Name) == nil
				}
				ui.DynamicOn(manage, func(manage bool) {
					pairedList(p, nui.T("Paired phones"), phone, manage)
					pairedList(p, nui.T("Other clients"), other, manage)
					if manage {
						nui.Faint(nui.T("Revoking signs a device out. It must pair again to come back."))
					}
				})
				p.App.HidePairButton()
			})
		})
	})
	diskAccess(p)
	relaySection(p) // relay.go
}

// diskAccess advises Full Disk Access on a Mac that is the Hub and has not
// given it: far from it, nobody sees the system's prompts, which hold the
// agents until they are answered. Given, the card is gone.
func diskAccess(p *nui.Page) {
	da, ok := p.App.Backend().(nui.DiskAccess)
	if !ok || !inShell(p) {
		return
	}
	needs := nui.Load(p, "devices:disk-access", func(context.Context, client.Source) (bool, error) { return da.NeedsDiskAccess(), nil })
	ui.Show(func() bool { return p.Workspace().Source != "hub" && needs.Ready() && needs.Value() }, func() {
		nui.CardList(func() {
			nui.SettingRowTip(nui.T("Allow Full Disk Access for remote use"), "",
				nui.T("Otherwise macOS may ask on this Mac's screen, and agents wait until someone clicks there. Turn on Paddock in the list; it may have to restart."), func() {
					nui.Btn(nui.T("Open System Settings"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() {
						run(p, da.OpenDiskAccess, func(err error) {
							if err != nil {
								p.App.Toast(nui.ErrText(err))
							}
						})
					})
				})
		}).Style(s.Margin(0, 0, 22, 0))
	})
}

// pairedList is the paired devices that are in, under title; none, nothing.
func pairedList(p *nui.Page, title string, in func(*client.Workspace, client.Device) bool, manage bool) {
	list := nui.PickList(p, func(w *client.Workspace) []paired {
		var out []paired
		for _, d := range w.Devices {
			if d.Perm != "" && in(w, d) {
				out = append(out, paired{d.ID, d.Name, d.Kind, d.Perm, d.PairedFrom, d.Revoked, nui.IsThisDevice(w, d)})
			}
		}
		return out
	})
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(8)).Children(func() {
			nui.SectLabel(title).Style(s.Margin(4, 0, 0, 0))
			nui.CardList(func() {
				ui.For(list, func(d paired) string { return d.id }, func(d paired) { pairedRow(p, d, manage) })
			})
		})
	})
}

// paired is a paired phone or computer, what of it seldom changes.
type paired struct {
	id, name, kind, perm, from string
	revoked, this              bool
}

// nodeNamed is the machine of the Hub (not a paired device) named name,
// if any: a computer that both runs agents and follows along is one.
func nodeNamed(w *client.Workspace, name string) *client.Device {
	if w == nil {
		return nil
	}
	for i, d := range w.Devices {
		if d.Perm == "" && d.Kind != "phone" && sameName(d, name) {
			return &w.Devices[i]
		}
	}
	return nil
}

// sameName: machine d (by its node name or the name shown) is name.
func sameName(d client.Device, name string) bool {
	n := nui.MachineName(name)
	return strings.EqualFold(nui.MachineName(strings.TrimPrefix(d.ID, "node:")), n) || strings.EqualFold(nui.MachineName(d.Name), n)
}

// clientPerm is the permission a machine of the Hub has as a paired
// client too, "" for none.
func clientPerm(w *client.Workspace, node client.Device) string {
	if w == nil || node.Kind == "hub" {
		return ""
	}
	for _, d := range w.Devices {
		if d.Perm != "" && !d.Revoked && d.Kind != "phone" && sameName(node, d.Name) {
			return d.Perm
		}
	}
	return ""
}

// pairedRow is a paired phone or computer.
func pairedRow(p *nui.Page, d paired, manage bool) {
	k := nui.Tok()
	// This machine's own record, on the Hub it joined: it cannot change or
	// revoke itself there (it forgets the Hub instead).
	manage = manage && !d.revoked && !d.this
	now := device(p, d.id)
	online := func() bool { return nui.DeviceOnline(p.Workspace(), now.Get()) && !d.revoked }
	row := ui.Row().Style(s.MinHeight(48), s.Padding(0, 12), s.Gap(10))
	if d.revoked {
		row.Style(s.Opacity(.55))
	}
	row.Children(func() {
		icon := "cpu"
		if d.kind == "phone" {
			icon = "laptopcomputer.and.iphone"
		}
		nui.Icon(icon, 16).Style(s.TextColor(k.Text2))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			// Its name and tags; then, quiet, its system and whether it is
			// online.
			ui.Row().Style(s.Gap(8)).Children(func() {
				name := ui.Text(nui.MachineName(d.name)).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1))
				if d.from != "" {
					name.Tooltip(nui.T("Paired from {0}", d.from))
				}
				if d.this {
					nui.ThisMachineTag()
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				nui.Dot(k.Text3, 6).Style(s.When(online, s.Background(k.Green)))
				nui.Faint(func() string { return nui.DeviceLine(p.Workspace(), now.Get()) }).Style(s.SingleLine(true))
			})
		})
		if !manage {
			ui.Text(nui.PermName(d.perm)).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.NoShrink(true))
			return
		}
		var opts []nui.Option
		for _, v := range []string{"view", "approve", "full"} {
			opts = append(opts, nui.Option{Value: v, Label: nui.PermName(v)})
		}
		nui.Dropdown(func() string { return now.Get().Perm }, opts, nui.DropdownOpts{Small: true}, func(perm string) { setPerm(p, d, perm) })
		nui.MenuButton(nui.IconBtn("more", nui.T("More"), 14), revokeMenu(p, d), nui.MenuEnd)
	})
	if manage {
		// A right click on the row gives the same menu as its "⋯".
		nui.ContextMenu(row, revokeMenu(p, d))
	}
}

func setPerm(p *nui.Page, d paired, perm string) {
	if perm == d.perm {
		return
	}
	set := func() {
		run(p, func() error { return p.App.Backend().(nui.DevicePairing).SetDevicePerm(d.id, perm) }, toastAnd(p))
	}
	if d.perm != "full" {
		set()
		return
	}
	// Not silently: it may be the device that manages the others from afar.
	p.App.Confirm(nui.Question{Title: nui.T("Lower permission"), Text: nui.T("Lower {0} to {1}? It can no longer start teams or manage devices.", d.name, nui.PermName(perm)), OK: nui.T("Lower"), Safe: true, Do: set})
}

// revokeMenu is a paired device's "⋯" menu.
func revokeMenu(p *nui.Page, d paired) func(m *nui.Menu) {
	return func(m *nui.Menu) {
		m.Item(nui.T("Revoke…")).OnClick(func() {
			confirm(p, nui.T("Revoke"), nui.T("Revoke {0}? It is signed out at once and must pair again to come back.", d.name), nui.T("Revoke"), func() {
				run(p, func() error { return p.App.Backend().(nui.DevicePairing).RevokeDevice(d.id) }, toastAnd(p))
			})
		})
	}
}
