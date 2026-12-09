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
var kindName = map[string]string{"hub": "Hub", "ssh": "Over SSH", "node": "Joined with an invite", "phone": "Phone", "desktop": "Desktop"}

var permName = map[string]string{"view": "View only", "approve": "Approve", "full": "Full"}

var routeName = map[string]string{"local": "This machine", "lan": "Local network", "private": "Private network", "direct": "Direct",
	"relay": "Encrypted relay", "offline": "Offline"}

// permOpts are the permissions a new pairing may give, named as the
// chips name them: "View only" (仅查看), never the Board's "View" (视图).
func permOpts() []nui.Option {
	return nui.Opts("view", tr(permName, "view"), "approve", tr(permName, "approve"), "full", tr(permName, "full"))
}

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
		return state{logs: map[string]*string{}, busy: map[string]bool{}}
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
		// Two areas on a computer: the machines that run agents, and the
		// phones and other clients paired to follow along.
		area := "machines"
		if !p.Phone {
			area = devicesArea(p, w)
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

// devicesArea is the area shown: as asked (?area=), else Phones while no
// phone was ever paired and this app may pair one, else Machines.
func devicesArea(p *nui.Page, w *client.Workspace) string {
	switch q := p.Query("area"); q {
	case "machines", "phones":
		return q
	}
	if ok, _ := p.App.CanPairPhone(); ok && !nui.EverPairedPhone(w) {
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
			p.App.HidePairButton(c)
		})
	})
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

// nodeCard is a machine that runs agents (NodeCard).
func nodeCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, d client.Device, manage bool) {
	k := nui.Tok(c)
	name := d.Name
	if strings.HasPrefix(d.ID, "node:") {
		name = strings.TrimPrefix(d.ID, "node:")
	}
	isNode := strings.HasPrefix(d.ID, "node:") && d.Kind != "hub"
	busy := st.busy[d.ID]
	release := d.Release
	if d.Kind == "hub" {
		release = nui.HubRelease(w)
	}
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
			if d.Kind == "ssh" && d.Address != "" && canMakeHub(p) && m.Item(nui.T("Set as Hub…")).Chosen() {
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
					ui.Text(c, nui.MachineName(d.Name)).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					nui.MachineTags(c, w, d)
					if cp := clientPerm(w, d); cp != "" {
						nui.Chip(c, "", tr(permName, cp)).Tooltip(nui.T("It also follows the Hub as a paired client"))
					}
					if d.Outdated {
						nui.GoldChip(c, nui.T("Update on reconnect")).Tooltip(nui.T("Older than the Hub. Reconnect to update it."))
					}
					if d.Kind == "hub" {
						if rel := hubRelation(w, p.App.Platform().Release); rel != "" {
							nui.Chip(c, "", rel)
						}
					}
				})
				var line string
				if d.Kind != "hub" { // its badge says it
					line = tr(kindName, d.Kind)
				}
				if d.OS != "" {
					line = strings.TrimPrefix(line+" · "+nui.PlatformName(strings.Split(d.OS, "/")[0]), " · ")
				}
				if d.Address != "" {
					addr := nui.MachineName(d.Address)
					if d.Address == "relay" { // reached through the relay: said in the page's language
						addr = nui.T("relay")
					}
					line = strings.TrimPrefix(line+" · "+addr, " · ")
				}
				if v := nui.ReleaseText(release); v != "" {
					line = strings.TrimPrefix(line+" · "+v, " · ")
				}
				nui.Faint(c, line).SingleLine()
			})
			s, label := nodeStatus(d)
			nui.Status(c, s, label)
		})
		if d.Online {
			// The count takes the room its words need (a fixed column
			// clipped "0 conversati…"); the bar the rest.
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("Load")).FontSize(nui.FSSm).TextColor(k.Text2).Width(54).Shrink(0)
				ui.Box(c).Grow(1).MinWidth(40).Children(func() { nui.LoadBar(c, float32(min(100, d.Load*100))) })
				n := nui.T("{0} conversations", d.Agents)
				if d.Agents == 1 {
					n = nui.T("{0} conversation", d.Agents)
				}
				ui.Text(c, n).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Shrink(0)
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
		if d.Agentd != "" && release == "" {
			// a machine older than 0.0.6 says its build only
			ui.Text(c, "agentd "+d.Agentd).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3)
		}
		if d.Kind == "hub" {
			hubUpdateArea(c, p, st, w, nui.MachineName(d.Name))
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
					st.confirm(nui.T("Remove"), nui.T("Remove {0}? Conversations running on it end.", d.Name), nui.T("Remove"), func() {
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
				nui.TextBox(c, &st.code, nui.T("paddock://pair?o=…")).Font(nui.Mono).Grow(1).MinWidth(0)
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

// addNodeButtons is Add a computer: over SSH, or (from its sheet) with an
// invite code for one this computer cannot reach.
func addNodeButtons(c *ui.Context, p *nui.Page, st *state, away bool) {
	if nui.Btn(c, nui.T("Add a machine"), "plus", nui.BtnDefault, nui.BtnSm).Disabled(away).Clicked() && !away {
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
		nui.SheetDialog(c, &open, nui.T("Add a machine"), 460, func() {
			ui.Column(c).Gap(12).Children(func() {
				switch {
				case a.fingerprint != "" && !a.needPassword:
					ui.Text(c, nui.T("First time connecting to {0}. Check that the host shows this fingerprint:", a.trustHost)).
						FontSize(nui.FSSm).TextColor(k.Text)
					ui.Text(c, a.fingerprint).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Padding(8).Radius(6).Background(k.Well).Selectable()
					nui.HowItWorks(c, nui.T("To see it, run on the host: {0}", "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"))
				case a.needPassword:
					ui.Text(c, nui.T("{0} did not accept your SSH keys. Enter its password once to install a key. It is not saved.", strings.TrimSpace(a.host))).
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
						nui.SectLabel(c, nui.T("Password, if no SSH key"))
						nui.TextBox(c, &a.password, nui.T("Used once to set up a key, not saved")).Password()
					})
					ui.Column(c.Key("f:name")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Name (optional)"))
						nui.TextBox(c, &a.name, "build-server")
					})
					nui.HowItWorks(c,
						nui.T("It joins this network and runs agents for the Hub"),
						nui.T("Paddock connects over SSH, puts itself there and starts its agent service."))
				}
				if a.busy {
					nui.Faint(c, nui.T("Connecting and installing… up to a minute the first time"))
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
				if canMakeHub(p) && nui.Btn(c, nui.T("Set as Hub…"), "", nui.BtnGhost, nui.BtnMd).Disabled(!ok).Clicked() && ok {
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
		}, nui.Busy(a.busy || a.fingerprint != "" || a.password != "" || strings.TrimSpace(a.host) != ""))
		if !open {
			closed()
		}
	}
	if a.invite {
		open := true
		nui.SheetDialog(c, &open, nui.T("Invite a machine"), 460, func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, nui.T("Run this on the machine to add")).FontSize(nui.FSSm).TextColor(k.Text2)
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
				nui.HowItWorks(c, nui.T("For a machine this one cannot reach. Install Paddock there and run this command."),
					nui.T("That machine then reaches the Hub by itself and runs agents for it."))
			})
		}, func() {
			if inv := a.inv; inv != nil && nui.Btn(c, nui.T("Copy"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				c.WriteClipboard(joinCommand(inv))
				p.App.Toast(nui.T("Copied"))
			}
			if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
				open = false
			}
		}, nui.Busy(a.busy))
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
