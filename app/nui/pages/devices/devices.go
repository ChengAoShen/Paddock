// Package devices is the native Devices page (frontend/src/pages/
// resources.tsx, Devices): the machines that run agents (this one, SSH
// nodes, nodes dialled in from behind NAT) and adding them, the phones
// and computers paired with this Hub and pairing another, and the Hubs
// this device can reach.
package devices

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "devices", Title: "Devices", MaxWidth: 100000, View: view})
}

// English names; shown through T.
var kindName = map[string]string{"hub": "Hub", "ssh": "Over SSH", "node": "Joined with an invite", "phone": "Phone", "desktop": "Desktop"}

var permName = map[string]string{"view": "View only", "approve": "Approve", "full": "Full"}

var routeName = map[string]string{"local": "This machine", "lan": "Direct (LAN)", "private": "Private network", "direct": "Direct",
	"relay": "Through the relay", "offline": "Offline"}

func tr(table map[string]string, k string) string {
	if v, ok := table[k]; ok {
		return nui.T(v)
	}
	return k
}

// pairWith is the pairing the phone's Me tab uses (nui.Pairing), asked
// for by its methods alone.
type pairWith interface {
	PairWith(offer string) (string, error)
}

type scanner interface {
	ScanPairingCode() error
}

type state struct {
	err string

	logs map[string]*string // a node's log while shown
	busy map[string]bool
	more map[string]bool // a machine's card unfolded: its programs and versions

	ask askState
	add addState
	hub hubState

	// rename: the machine (its node id, "local" for the Hub) being renamed.
	rename, renameTo string
	renameAsked      string // the ?rename= query already acted on

	hubs     []nui.HubSummary
	hubsRead bool
	code     string
	joining  bool
	hubErr   string

	asked string // the ?add= query already acted on

	upd hubUpdState // the joined Hub's update (hubupdate.go)

	lan       lanForm // the pool on the local network (poollend.go)
	relayBusy bool    // the relay's switch is being saved (relay.go)
	relayErr  string
}

// askState is a confirmation asked (revoke, remove, forget).
type askState struct {
	open                bool
	title, msg, confirm string
	do                  func()
}

func (st *state) confirm(title, msg, button string, do func()) {
	st.ask = askState{open: true, title: title, msg: msg, confirm: button, do: do}
}

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	root := ui.Column(c)
	st := ui.Local(root, "devices", func() state {
		return state{logs: map[string]*string{}, busy: map[string]bool{}, more: map[string]bool{}}
	})
	w := p.Workspace()
	pf := p.App.Platform()
	inShell := !pf.Browser
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		var nodes, paired []client.Device
		for _, d := range w.Devices {
			if d.Perm == "" {
				nodes = append(nodes, d)
			} else {
				paired = append(paired, d)
			}
		}
		dp, hasPairing := p.App.Backend().(nui.DevicePairing)
		// Pairing and managing devices: on this computer's own Hub, or
		// through the Hub of another computer this one joined, which makes
		// the code (the device then pairs with that Hub) and needs this
		// computer to have full permission there.
		canPair := inShell && !p.Phone && hasPairing
		manage := canPair && can(w, "full")
		manageNodes := inShell && (w.Source == "mock" || can(w, "full"))
		// While the Hub does not answer, what it does waits (the page shows
		// what it last said); this computer's own things do not.
		away := p.App.HubUnreachable()
		manage = manage && !away

		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Devices"))
		} else {
			nui.PageHeadBy(c, nui.T("Devices"), func() {
				ui.Row(c).Wrap().Children(func() {
					ui.Text(c, "Hub\u00a0").TextColor(k.Text2)
					ui.Text(c, w.Hub.Name).FontWeight(600).TextColor(k.Text)
					line := " · " + tr(routeName, w.Hub.Link)
					if w.Hub.Encrypted {
						line += " · " + nui.T("encrypted")
					}
					ui.Text(c, line).TextColor(k.Text2)
					if w.Hub.RelayLimit {
						ui.Text(c, " · "+nui.RelayBusy()).TextColor(k.OrangeFG)
					}
				})
			}, nil)
		}

		// Computers: this one first, the Hub with its badge. This
		// computer, joined to another computer's Hub, has a card of its
		// own (it can run agents for it too).
		tn, hasTN := p.App.Backend().(nui.ThisNode)
		joined := hasTN && inShell && !p.Phone && w.Source == "hub"
		var ns nui.NodeState
		if joined {
			ns = tn.ThisNodeState()
		}
		sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].This && !nodes[j].This })
		// Two areas on a computer: the machines that run agents, and the
		// phones and other clients paired to follow along.
		area := "machines"
		if !p.Phone {
			area = devicesArea(p)
			// The areas' switch, and the area's main action at its right.
			ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(0, 0, 14, 0).Children(func() {
				v := area
				if nui.Seg(c, &v, nui.Opts("machines", nui.T("Machines"), "phones", nui.T("Phones"))).Changed() {
					p.Replace("/devices?area=" + v)
				}
				ui.Row(c).Grow(1)
				if area == "machines" && manageNodes {
					addNodeButtons(c, p, st, away)
				}
			})
		}
		if area == "phones" {
			phonesArea(c, p, st, paired, manage, dp)
		} else {
			if p.Phone {
				nui.SectLabel(c, nui.T("Machines")).Margin(4, 0, 8, 0)
			}
			if away && manageNodes {
				nui.Faint(c, nui.T("Machines can be added or changed once {0} answers.", w.Hub.Name)).Margin(0, 0, 10, 0)
			}
			// Each card as tall as what it says: a card unfolded or with
			// more programs does not stretch the others of its row.
			g := nui.CardGrid(c, 290, 0, 12).AlignItems(ui.Start).Margin(0, 0, 22, 0)
			if p.Phone {
				g.Columns(1)
			}
			g.Children(func() {
				if joined {
					thisComputerCard(c.Key("this-computer"), p, st, w, tn, ns)
				}
				for _, d := range nodes {
					if joined && ns.Name != "" && strings.TrimPrefix(d.ID, "node:") == ns.Name {
						continue // this computer, shown first
					}
					nodeCard(c.Key(d.ID), p, st, w, d, manageNodes && !away)
				}
			})
			if p.Phone && len(paired) > 0 {
				// The phone: who else follows the Hub, read-only.
				nui.SectLabel(c, nui.T("Paired devices")).Margin(4, 0, 8, 0)
				nui.CardList(c, func() {
					for _, d := range paired {
						pairedRow(c.Key(d.ID), p, st, d, false, dp)
					}
				})
			}
			if pf, ok := p.App.Backend().(nui.PortForwards); ok && !p.Phone {
				forwardsSection(c, p, w, pf)
			}
			if hl, ok := p.App.Backend().(nui.HubLinks); ok && inShell {
				hubsSection(c, p, st, hl)
			}
			lanSection(c, p, st) // poollend.go
		}

		switch ui.AlertDialog(c, &st.ask.open, st.ask.title, st.ask.msg, nui.T("Cancel"), st.ask.confirm) {
		case 1:
			if st.ask.do != nil {
				st.ask.do()
			}
		}
		addNodeDialogs(c, p, st)
		makeHubDialog(c, p, st)
		renameDialog(c, p, st)
	})
}

// devicesArea is the area shown: as asked (?area=), else Machines.
func devicesArea(p *nui.Page) string {
	if p.Query("area") == "phones" {
		return "phones"
	}
	return "machines"
}

// phonesArea is Devices › Phones: Pair a phone beside the paired phones,
// and the other paired clients under their own heading.
func phonesArea(c *ui.Context, p *nui.Page, st *state, paired []client.Device, manage bool, dp nui.DevicePairing) {
	var phones, others []client.Device
	for _, d := range paired {
		switch {
		case d.Kind == "phone":
			phones = append(phones, d)
		case nodeNamed(p.Workspace(), d.Name) != nil:
			// It runs agents too: it is under Machines, once.
		default:
			others = append(others, d)
		}
	}
	ui.Row(c).Wrap().Gap(20).AlignItems(ui.Start).Margin(0, 0, 22, 0).Children(func() {
		ui.Column(c).Grow(.01).Basis(440).MinWidth(0).Children(func() {
			if w := p.Workspace(); p.App.HubUnreachable() && w.Source == "hub" {
				// The joined Hub makes the code: not while it is away.
				nui.Card(c).Padding(18, 20).Children(func() {
					nui.Faint(c, nui.T("A phone can be paired once {0} answers.", w.Hub.Name))
				})
				return
			}
			p.App.PairBlock(c)
		})
		if len(paired) == 0 {
			return
		}
		ui.Column(c).Grow(1).Basis(380).MinWidth(0).Gap(8).Children(func() {
			list := func(title string, ds []client.Device) {
				if len(ds) == 0 {
					return
				}
				nui.SectLabel(c, title).Margin(4, 0, 0, 0)
				nui.CardList(c, func() {
					for _, d := range ds {
						pairedRow(c.Key(d.ID), p, st, d, manage, dp)
					}
				})
			}
			list(nui.T("Paired phones"), phones)
			list(nui.T("Other clients"), others)
			if manage {
				nui.Faint(c, nui.T("Revoking signs a device out. It must pair again to come back."))
			}
			p.App.HidePairButton(c)
		})
	})
	relaySection(c, p, st) // relay.go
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

// can is lib.ts's can: what this device may do on the Hub.
func can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// nodeStatus is a node's dot and word.
func nodeStatus(d client.Device) (client.Status, string) {
	switch {
	case d.Status == "connecting":
		return client.StatusWaiting, nui.T("Connecting")
	case d.Online:
		return client.StatusRunning, nui.T("Online")
	case d.Error != "":
		return client.StatusError, nui.T("Offline")
	}
	return client.StatusDone, nui.T("Offline")
}

// pairedRow is a paired phone or computer.
func pairedRow(c *ui.Context, p *nui.Page, st *state, d client.Device, manage bool, dp nui.DevicePairing) {
	k := nui.Tok(c)
	w := p.Workspace()
	this := nui.IsThisDevice(w, d)
	row := ui.Row(c).MinHeight(48).Padding(0, 12).Gap(10)
	revokeMenu := revokeMenuFor(p, st, d, dp)
	if d.Revoked {
		row.Opacity(.55)
	}
	if d.PairedFrom != "" {
		row.Tooltip(nui.T("Paired from {0}", d.PairedFrom))
	}
	row.Children(func() {
		icon := "cpu"
		if d.Kind == "phone" {
			icon = "laptopcomputer.and.iphone"
		}
		nui.Icon(c, icon, 16).TextColor(k.Text2)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			// Its name and tags; then, quiet, its system and whether it is
			// online.
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, nui.MachineName(d.Name)).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
				if this {
					nui.ThisMachineTag(c)
				}
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				col := k.Text3
				if nui.DeviceOnline(w, d) && !d.Revoked {
					col = k.Green
				}
				nui.Dot(c, col, 6)
				nui.Faint(c, nui.DeviceLine(w, d)).SingleLine()
			})
		})
		// This machine's own record, on the Hub it joined: it cannot
		// change or revoke itself there (it forgets the Hub instead).
		if !manage || d.Revoked || this {
			ui.Text(c, tr(permName, d.Perm)).FontSize(nui.FSSm).TextColor(k.Text2).Shrink(0)
			return
		}
		perm := d.Perm
		var opts []nui.Option
		for _, v := range []string{"view", "approve", "full"} {
			opts = append(opts, nui.Option{Value: v, Label: tr(permName, v)})
		}
		if nui.Dropdown(c, &perm, opts, nui.DropdownOpts{Small: true}).Changed() {
			id := d.ID
			set := func() {
				go func() {
					err := dp.SetDevicePerm(id, perm)
					p.App.Update(func() {
						if err != nil {
							p.App.Toast(nui.ErrText(err))
						}
						p.App.Refresh()
					})
				}()
			}
			if d.Perm == "full" {
				// Not silently: it may be the device that manages the
				// others from afar.
				st.confirm(nui.T("Lower permission"), nui.T("Lower {0} to {1}? It can no longer start teams or manage devices.", d.Name, tr(permName, perm)), nui.T("Lower"), set)
			} else {
				set()
			}
		}
		nui.IconBtn(c, "more", nui.T("More"), 14).PopoverMenuButton(revokeMenu, nui.MenuLook(c))
	})
	if manage && !d.Revoked && !this {
		// A right click on the row gives the same menu as its "⋯".
		row.PopoverMenu(revokeMenu, nui.ContextLook(c))
	}
}

// revokeMenuFor is a paired device's "⋯" menu.
func revokeMenuFor(p *nui.Page, st *state, d client.Device, dp nui.DevicePairing) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item(nui.T("Revoke…")).Chosen() {
			id := d.ID
			st.confirm(nui.T("Revoke"), nui.T("Revoke {0}? It is signed out at once and must pair again to come back.", d.Name), nui.T("Revoke"), func() {
				go func() {
					err := dp.RevokeDevice(id)
					p.App.Update(func() {
						if err != nil {
							p.App.Toast(nui.ErrText(err))
						}
						p.App.Refresh()
					})
				}()
			})
		}
	}
}

// hubsSection lists the Hubs this device paired with, and joins another.
func hubsSection(c *ui.Context, p *nui.Page, st *state, hl nui.HubLinks) {
	k := nui.Tok(c)
	load := func() {
		go func() {
			h, err := hl.Hubs()
			p.App.Update(func() {
				st.hubsRead = true
				if err == nil {
					st.hubs = h
				}
			})
		}()
	}
	if !st.hubsRead {
		st.hubsRead = true
		load()
	}
	run := func(fn func() error) {
		go func() {
			err := fn()
			p.App.Update(func() {
				if err != nil {
					st.hubErr = nui.ErrText(err)
				}
				load()
			})
		}()
	}
	pw, canJoin := p.App.Backend().(pairWith)
	ui.Column(c).Margin(22, 0, 0, 0).Children(func() {
		nui.SectLabel(c, nui.T("Hubs this device can reach")).Margin(4, 0, 8, 0)
		nui.CardList(c, func() {
			for _, h := range st.hubs {
				ui.Row(c.Key(h.ID)).MinHeight(46).Padding(0, 12).Gap(10).Children(func() {
					nui.Icon(c, "link", 15).TextColor(k.Text2)
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, h.Name).FontWeight(600).TextColor(k.Text).SingleLine()
						line := tr(permName, h.Perm) + " · " + nui.T("paired {0}", nui.AgoText(h.PairedAt))
						if h.Route != "" {
							line += " · " + tr(routeName, h.Route)
						}
						nui.Faint(c, line).SingleLine()
					})
					id, name := h.ID, h.Name
					if h.Current {
						nui.Chip(c, "", nui.T("In use"))
					} else if nui.Btn(c, nui.T("Use"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						run(func() error { return hl.UseHub(id) })
					}
					if nui.Btn(c, nui.T("Forget"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
						st.confirm(nui.T("Forget"), nui.T("Forget {0}?", name), nui.T("Forget"), func() {
							run(func() error { return hl.ForgetHub(id) })
						})
					}
				})
			}
			sc, canScan := p.App.Backend().(scanner)
			if p.Phone && !canScan {
				return
			}
			ui.Row(c.Key("join")).MinHeight(52).Padding(0, 12).Gap(10).Children(func() {
				if p.Phone {
					if nui.Btn(c, nui.T("Scan a Hub's code"), "qrcode", nui.BtnPrimary, nui.BtnMd).Clicked() {
						run(sc.ScanPairingCode)
					}
					return
				}
				sent := false
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					sent = nui.PairLinkRow(c, &st.code, nui.T("Join"), st.joining || !canJoin, false)
				})
				if !sent {
					return
				}
				code, why := nui.PairLink(st.code)
				if why != "" {
					st.hubErr = why
					return
				}
				st.joining, st.hubErr = true, ""
				nui.PairWithLink(p.App, pw.PairWith, code, func(err error) {
					st.joining = false
					if err != nil {
						st.hubErr = nui.ErrText(err)
						return
					}
					st.code = ""
					load()
				})
			})
		})
		if st.hubErr != "" {
			nui.ErrorText(c, st.hubErr).Margin(8, 0, 0, 0)
		}
	})
}

// forwardsSection lists the ports forwarded to this computer (a localhost
// link of a conversation that runs on the Hub or a node, opened through
// the Hub), each with a button that closes it. Nothing shows while there
// are none.
func forwardsSection(c *ui.Context, p *nui.Page, w *client.Workspace, pf nui.PortForwards) {
	list := pf.PortForwards()
	if len(list) == 0 {
		return
	}
	k := nui.Tok(c)
	nui.SectLabel(c, nui.T("Forwarded ports")).Margin(22, 0, 8, 0)
	nui.CardList(c, func() {
		for _, f := range list {
			machine := f.Node
			if machine == "" {
				machine = w.Hub.Name
			}
			local := "127.0.0.1:" + strconv.Itoa(f.Local)
			ui.Row(c.Key(strconv.Itoa(f.Local))).Gap(10).AlignItems(ui.Center).MinHeight(46).Padding(0, 12).Children(func() {
				nui.Icon(c, "link", 14).TextColor(k.Text2)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, net.JoinHostPort(f.Host, strconv.Itoa(f.Port))).Font(nui.Mono).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine()
						ui.Text(c, nui.T("on {0}", machine)).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
					})
					sub := nui.T("Opens here as {0}", local)
					if f.Conns > 0 {
						sub += " · " + nui.T("{0} open", f.Conns)
					}
					nui.Faint(c, sub).SingleLine()
					if f.Error != "" {
						ui.Text(c, f.Error).FontSize(nui.FSXs).TextColor(k.Red)
					}
				})
				if nui.Btn(c, nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					c.Services().OpenURL("http://" + local + "/")
				}
				if nui.Btn(c, nui.T("Close port"), "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Stop forwarding this port")).Clicked() {
					if err := pf.ClosePortForward(f.Local); err != nil {
						p.App.Toast(nui.ErrText(err))
					}
				}
			})
		}
	})
}

// renameDialog renames a machine as shown (st.rename).
func renameDialog(c *ui.Context, p *nui.Page, st *state) {
	if st.rename == "" {
		return
	}
	k := nui.Tok(c)
	open := true
	save := func() {
		name, label := st.rename, strings.TrimSpace(st.renameTo)
		st.rename = ""
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.NodeAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return ops.RenameNode(ctx, name, label)
		}, nil)
	}
	nui.SheetDialog(c, &open, nui.T("Rename machine"), 400, func() {
		ui.Column(c).Gap(6).Children(func() {
			if nui.TextBox(c, &st.renameTo, "").AutoFocus().Submitted() {
				save()
			}
			ui.Text(c, nui.T("Only the name shown in Paddock. Empty for the default.")).FontSize(nui.FSSm).TextColor(k.Text2)
		})
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			open = false
		}
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
			save()
		}
	})
	if !open {
		st.rename = ""
	}
}
