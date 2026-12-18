package devices

import (
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// A machine's card on Devices › Machines, in three lines: its name, tags
// and status; its system and how it is reached; what it does now. Then
// its programs as one row of marks, whose click shows their names and
// versions with the machine's address and versions in a popover by the row
// (a sheet on a phone). Its actions are in one menu, the "⋯" at the top
// right and a right click alike; its log opens in a drawer. An offline
// machine shows Reconnect itself.

// shownPrograms is how many program marks the folded row shows before
// "+N".
const shownPrograms = 6

// cardProgram is a program on a machine's card.
type cardProgram struct{ id, name, icon, version string }

// machinePrograms are the programs machine d has, with the names and
// marks the Hub's program list gives them.
func machinePrograms(w *client.Workspace, d client.Device) []cardProgram {
	version := map[string]string{}
	for _, in := range d.Installs {
		if in.Installed {
			version[in.ID] = in.Version
		}
	}
	var out []cardProgram
	for _, id := range d.Programs {
		pr := cardProgram{id: id, name: id, icon: id, version: version[id]}
		for _, p := range w.Programs {
			if p.ID == id {
				pr.name, pr.icon = p.Name, p.Icon
			}
		}
		out = append(out, pr)
	}
	return out
}

// machineOlder: machine d runs an older Paddock than the Hub, as the Hub
// says (Outdated) or as their releases compare.
func machineOlder(w *client.Workspace, d client.Device) bool {
	if d.Kind == "hub" {
		return false
	}
	if d.Outdated {
		return true
	}
	hub := nui.HubRelease(w)
	if d.Release == "" || hub == "" {
		return false
	}
	c, ok := client.CompareVersions(d.Release, hub)
	return ok && c < 0
}

// connectionLine is a card's second line: the system and how the Hub
// reaches the machine, short.
func connectionLine(w *client.Workspace, d client.Device) string {
	var parts []string
	if d.OS != "" {
		parts = append(parts, nui.PlatformName(strings.Split(d.OS, "/")[0]))
	}
	switch {
	case d.Kind != "hub":
		parts = append(parts, tr(kindName, d.Kind))
	case w.Hub.Link == "local" && nui.IsThisDevice(w, d):
		// its "This machine" tag says it (本机 by Mac · 本机 said it twice)
	case w.Hub.Link != "":
		parts = append(parts, tr(routeName, w.Hub.Link))
	}
	return strings.Join(parts, " · ")
}

// machineAddress is where the Hub reaches d, as shown.
func machineAddress(d client.Device) string {
	if d.Address == "relay" { // reached through the relay: said in the page's language
		return nui.T("relay")
	}
	return nui.MachineName(d.Address)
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
	act := func(fn func(ctx context.Context, ops client.NodeAPI) error) {
		st.busy[d.ID] = true
		p.App.Do(func(ctx context.Context, s client.Source) error {
			defer p.App.Update(func() { delete(st.busy, d.ID) })
			ops, ok := s.(client.NodeAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return fn(ctx, ops)
		}, nil)
	}
	reconnect := func() {
		if !busy {
			act(func(ctx context.Context, ops client.NodeAPI) error { return ops.ReconnectNode(ctx, name) })
		}
	}
	menu, hasMenu := machineMenu(p, st, w, d, name, manage, isNode, busy, act, reconnect)

	card := nui.Card(c).Padding(14, 16).Gap(8).MinWidth(0)
	if hasMenu {
		card.PopoverMenu(menu, nui.ContextLook(c))
	}
	progs := machinePrograms(w, d)
	more := st.more[d.ID]
	card.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
			nui.Icon(c, "cpu", 18).TextColor(k.Text2).Margin(1, 0, 0, 0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				// 1: the name, its tags, the status at the right.
				ui.Row(c).Gap(6).MinWidth(0).Height(20).AlignItems(ui.Center).Children(func() {
					ui.Text(c, nui.MachineName(d.Name)).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0).Tooltip(nui.MachineName(d.Name))
					nui.MachineTags(c, w, d)
					if cp := clientPerm(w, d); cp != "" {
						nui.Chip(c, "", tr(permName, cp)).Tooltip(nui.T("It also follows the Hub as a paired client"))
					}
					if machineOlder(w, d) {
						updateTag(c, w, d, manage && isNode && d.Outdated && !busy, reconnect)
					}
					if d.Kind == "hub" {
						if rel := hubRelation(w, p.App.Platform().Release); rel != "" {
							nui.Chip(c, "", rel)
						}
					}
					ui.Box(c).Grow(1)
					s, label := nodeStatus(d)
					nui.Status(c, s, label)
				})
				// 2: the system and how it is reached; the address and the
				// version on hover.
				line := nui.Faint(c, connectionLine(w, d)).SingleLine()
				var tip []string
				if d.Address != "" {
					tip = append(tip, machineAddress(d))
				}
				if v := nui.ReleaseText(release); v != "" && d.Online {
					tip = append(tip, v)
				}
				if len(tip) > 0 {
					line.Tooltip(strings.Join(tip, " · "))
				}
			})
			if hasMenu {
				nui.IconBtn(c, "more", nui.T("More"), 14).Margin(-3, -6, 0, 0).PopoverMenuButton(menu, nui.MenuLook(c))
			}
		})
		// 3: what it does now.
		nowLine(c, d, manage && isNode, busy, reconnect)
		if len(progs) > 0 {
			row := programRow(c, st, d, progs, more)
			if more {
				detailsFloat(c, p, st, d, row, release, progs)
			}
		}
		if d.Kind == "hub" {
			hubUpdateArea(c, p, st, w, nui.MachineName(d.Name))
		}
		if st.logs[d.ID] != nil {
			logsDrawer(c, st, d)
		}
	})
}

// detailsFloat shows the card's details by its programs row, which opened
// them: in a popover, on a phone in a sheet. Closing them folds the row.
func detailsFloat(c *ui.Context, p *nui.Page, st *state, d client.Device, row ui.Element, release string, progs []cardProgram) {
	open := true
	body := func() { cardDetails(c, d, release, progs) }
	if p.Phone {
		kit.Sheet(c, &open, nui.MachineName(d.Name), body, nil)
	} else {
		kit.Popover(c, row, &open, kit.PopoverOpts{Width: 360}, body)
	}
	if !open {
		delete(st.more, d.ID)
	}
}

// logsDrawer shows a node's log in a drawer; closing it forgets the log.
func logsDrawer(c *ui.Context, st *state, d client.Device) {
	k := nui.Tok(c)
	text := *st.logs[d.ID]
	if text == "" {
		text = nui.T("The log is empty.")
	}
	open := true
	kit.Drawer(c, &open, nui.MachineName(d.Name)+" · "+nui.T("Logs"), func() {
		ui.Text(c, text).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Selectable()
	}, nil)
	if !open {
		delete(st.logs, d.ID)
	}
}

// updateTag is the "Update available" tag of a machine older than the
// Hub: a click reconnects it (which updates it) when that is possible
// from here; else its tooltip says what to do.
func updateTag(c *ui.Context, w *client.Workspace, d client.Device, canReconnect bool, reconnect func()) {
	tip := nui.T("Older than the Hub. Reconnect to update it.")
	if !d.Outdated {
		tip = nui.T("It runs {0}; the Hub runs {1}. Update Paddock on it.", nui.ReleaseText(d.Release), nui.ReleaseText(nui.HubRelease(w)))
	}
	if !canReconnect {
		nui.GoldChip(c, nui.T("Update available")).Tooltip(tip)
		return
	}
	k := nui.Tok(c)
	b := kit.Fill(ui.ButtonBase(c).Height(20).Padding(0, 7), k.Gold.Alpha(.09), nui.RTag).
		Border(1, k.Gold.Alpha(.45)).Shrink(0).Tooltip(tip).Label(nui.T("Update available"))
	if b.Hovered() {
		b.Background(k.Gold.Alpha(.18))
	}
	b.Children(func() {
		ui.Text(c, nui.T("Update available")).FontSize(nui.FS2xs).FontWeight(500).TextColor(k.GoldFG).SingleLine()
	})
	if b.Clicked() {
		reconnect()
	}
}

// nowLine is a card's third line: the conversations running and the CPU
// load while online; when last seen and Reconnect while offline; the
// reason a connection failed, on one line.
func nowLine(c *ui.Context, d client.Device, canReconnect, busy bool, reconnect func()) {
	k := nui.Tok(c)
	ui.Row(c).Gap(10).AlignItems(ui.Center).MinHeight(20).Children(func() {
		if d.Online {
			n := nui.T("Idle")
			switch {
			case d.Agents == 1:
				n = nui.T("{0} conversation running", d.Agents)
			case d.Agents > 1:
				n = nui.T("{0} conversations running", d.Agents)
			}
			ui.Text(c, n).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(0)
			ui.Box(c).Grow(1)
			if d.Load > 0 {
				// The 1-minute load per CPU: full when every CPU is busy.
				pct := min(100, int(d.Load*100+.5))
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Tooltip(nui.T("CPU load {0}%", pct)).Children(func() {
					ui.Text(c, "CPU").FontSize(nui.FS2xs).TextColor(k.Text3)
					ui.Box(c).Width(56).Children(func() { nui.LoadBar(c, float32(pct)) })
				})
			}
			return
		}
		msg := nui.T("Not connected yet")
		switch {
		case d.Error != "":
			msg, _ = nui.PlainError(d.Error)
		case !d.LastSeen.IsZero():
			msg = nui.T("Last seen {0}", nui.AgoText(d.LastSeen))
		}
		t := ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if d.Error != "" {
			t.TextColor(k.RedFG).Tooltip(d.Error)
		}
		if canReconnect {
			if nui.Btn(c, nui.T("Reconnect"), "", nui.BtnDefault, nui.BtnSm).Disabled(busy).Clicked() {
				reconnect()
			}
		}
	})
}

// programRow is the machine's programs, folded: their marks, "+N" past
// shownPrograms, how many in all; a click shows the card's details by it
// (detailsFloat), which are attached to the row it returns.
func programRow(c *ui.Context, st *state, d client.Device, progs []cardProgram, more bool) ui.Element {
	k := nui.Tok(c)
	label := nui.T("Show details")
	chevron := "chevron.down"
	if more {
		label, chevron = nui.T("Hide details"), "chevron.up"
	}
	b := ui.ButtonBase(c).Gap(6).Padding(4, 6).Margin(0, -6, 0, -6).Radius(nui.RBtn).AlignItems(ui.Center).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		for i, pr := range progs {
			if i == shownPrograms {
				break
			}
			ui.Box(c.Key(pr.id)).Tooltip(pr.name).Children(func() { nui.Logo(c, pr.icon, pr.name, 14) })
		}
		if n := len(progs) - shownPrograms; n > 0 {
			ui.Text(c, "+"+strconv.Itoa(n)).FontSize(nui.FSXs).FontWeight(500).TextColor(k.Text2)
		}
		ui.Text(c, nui.T("{0} in all", len(progs))).FontSize(nui.FSXs).TextColor(k.Text3).Margin(0, 0, 0, 2)
		ui.Box(c).Grow(1)
		nui.Icon(c, chevron, 14).TextColor(k.Text3)
	})
	if b.Clicked() {
		if more {
			delete(st.more, d.ID)
		} else {
			st.more[d.ID] = true
		}
	}
	return b
}

// cardDetails are the card's details: each program with its version, then
// the machine's address and versions in words.
func cardDetails(c *ui.Context, d client.Device, release string, progs []cardProgram) {
	k := nui.Tok(c)
	ui.Column(c).Gap(4).Children(func() {
		for _, pr := range progs {
			ui.Row(c.Key(pr.id)).Gap(8).AlignItems(ui.Center).Children(func() {
				nui.Logo(c, pr.icon, pr.name, 13)
				ui.Text(c, pr.name).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
				ui.Box(c).Grow(1)
				if pr.version != "" {
					ui.Text(c, pr.version).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
				}
			})
		}
		var facts []string
		if d.Address != "" {
			facts = append(facts, nui.T("Address")+" "+machineAddress(d))
		}
		if v := nui.ReleaseText(release); v != "" {
			facts = append(facts, v)
		}
		if d.Agentd != "" {
			facts = append(facts, nui.T("Background service {0}", d.Agentd))
		}
		if len(facts) > 0 {
			nui.Faint(c, strings.Join(facts, " · ")).Margin(4, 0, 0, 0)
		}
	})
}

// machineMenu is a machine's menu, the "⋯" and a right click alike; ok
// is false when it would have no item.
func machineMenu(p *nui.Page, st *state, w *client.Workspace, d client.Device, name string, manage, isNode, busy bool,
	act func(func(context.Context, client.NodeAPI) error), reconnect func()) (func(m *ui.Menu), bool) {
	// Machines (not paired phones or computers) rename; the Hub itself is
	// "local".
	rename := manage && d.Kind != "phone" && d.Kind != "desktop"
	// A computer reached over SSH can become the Hub; the Hub itself has
	// nothing to become.
	makeHub := rename && d.Kind == "ssh" && d.Address != "" && canMakeHub(p)
	term, hasTerm := p.App.Backend().(nui.Terminals)
	shell := hasTerm && !p.Phone && d.Online && d.Kind != "phone" && can(w, "full")
	nodeOps := manage && isNode
	if !rename && !shell && !nodeOps {
		return nil, false
	}
	return func(m *ui.Menu) {
		if rename && m.Item(nui.T("Rename…")).Chosen() {
			id := strings.TrimPrefix(d.ID, "node:")
			if d.Kind == "hub" {
				id = "local"
			}
			st.rename, st.renameTo = id, d.Name
		}
		if makeHub && m.Item(nui.T("Set as Hub…")).Chosen() {
			openMakeHub(st, d.Address)
		}
		if shell && m.Item(nui.T("Terminal")).Chosen() {
			node := name
			if d.This {
				node = ""
			}
			if err := term.OpenMachineShell(node, d.Name); err != nil {
				p.App.Toast(nui.ErrText(err))
			}
		}
		if !nodeOps {
			return
		}
		if m.Item(nui.T("Reconnect")).Disabled(busy).Chosen() {
			reconnect()
		}
		if m.Item(nui.T("Logs")).Chosen() {
			openLogs(p, st, d.ID, name)
		}
		m.Separator()
		if m.Item(nui.T("Remove…")).Disabled(busy).Chosen() {
			st.confirm(nui.T("Remove"), nui.T("Remove {0}? Conversations running on it end.", d.Name), nui.T("Remove"), func() {
				act(func(ctx context.Context, ops client.NodeAPI) error { return ops.RemoveNode(ctx, name) })
			})
		}
	}, true
}

// openLogs fetches a node's log; its card then shows it in a drawer
// (logsDrawer).
func openLogs(p *nui.Page, st *state, id, name string) {
	src := p.App.Backend().Source()
	go func() {
		var s string
		err := client.ErrUnsupported
		if ops, ok := src.(client.NodeAPI); ok {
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
