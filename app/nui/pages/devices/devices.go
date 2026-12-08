// Package devices is the native Devices page (frontend/src/pages/
// resources.tsx, Devices): the machines that run agents (this one, SSH
// nodes, nodes dialled in from behind NAT) and adding them, the phones
// and computers paired with this Hub and pairing another, and the Hubs
// this device can reach.
package devices

import (
	"context"
	"errors"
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
var kindName = map[string]string{"hub": "Hub", "ssh": "Over SSH", "node": "Joined with an invite", "phone": "Phone", "desktop": "Computer"}

var permName = map[string]string{"view": "View only", "approve": "Approve", "full": "Full"}

var routeName = map[string]string{"local": "This computer", "lan": "Local network", "private": "Private network", "direct": "Direct",
	"relay": "Relay (end-to-end encrypted)", "offline": "Offline"}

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
	perm  string
	offer *nui.PairingOffer
	qr    ui.ImageSource
	err   string

	logs map[string]*string // a node's log while shown
	busy map[string]bool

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
		return state{perm: "approve", logs: map[string]*string{}, busy: map[string]bool{}}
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
		viaHub := w.Source == "hub"
		manageNodes := inShell && (w.Source == "mock" || can(w, "full"))

		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Devices"))
		} else {
			ui.Column(c).Gap(4).Margin(4, 0, 16, 0).Children(func() {
				ui.Text(c, nui.T("Devices")).FontSize(nui.FSH1).Bold().LetterSpacing(-0.24).TextColor(k.Text)
				ui.Row(c).Wrap().Children(func() {
					ui.Text(c, "Hub\u00a0").TextColor(k.Text2)
					ui.Text(c, w.Hub.Name).FontWeight(600).TextColor(k.Text)
					line := " · " + tr(routeName, w.Hub.Link)
					if w.Hub.Encrypted {
						line += " · " + nui.T("encrypted")
					}
					ui.Text(c, line).TextColor(k.Text2)
				})
			})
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
		ui.Row(c).Gap(8).Margin(4, 0, 8, 0).Children(func() {
			nui.SectLabel(c, nui.T("Computers")).Grow(1)
			if manageNodes && !p.Phone {
				addNodeButtons(c, p, st)
			}
		})
		g := nui.CardGrid(c, 290, 0, 12).Margin(0, 0, 22, 0)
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
				nodeCard(c.Key(d.ID), p, st, w, d, manageNodes)
			}
		})

		// Paired phones and computers.
		ui.Row(c).Gap(8).Margin(4, 0, 8, 0).Children(func() {
			nui.SectLabel(c, nui.T("Paired phones and computers")).Grow(1)
			if manage {
				nui.Seg(c, &st.perm, nui.Opts("view", nui.T("View"), "approve", nui.T("Approve"), "full", nui.T("Full")))
				if nui.Btn(c, nui.T("Pair a device"), "qrcode", nui.BtnPrimary, nui.BtnSm).Clicked() {
					st.err = ""
					perm := st.perm
					go func() {
						off, err := dp.CreatePairingOffer(perm)
						var img ui.ImageSource
						if err == nil && off != nil && len(off.QR) > 0 {
							img, _ = ui.DecodeImage(off.QR)
						}
						p.App.Update(func() {
							if err != nil {
								st.err = nui.ErrText(err)
								return
							}
							st.offer, st.qr = off, img
						})
					}()
				}
			}
		})
		if canPair && viaHub && !manage {
			nui.Faint(c, nui.T("Pairing a phone needs full permission on this network's Hub ({0}): pair it there, or ask for full permission.", w.Hub.Name)).Margin(0, 0, 10, 0)
		}
		if st.err != "" {
			nui.ErrorText(c, st.err).Margin(0, 0, 10, 0)
		}
		if st.offer != nil {
			offerCard(c, p, st, w, viaHub)
		}
		if len(paired) == 0 {
			nui.Card(c).Children(func() {
				nui.Empty(c, nui.T("No paired devices"), func() {
					ui.Text(c, nui.T("Pair a phone to approve from anywhere: it reaches this Hub on the local network, a private network or through the relay.")).TextAlign(ui.Center)
				})
			})
		} else {
			nui.CardList(c, func() {
				for _, d := range paired {
					pairedRow(c.Key(d.ID), p, st, d, manage, dp)
				}
			})
		}

		if pf, ok := p.App.Backend().(nui.PortForwards); ok && !p.Phone {
			forwardsSection(c, p, w, pf)
		}

		if hl, ok := p.App.Backend().(nui.HubLinks); ok && inShell {
			hubsSection(c, p, st, hl)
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

// nodeCard is a machine that runs agents (NodeCard).
func nodeCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, d client.Device, manage bool) {
	k := nui.Tok(c)
	name := d.Name
	if strings.HasPrefix(d.ID, "node:") {
		name = strings.TrimPrefix(d.ID, "node:")
	}
	isNode := strings.HasPrefix(d.ID, "node:") && d.Kind != "hub"
	busy := st.busy[d.ID]
	act := func(fn func(ctx context.Context, ops client.NodeOps) error) {
		st.busy[d.ID] = true
		p.App.Do(func(ctx context.Context, s client.Source) error {
			defer p.App.Update(func() { delete(st.busy, d.ID) })
			ops, ok := s.(client.NodeOps)
			if !ok {
				return client.ErrUnsupported
			}
			return fn(ctx, ops)
		}, nil)
	}
	card := nui.Card(c).Padding(14, 16).Gap(8).MinWidth(0)
	// Machines (not paired phones or computers) rename on a right click;
	// the Hub itself is "local".
	if manage && d.Kind != "phone" && d.Kind != "desktop" {
		id := strings.TrimPrefix(d.ID, "node:")
		if d.Kind == "hub" {
			id = "local"
		}
		card.PopoverMenu(func(m *ui.Menu) {
			if m.Item(nui.T("Rename…")).Chosen() {
				st.rename, st.renameTo = id, d.Name
			}
			// A computer reached over SSH can become the Hub; the Hub
			// itself has nothing to become.
			if d.Kind == "ssh" && d.Address != "" && canMakeHub(p) && m.Item(nui.T("Make this the Hub…")).Chosen() {
				openMakeHub(st, d.Address)
			}
		}, nui.ContextLook(c))
	}
	card.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			icon := "cpu"
			if d.Kind == "phone" {
				icon = "laptopcomputer.and.iphone"
			}
			nui.Icon(c, icon, 18).TextColor(k.Text2)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				// As high as a chip, so that cards with one or none align.
				ui.Row(c).Gap(6).MinWidth(0).Height(20).Children(func() {
					ui.Text(c, d.Name).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					if d.Kind == "hub" {
						nui.Chip(c, "", nui.T("Hub"))
					}
					if d.This && w.Source != "hub" { // another computer's Hub is not this one
						nui.Chip(c, "", nui.T("This computer"))
					}
					if d.Outdated {
						nui.GoldChip(c, nui.T("Update on reconnect")).Tooltip(nui.T("Its agentd is older than the Hub's; reconnect to update it"))
					}
				})
				var line string
				if d.Kind != "hub" { // its badge says it
					line = tr(kindName, d.Kind)
				}
				if d.OS != "" {
					line = strings.TrimPrefix(line+" · "+d.OS, " · ")
				}
				if d.Address != "" {
					line = strings.TrimPrefix(line+" · "+d.Address, " · ")
				}
				nui.Faint(c, line).SingleLine()
			})
			s, label := nodeStatus(d)
			nui.Status(c, s, label)
		})
		if d.Online {
			ui.Grid(c).ColumnTracks(ui.Fixed(54), ui.Fr(1), ui.Fixed(74)).GapX(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("Load")).FontSize(nui.FSSm).TextColor(k.Text2)
				nui.LoadBar(c, float32(min(100, d.Load*100)))
				n := nui.T("{0} sessions", d.Agents)
				if d.Agents == 1 {
					n = nui.T("{0} session", d.Agents)
				}
				ui.Text(c, n).FontSize(nui.FSXs).TextColor(k.Text2).TextAlign(ui.End).SingleLine()
			})
		} else {
			msg := nui.T("Not connected yet")
			switch {
			case d.Error != "":
				msg = d.Error
			case !d.LastSeen.IsZero():
				msg = nui.T("Last seen {0}", nui.AgoText(d.LastSeen))
			}
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.Text3)
		}
		if len(d.Programs) > 0 {
			ui.Row(c).Wrap().Gap(4).Children(func() {
				for _, id := range d.Programs {
					pname, icon := id, id
					for _, pr := range w.Programs {
						if pr.ID == id {
							pname, icon = pr.Name, pr.Icon
						}
					}
					ui.Row(c.Key(id)).Height(20).Padding(0, 7).Gap(4).Radius(nui.RTag).Background(k.Well).Tooltip(pname).Children(func() {
						nui.Logo(c, icon, pname, 11)
						ui.Text(c, pname).FontSize(nui.FS2xs).FontWeight(500).TextColor(k.Text2).SingleLine()
					})
				}
			})
		}
		if d.Agentd != "" {
			ui.Text(c, "agentd "+d.Agentd).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3)
		}
		if term, ok := p.App.Backend().(nui.Terminals); ok && !p.Phone && d.Online && d.Kind != "phone" && can(w, "full") {
			ui.Row(c).Gap(4).Children(func() {
				if nui.Btn(c, nui.T("Terminal"), "terminal", nui.BtnDefault, nui.BtnSm).Clicked() {
					node := name
					if d.This {
						node = ""
					}
					if err := term.OpenMachineShell(node, d.Name); err != nil {
						p.App.Toast(nui.ErrText(err))
					}
				}
				nui.Faint(c, nui.T("A shell in its home folder"))
			})
		}
		if manage && isNode {
			ui.Row(c).Gap(4).Children(func() {
				if nui.Btn(c, nui.T("Reconnect"), "", nui.BtnDefault, nui.BtnSm).Disabled(busy).Clicked() && !busy {
					act(func(ctx context.Context, ops client.NodeOps) error { return ops.ReconnectNode(ctx, name) })
				}
				label := nui.T("Logs")
				if st.logs[d.ID] != nil {
					label = nui.T("Hide logs")
				}
				if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Clicked() {
					if st.logs[d.ID] != nil {
						delete(st.logs, d.ID)
					} else {
						id := d.ID
						src := p.App.Backend().Source()
						go func() {
							var s string
							err := client.ErrUnsupported
							if ops, ok := src.(client.NodeOps); ok {
								s, err = ops.NodeLogs(context.Background(), name)
							}
							p.App.Update(func() {
								if err != nil {
									p.App.Toast(nui.ErrText(err))
									return
								}
								st.logs[id] = &s
							})
						}()
					}
				}
				ui.Box(c).Grow(1)
				if nui.Btn(c, nui.T("Remove"), "", nui.BtnDanger, nui.BtnSm).Disabled(busy).Clicked() && !busy {
					st.confirm(nui.T("Remove"), nui.T("Remove {0}? Its agentd is stopped; sessions on it end.", d.Name), nui.T("Remove"), func() {
						act(func(ctx context.Context, ops client.NodeOps) error { return ops.RemoveNode(ctx, name) })
					})
				}
			})
		}
		if l := st.logs[d.ID]; l != nil {
			text := *l
			if text == "" {
				text = nui.T("The log is empty.")
			}
			nui.Scroll(c).MaxHeight(220).Radius(6).Background(k.Well).Children(func() {
				ui.Text(c, text).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Padding(8).Selectable()
			})
		}
	})
}

// offerCard shows a pairing code to scan.
func offerCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, viaHub bool) {
	k := nui.Tok(c)
	off := st.offer
	nui.Card(c).Padding(14, 16).Margin(0, 0, 12, 0).Children(func() {
		ui.Row(c).Gap(20).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Size(168, 168).Padding(6).Radius(8).Background(ui.RGB(255, 255, 255)).Border(1, k.Hairline).Shrink(0).Children(func() {
				if st.qr != nil {
					ui.Image(c, st.qr).Fill().Label(nui.T("Pairing code"))
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Text(c, nui.T("Scan with the Paddock app")).FontSize(nui.FSH2).Bold().TextColor(k.Text)
				ui.Text(c, nui.T("Me › Pair with a Hub, then point the camera here. The code works once, until {0}, and gives {1} permission.",
					off.Expires.Local().Format("15:04"), tr(permName, off.Perm))).FontSize(nui.FSSm).TextColor(k.Text2)
				if viaHub {
					// The code is the Hub's: the phone joins its network.
					ui.Text(c, nui.T("The phone pairs with {0}, the Hub of this network, not with this computer.", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text)
				}
				relay := nui.T("The relay is off: the phone reaches this Hub on the same or a private network (Settings › Phones & remote).")
				switch {
				case off.Relay != "":
					relay = nui.T("Away from this network the phone goes through the relay; it sees only encrypted bytes.")
				case viaHub:
					relay = nui.T("The Hub's relay is off: the phone reaches it on the same or a private network.")
				}
				ui.Text(c, relay).FontSize(nui.FSSm).TextColor(k.Text2)
				ui.Text(c, nui.T("Another computer: copy the link, then paste it there under Devices › Hubs this device can reach.")).FontSize(nui.FSSm).TextColor(k.Text)
				if !viaHub { // else the Hub completes it
					nui.Faint(c, nui.T("Keep Paddock open until the device has paired."))
				}
				ui.Row(c).Gap(6).Children(func() {
					if nui.Btn(c, nui.T("Copy link"), "link", nui.BtnDefault, nui.BtnSm).Clicked() {
						c.WriteClipboard(off.URL)
						p.App.Toast(nui.T("Copied"))
					}
					if nui.Btn(c, nui.T("Done"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						st.offer, st.qr = nil, nil
					}
				})
			})
		})
	})
}

// pairedRow is a paired phone or computer.
func pairedRow(c *ui.Context, p *nui.Page, st *state, d client.Device, manage bool, dp nui.DevicePairing) {
	k := nui.Tok(c)
	row := ui.Row(c).MinHeight(48).Padding(0, 12).Gap(10)
	if d.Revoked {
		row.Opacity(.55)
	}
	row.Children(func() {
		icon := "cpu"
		if d.Kind == "phone" {
			icon = "laptopcomputer.and.iphone"
		}
		nui.Icon(c, icon, 16).TextColor(k.Text2)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, d.Name).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
				if d.This {
					nui.Chip(c, "", nui.T("This computer"))
				}
				switch {
				case d.Revoked:
					nui.Chip(c, "", nui.T("Revoked"))
				case d.Online:
					nui.Status(c, client.StatusRunning, nui.T("Online"))
				default:
					nui.Status(c, client.StatusDone, nui.T("Offline"))
				}
			})
			line := d.OS
			if d.Route != "" {
				line += " · " + nui.T("last via {0}", tr(routeName, d.Route))
			}
			if !d.LastSeen.IsZero() {
				line += " · " + nui.T("seen {0}", nui.AgoText(d.LastSeen))
			}
			if d.PairedFrom != "" {
				line += " · " + nui.T("Paired from {0}", d.PairedFrom)
			}
			nui.Faint(c, strings.TrimPrefix(line, " · ")).SingleLine()
		})
		// This computer's own record, on the Hub it joined: it cannot change
		// or revoke itself there (it forgets the Hub instead).
		if manage && !d.Revoked && !d.This {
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
					st.confirm(nui.T("Lower permission"), nui.T("Lower {0} to {1}? It can no longer start tasks, pair devices or manage them.", d.Name, tr(permName, perm)), nui.T("Lower"), set)
				} else {
					set()
				}
			}
			if nui.Btn(c, nui.T("Revoke"), "", nui.BtnDanger, nui.BtnSm).Clicked() {
				id := d.ID
				st.confirm(nui.T("Revoke"), nui.T("Revoke {0}? It is disconnected at once and cannot reconnect.", d.Name), nui.T("Revoke"), func() {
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
		} else {
			nui.Chip(c, "", tr(permName, d.Perm))
		}
	})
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
				nui.TextBox(c, &st.code, nui.T("paddock://pair?o=…  (from paddock pair on the Hub)")).Font(nui.Mono).Grow(1).MinWidth(0)
				ok := canJoin && strings.HasPrefix(st.code, "paddock://") && !st.joining
				if nui.Btn(c, nui.T("Join"), "", nui.BtnDefault, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					st.joining, st.hubErr = true, ""
					code := st.code
					go func() {
						_, err := pw.PairWith(code)
						p.App.Update(func() {
							st.joining = false
							if err != nil {
								st.hubErr = nui.ErrText(err)
								return
							}
							st.code = ""
							load()
						})
					}()
				}
			})
		})
		if st.hubErr != "" {
			nui.ErrorText(c, st.hubErr).Margin(8, 0, 0, 0)
		}
	})
}

// ── Adding a machine ────────────────────────────────────────

// addState is AddNode's: an SSH host the Hub deploys agentd to, or an
// invite code for a machine that dials in.
type addState struct {
	ssh, invite bool
	host, name  string
	trustHost   string
	fingerprint string
	// password: the host refused every key; asked once to install the
	// Hub's own key there, never stored.
	needPassword, refused bool
	password              string
	// hosts: the Hub's ssh config, offered to pick from; picked is the
	// one chosen (its alias is what connects, keeping its config).
	hosts       []client.SSHHost
	hostsLoaded bool
	picked      *client.SSHHost
	inv         *client.NodeInvite
	busy        bool
	err         string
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
			ops, ok := s.(client.NodeOps)
			if !ok {
				return client.ErrUnsupported
			}
			return ops.RenameNode(ctx, name, label)
		}, nil)
	}
	nui.SheetDialog(c, &open, nui.T("Rename computer"), 400, func() {
		ui.Column(c).Gap(6).Children(func() {
			if nui.TextBox(c, &st.renameTo, "").AutoFocus().Submitted() {
				save()
			}
			ui.Text(c, nui.T("Only how it is shown in Paddock; leave empty for the default.")).FontSize(nui.FSSm).TextColor(k.Text2)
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

// addNodeButtons is Add a computer: over SSH, or (from its sheet) with an
// invite code for one this computer cannot reach.
func addNodeButtons(c *ui.Context, p *nui.Page, st *state) {
	if nui.Btn(c, nui.T("Add a computer"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
		st.add = addState{ssh: true}
	}
}

func makeInvite(p *nui.Page, st *state) {
	st.add = addState{invite: true, busy: true}
	a := &st.add
	name := strings.TrimSpace(a.name)
	src := p.App.Backend().Source()
	go func() {
		var inv *client.NodeInvite
		err := client.ErrUnsupported
		if ops, ok := src.(client.NodeOps); ok {
			inv, err = ops.InviteNode(context.Background(), name)
		}
		p.App.Update(func() {
			a.busy = false
			if err != nil {
				a.err = nui.ErrText(err)
				return
			}
			a.inv = inv
		})
	}()
}

func joinCommand(inv *client.NodeInvite) string {
	s := "paddock node join "
	if inv.Listen != "" {
		s += inv.Listen + " "
	}
	return s + inv.Code
}

func addNodeDialogs(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	a := &st.add
	// /devices?rename=<id> (the sidebar's Rename…) opens the rename sheet.
	if q := p.Query("rename"); q != "" && q != st.renameAsked && p.App.Workspace() != nil {
		st.renameAsked = q
		for _, d := range p.App.Workspace().Devices {
			id := strings.TrimPrefix(d.ID, "node:")
			if d.Kind == "hub" {
				id = "local"
			}
			if id == q {
				st.rename, st.renameTo = q, d.Name
			}
		}
		p.Replace("/devices")
	} else if q == "" {
		st.renameAsked = ""
	}
	// /devices?add=ssh (the sidebar's Add a machine over SSH) opens the form.
	if q := p.Query("add"); q != st.asked {
		st.asked = q
		switch q {
		case "ssh":
			st.add = addState{ssh: true}
		case "invite":
			makeInvite(p, st)
		}
	}
	closed := func() {
		st.add = addState{}
		if st.asked != "" {
			st.asked = ""
			p.Replace("/devices")
		}
	}
	add := func(fp string) {
		a.busy, a.err = true, ""
		host, name := strings.TrimSpace(a.host), strings.TrimSpace(a.name)
		if a.picked != nil && host == sshTarget(*a.picked) {
			host = a.picked.Alias // connects through its config entry: keys, port, jumps
		}
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.NodeOps)
			if !ok {
				p.App.Update(func() { a.busy = false })
				return client.ErrUnsupported
			}
			err := ops.AddNode(ctx, host, name, fp, a.password)
			var pe *client.PasswordError
			if errors.As(err, &pe) {
				p.App.Update(func() {
					a.busy, a.err = false, ""
					a.needPassword, a.refused, a.password = true, pe.Refused, ""
				})
				return nil
			}
			var uh *client.UnknownHostError
			if errors.As(err, &uh) {
				p.App.Update(func() {
					a.busy, a.trustHost, a.fingerprint = false, uh.Host, uh.Fingerprint
					if a.trustHost == "" {
						a.trustHost = host
					}
				})
				return nil
			}
			p.App.Update(func() {
				a.busy = false
				if err != nil {
					a.err = nui.ErrText(err)
				} else {
					closed()
				}
			})
			return nil
		}, nil)
	}
	if a.ssh {
		open := true
		nui.SheetDialog(c, &open, nui.T("Add a computer"), 460, func() {
			ui.Column(c).Gap(12).Children(func() {
				switch {
				case a.fingerprint != "" && !a.needPassword:
					ui.Text(c, nui.T("First time connecting to {0}. To be sure it is really that computer, compare this fingerprint with the one the host shows:", a.trustHost)).
						FontSize(nui.FSSm).TextColor(k.Text)
					ui.Text(c, a.fingerprint).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Padding(8).Radius(6).Background(k.Well).Selectable()
					nui.Faint(c, nui.T("To see it, run on the host: {0}", "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"))
				case a.needPassword:
					ui.Text(c, nui.T("{0} did not accept any of your SSH keys. Enter its login password once: Paddock uses it only to install its own key there, and does not save it.", strings.TrimSpace(a.host))).
						FontSize(nui.FSSm).TextColor(k.Text)
					ui.Column(c).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Password"))
						if nui.TextBox(c, &a.password, "").Password().AutoFocus().Submitted() && a.password != "" && !a.busy {
							add(a.fingerprint)
						}
					})
					if a.refused {
						nui.ErrorText(c, nui.T("Wrong password, try again."))
					}
				default:
					ui.Text(c, nui.T("It joins this network and runs agents for the Hub. Paddock reaches it over SSH and installs itself there.")).FontSize(nui.FSSm).TextColor(k.Text2)
					ui.Row(c.Key("f:invite")).Gap(6).AlignItems(ui.Center).Children(func() {
						nui.Faint(c, nui.T("Cannot reach it from here?"))
						if nui.Btn(c, nui.T("Invite it with a code"), "link", nui.BtnGhost, nui.BtnSm).Clicked() {
							makeInvite(p, st)
						}
					})
					if !a.hostsLoaded {
						a.hostsLoaded = true
						src := p.App.Backend().Source()
						go func() {
							var hs []client.SSHHost
							if l, ok := src.(client.SSHHostLister); ok {
								hs, _ = l.SSHHosts(context.Background())
							}
							p.App.Update(func() { a.hosts = hs })
						}()
					}
					if len(a.hosts) > 0 {
						ui.Column(c.Key("f:hosts")).Gap(6).Children(func() {
							nui.SectLabel(c, nui.T("From your SSH config"))
							// A short list that scrolls, filtered by what the
							// Host field holds; each shows where it goes.
							q := strings.ToLower(strings.TrimSpace(a.host))
							if a.picked != nil && a.host == sshTarget(*a.picked) {
								q = ""
							}
							var shown []client.SSHHost
							for _, h := range a.hosts {
								if q == "" || strings.Contains(strings.ToLower(h.Alias+" "+h.HostName+" "+h.User), q) || h.Alias == a.host {
									shown = append(shown, h)
								}
							}
							if len(shown) == 0 {
								nui.Faint(c, nui.T("No host in your SSH config matches."))
								return
							}
							nui.Scroll(c).MaxHeight(168).Radius(8).Border(1, k.FieldBorder).Children(func() {
								for _, h := range shown {
									to := h.HostName
									if h.User != "" && to != "" {
										to = h.User + "@" + to
									}
									row := ui.ButtonBase(c.Key("h:"+h.Alias)).Height(30).Padding(0, 10).Gap(10).Justify(ui.Start).Label(h.Alias)
									if a.picked != nil && a.picked.Alias == h.Alias {
										row.Background(k.AccentSoft)
									} else if row.Hovered() {
										row.Background(k.Hover)
									}
									row.Children(func() {
										ui.Text(c, h.Alias).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(0)
										ui.Text(c, to).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1).MinWidth(0)
									})
									if row.Clicked() {
										// Host shows where it goes (user@address), Name
										// the config's own name for it.
										h := h
										a.picked = &h
										a.host = sshTarget(h)
										a.name = h.Alias
									}
								}
							})
							nui.Faint(c, nui.T("{0} hosts · type in Host to filter", len(a.hosts)))
						})
					}
					ui.Column(c.Key("f:host")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Host"))
						if nui.TextBox(c, &a.host, "user@192.168.1.20").Font(nui.Mono).AutoFocus().Submitted() && strings.TrimSpace(a.host) != "" && !a.busy {
							add("")
						}
					})
					ui.Column(c.Key("f:pw")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Password (only without an SSH key)"))
						nui.TextBox(c, &a.password, nui.T("Used once to set up a key; not saved")).Password()
					})
					ui.Column(c.Key("f:name")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Name (optional)"))
						nui.TextBox(c, &a.name, "build-server")
					})
				}
				if a.busy {
					nui.Faint(c, nui.T("Connecting and installing… this can take a minute the first time."))
				}
				if a.err != "" {
					nui.ErrorText(c, a.err)
				}
			})
		}, func() {
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				open = false
			}
			switch {
			case a.needPassword:
				ok := a.password != "" && !a.busy
				if nui.Btn(c, nui.T("Continue"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					add(a.fingerprint)
				}
			case a.fingerprint != "":
				if nui.Btn(c, nui.T("Trust and add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(a.busy).Clicked() && !a.busy {
					add(a.fingerprint)
				}
			default:
				ok := strings.TrimSpace(a.host) != "" && !a.busy
				if canMakeHub(p) && nui.Btn(c, nui.T("Make this the Hub…"), "", nui.BtnGhost, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					host := strings.TrimSpace(a.host)
					if a.picked != nil && host == sshTarget(*a.picked) {
						host = a.picked.Alias
					}
					closed()
					openMakeHub(st, host)
					return
				}
				if nui.Btn(c, nui.T("Add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					add("")
				}
			}
		})
		if !open {
			closed()
		}
	}
	if a.invite {
		open := true
		nui.SheetDialog(c, &open, nui.T("Invite a computer"), 460, func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, nui.T("For a computer this one cannot reach directly, such as a home PC behind a router or a laptop that changes networks. Install Paddock on it and run the command below there: it then connects to this computer by itself.")).FontSize(nui.FSSm).TextColor(k.Text2)
				if a.busy {
					nui.Loading(c)
				}
				if inv := a.inv; inv != nil {
					// One line in a box that scrolls sideways: the command is
					// one piece of code, not text to break.
					ui.Column(c).Radius(6).Background(k.Well).Clip().Children(func() {
						ui.ScrollHorizontal(c).PaddingBottom(nui.ScrollGutter).Children(func() {
							ui.Text(c, joinCommand(inv)).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Padding(10, 10, 0, 10).Selectable()
						})
					})
					line := nui.T("Works once, expires {0}", inv.Expires.Local().Format("15:04"))
					if inv.Fingerprint != "" {
						fp := inv.Fingerprint
						if len(fp) > 24 {
							fp = fp[:24] + "…"
						}
						line += " · " + nui.T("Hub key {0}", fp)
					}
					nui.Faint(c, line)
				}
				if a.err != "" {
					nui.ErrorText(c, a.err)
				}
			})
		}, func() {
			if inv := a.inv; inv != nil && nui.Btn(c, nui.T("Copy"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				c.WriteClipboard(joinCommand(inv))
				p.App.Toast(nui.T("Copied"))
			}
			if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
				open = false
			}
		})
		if !open {
			closed()
		}
	}
}

// sshTarget is where a config host goes, as typed after ssh.
func sshTarget(h client.SSHHost) string {
	t := h.HostName
	if t == "" {
		return h.Alias
	}
	if h.User != "" {
		t = h.User + "@" + t
	}
	return t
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
