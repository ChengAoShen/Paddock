package devices

import (
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
// machine shows Reconnect itself. What a card says has one left edge, its
// name's, beside the icon.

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

// kindName is how a machine of the Hub came to it.
func kindName(kind string) string {
	switch kind {
	case "ssh":
		return nui.T("Over SSH")
	case "node":
		return nui.T("Joined with an invite")
	}
	return kind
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
		parts = append(parts, kindName(d.Kind))
	case w.Hub.Link == "local" && nui.IsThisDevice(w, d):
		// its "This machine" tag says it (本机 by Mac · 本机 said it twice)
	case w.Hub.Link != "":
		parts = append(parts, nui.LinkName(w.Hub.Link))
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

// machineCard is a card of Devices › Machines: the icon, then its lines.
func machineCard(icon string, lines func()) ui.Element {
	return nui.Card().Style(s.Padding(14, 16), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
			nui.Icon(icon, 18).Style(s.TextColor(nui.Tok().Text2), s.Margin(1, 0, 0, 0), s.NoShrink(true), s.AlignSelf(s.Start))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(lines)
		})
	})
}

// cardName is a card's first line: the name, its tags, and at the right
// what end draws.
func cardName(name string, tags, end func()) {
	ui.Row().Style(s.Gap(6), s.MinWidth(0), s.Height(20), s.Align(s.Center)).Children(func() {
		if name != "" {
			ui.Text(name).Style(s.FontWeight(600), s.TextColor(nui.Tok().Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(name)
		}
		tags()
		ui.Spacer()
		end()
	})
}

// node is a machine that runs agents, and what can be done to it from
// here.
type node struct {
	p    *nui.Page
	id   string
	name string // as the Hub names the node
	hub  bool
	node bool // reached by the Hub, not the Hub itself
	kind string
	d    *ui.Memo[client.Device]
	busy *ui.Signal[bool]
}

// manage: it can be changed from here now.
func (n *node) manage() bool { return manageNodes(n.p) && !n.p.App.HubUnreachable() }

func (n *node) release() string {
	if n.hub {
		return nui.HubRelease(n.p.Workspace())
	}
	return n.d.Get().Release
}

// act does something to the machine, one at a time.
func (n *node) act(fn func(ctx context.Context, ops client.NodeAPI) error) {
	if n.busy.Peek() {
		return
	}
	n.busy.Set(true)
	n.p.App.DoErr(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.NodeAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, ops)
	}, func(error) { n.busy.Set(false) })
}

func (n *node) reconnect() {
	n.act(func(ctx context.Context, ops client.NodeAPI) error { return ops.ReconnectNode(ctx, n.name) })
}

// nodeCard is a machine that runs agents (NodeCard).
func nodeCard(p *nui.Page, id string) {
	n := &node{p: p, id: id, d: device(p, id), busy: ui.NewSignal(false)}
	first := n.d.Peek()
	n.kind, n.hub = first.Kind, first.Kind == "hub"
	n.name = first.Name
	if after, ok := strings.CutPrefix(id, "node:"); ok {
		n.name, n.node = after, !n.hub
	}
	progs := nui.PickList(p, func(w *client.Workspace) []cardProgram { return machinePrograms(w, n.d.Get()) })
	card := machineCard("cpu", func() {
		n.head()
		n.nowLine()
		ui.Show(func() bool { return len(progs.Get()) > 0 }, func() { n.programRow(progs) })
		if n.hub {
			hubUpdateArea(p, func() string { return nui.MachineName(n.d.Get().Name) })
		}
	})
	ui.Show(n.hasMenu, func() { nui.ContextMenu(card, n.menu) })
}

// face is what a card's first two lines say.
type face struct {
	name, line, tip string
	client          string // its permission as a paired client too
	relation        string // the Hub's version against this machine's
	older, outdated bool
	canUpdate, menu bool
	this            bool
	tone            nui.Tone
	status          string
}

func (n *node) head() {
	p := n.p
	at := nui.Pick(p, func(w *client.Workspace) face {
		d := n.d.Get()
		f := face{name: nui.MachineName(d.Name), line: connectionLine(w, d), older: machineOlder(w, d), outdated: d.Outdated,
			canUpdate: n.manage() && n.node && d.Outdated && !n.busy.Get(), menu: n.hasMenu(), this: nui.IsThisDevice(w, d)}
		// The address and the version on hover.
		var tip []string
		if d.Address != "" {
			tip = append(tip, machineAddress(d))
		}
		if v := nui.ReleaseText(n.release()); v != "" && d.Online {
			tip = append(tip, v)
		}
		f.tip = strings.Join(tip, " · ")
		if cp := clientPerm(w, d); cp != "" {
			f.client = nui.PermName(cp)
		}
		if n.hub {
			f.relation = hubRelation(w, p.App.Platform().Release)
		}
		f.tone, f.status = nodeStatus(d)
		return f
	})
	ui.DynamicOn(at.Get, func(f face) {
		ui.Column().Style(s.Gap(3), s.MinWidth(0)).Children(func() {
			cardName(f.name, func() {
				if n.hub {
					nui.Chip("", nui.T("Hub"))
				}
				if f.this {
					nui.ThisMachineTag()
				}
				if f.client != "" {
					nui.Chip("", f.client).Tooltip(nui.T("It also follows the Hub as a paired client"))
				}
				if f.older {
					n.updateTag(f)
				}
				if f.relation != "" {
					nui.Chip("", f.relation)
				}
			}, func() {
				nui.Presence(f.tone, f.status)
				if f.menu {
					nui.MenuButton(nui.IconBtn("more", nui.T("More"), 14).Style(s.Margin(-3, -6, -3, 4)), n.menu, nui.MenuEnd)
				}
			})
			nui.Faint(f.line).Style(s.SingleLine(true)).Tooltip(f.tip)
		})
	})
}

// nodeStatus is a node's dot and word.
func nodeStatus(d client.Device) (nui.Tone, string) {
	switch {
	case d.Status == "connecting":
		return nui.ToneWarn, nui.T("Connecting")
	case d.Online:
		return nui.ToneOK, nui.T("Online")
	case d.Error != "":
		return nui.ToneError, nui.T("Offline")
	}
	return nui.ToneGray, nui.T("Offline")
}

// updateTag is the "Update available" tag of a machine older than the
// Hub: a click reconnects it (which updates it) when that is possible
// from here; else its tooltip says what to do.
func (n *node) updateTag(f face) {
	label, tip := nui.T("Update available"), nui.T("Older than the Hub. Reconnect to update it.")
	if !f.outdated {
		tip = nui.T("It runs {0}; the Hub runs {1}. Update Paddock on it.", nui.ReleaseText(n.d.Peek().Release), nui.ReleaseText(ui.Untrack(func() string { return nui.HubRelease(n.p.Workspace()) })))
	}
	if !f.canUpdate {
		nui.GoldChip(label).Tooltip(tip)
		return
	}
	k := nui.Tok()
	kit.Fill(ui.ButtonBase(), k.Gold.Alpha(.09), nui.RTag).Style(s.Height(20), s.Padding(0, 7), s.BorderWidth(1), s.BorderColor(k.Gold.Alpha(.45)), s.NoShrink(true),
		s.Hover(s.Background(k.Gold.Alpha(.18)))).Tooltip(tip).Label(label).Children(func() {
		ui.Text(label).Style(s.FontSize(nui.FS2xs), s.FontWeight(500), s.TextColor(k.GoldFG), s.SingleLine(true))
	}).OnClick(n.reconnect)
}

// now is what a machine does now, or why it does nothing.
type now struct {
	online    bool
	say, tip  string
	failed    bool
	load      int // CPU, 0…100
	reconnect bool
}

func (n *node) now() now {
	d := n.d.Get()
	if d.Online {
		out := now{online: true, say: nui.T("Idle")}
		switch {
		case d.Agents == 1:
			out.say = nui.T("{0} conversation running", d.Agents)
		case d.Agents > 1:
			out.say = nui.T("{0} conversations running", d.Agents)
		}
		if d.Load > 0 {
			// The 1-minute load per CPU: full when every CPU is busy.
			out.load = min(100, int(d.Load*100+.5))
		}
		return out
	}
	out := now{say: nui.T("Not connected yet"), reconnect: n.manage() && n.node}
	switch {
	case d.Error != "":
		out.say, _ = nui.PlainError(d.Error)
		out.tip, out.failed = d.Error, true
	case !d.LastSeen.IsZero():
		out.say = nui.T("Last seen {0}", nui.AgoText(d.LastSeen))
	}
	return out
}

// nowLine is a card's third line: the conversations running and the CPU
// load while online; when last seen and Reconnect while offline; the
// reason a connection failed, on one line. The line is as high with the
// button as without, so that the words of cards side by side line up.
func (n *node) nowLine() {
	k := nui.Tok()
	at := nui.Pick(n.p, func(*client.Workspace) now { return n.now() })
	load := func() float64 { return float64(at.Get().load) }
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Height(20)).Children(func() {
		ui.Text(func() string { return at.Get().say }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			s.When(func() bool { return at.Get().failed }, s.TextColor(k.RedFG))).Tooltip(func() string { return at.Get().tip })
		ui.Show(func() bool { return at.Get().load > 0 }, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Tooltip(func() string { return nui.T("CPU load {0}%", at.Get().load) }).Children(func() {
				ui.Text("CPU").Style(s.FontSize(nui.FS2xs), s.TextColor(k.Text3))
				ui.Box().Style(s.Width(56)).Children(func() { nui.LoadBar(load) })
			})
		})
		ui.Show(func() bool { return at.Get().reconnect }, func() {
			nui.Btn(nui.T("Reconnect"), "", nui.BtnDefault, nui.BtnSm).Style(s.Margin(-4, 0)).Disabled(n.busy).OnClick(n.reconnect)
		})
	})
}

// programRow is the machine's programs, folded: their marks, "+N" past
// shownPrograms, how many in all; a click shows the card's details by it.
func (n *node) programRow(progs *ui.Memo[[]cardProgram]) {
	k := nui.Tok()
	open := ui.NewSignal(false)
	label := func() string {
		if open.Get() {
			return nui.T("Hide details")
		}
		return nui.T("Show details")
	}
	chevron := func() string {
		if open.Get() {
			return "chevron.up"
		}
		return "chevron.down"
	}
	b := ui.ButtonBase().Style(s.Gap(6), s.Padding(4, 6), s.Margin(0, -6), s.Radius(nui.RBtn), s.Align(s.Center), s.Hover(s.Background(k.Hover))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.For(func() []cardProgram { l := progs.Get(); return l[:min(len(l), shownPrograms)] }, func(pr cardProgram) string { return pr.id }, func(pr cardProgram) {
			ui.Box().Tooltip(pr.name).Children(func() { nui.Logo(pr.icon, pr.name, 14) })
		})
		ui.Show(func() bool { return len(progs.Get()) > shownPrograms }, func() {
			ui.Text(func() string { return "+" + strconv.Itoa(len(progs.Get())-shownPrograms) }).Style(s.FontSize(nui.FSXs), s.FontWeight(500), s.TextColor(k.Text2))
		})
		ui.Text(func() string { return nui.T("{0} in all", len(progs.Get())) }).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Margin(0, 0, 0, 2))
		ui.Spacer()
		nui.Icon(chevron, 14).Style(s.TextColor(k.Text3))
	}).OnClick(func() { open.Set(!open.Peek()) })
	kit.Popover(b, open, kit.PopoverOpts{Width: 360, Title: nui.MachineName(n.d.Peek().Name)}, func(func()) { n.details(progs) })
}

// details are the card's details: each program with its version, then the
// machine's address and versions in words.
func (n *node) details(progs *ui.Memo[[]cardProgram]) {
	k := nui.Tok()
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.For(progs, func(pr cardProgram) string { return pr.id }, func(pr cardProgram) {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				nui.Logo(pr.icon, pr.name, 13)
				ui.Text(pr.name).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				ui.Spacer()
				if pr.version != "" {
					ui.Text(pr.version).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
				}
			})
		})
		nui.ShownLine(func() string {
			d := n.d.Get()
			var facts []string
			if d.Address != "" {
				facts = append(facts, nui.T("Address")+" "+machineAddress(d))
			}
			if v := nui.ReleaseText(n.release()); v != "" {
				facts = append(facts, v)
			}
			if d.Agentd != "" {
				facts = append(facts, nui.T("Background service {0}", d.Agentd))
			}
			return strings.Join(facts, " · ")
		}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Margin(4, 0, 0, 0))
	})
}

// shell: a terminal of the machine can be opened here.
func (n *node) shell() bool {
	_, ok := n.p.App.Backend().(nui.Terminals)
	return ok && !n.p.Phone && n.d.Get().Online && full(n.p)
}

func (n *node) hasMenu() bool { return n.manage() || n.shell() }

// menu is a machine's menu, the "⋯" and a right click alike.
func (n *node) menu(m *nui.Menu) {
	p, d := n.p, n.d.Get()
	manage := n.manage()
	if manage {
		m.Item(nui.T("Rename…")).OnClick(func() { renameDialog(p, d) })
	}
	// A computer reached over SSH can become the Hub; the Hub itself has
	// nothing to become.
	if manage && n.kind == "ssh" && d.Address != "" && canMakeHub(p) {
		m.Item(nui.T("Set as Hub…")).OnClick(func() { openMakeHub(p, d.Address) })
	}
	if n.shell() {
		m.Item(nui.T("Terminal")).OnClick(func() {
			name := n.name
			if d.This {
				name = ""
			}
			if err := p.App.Backend().(nui.Terminals).OpenMachineShell(name, d.Name); err != nil {
				p.App.Toast(nui.ErrText(err))
			}
		})
	}
	if !manage || !n.node {
		return
	}
	m.Item(nui.T("Reconnect")).Disabled(n.busy.Get()).OnClick(n.reconnect)
	m.Item(nui.T("Logs")).OnClick(n.openLogs)
	m.Separator()
	m.Item(nui.T("Remove…")).Disabled(n.busy.Get()).OnClick(func() {
		confirm(p, nui.T("Remove"), nui.T("Remove {0}? Conversations running on it end.", d.Name), nui.T("Remove"), func() {
			n.act(func(ctx context.Context, ops client.NodeAPI) error { return ops.RemoveNode(ctx, n.name) })
		})
	})
}

// openLogs reads the node's log and shows it in a drawer.
func (n *node) openLogs() {
	src, title := n.p.App.Backend().Source(), nui.MachineName(n.d.Peek().Name)+" · "+nui.T("Logs")
	var text string
	run(n.p, func() (err error) {
		ops, ok := src.(client.NodeAPI)
		if !ok {
			return client.ErrUnsupported
		}
		text, err = ops.NodeLogs(context.Background(), n.name)
		return err
	}, func(err error) {
		if err != nil {
			n.p.App.Toast(nui.ErrText(err))
			return
		}
		if text == "" {
			text = nui.T("The log is empty.")
		}
		n.p.OpenDialog(func(open *ui.Signal[bool]) {
			kit.Drawer(open, title, func(func()) {
				ui.Text(text).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text2)).Selectable()
			}, nil)
		})
	})
}

// renameID is what a machine is renamed by: its node id, "local" for the
// Hub.
func renameID(d client.Device) string {
	if d.Kind == "hub" {
		return "local"
	}
	return strings.TrimPrefix(d.ID, "node:")
}

// renameDialog renames a machine as shown.
func renameDialog(p *nui.Page, d client.Device) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		name := ui.NewSignal(d.Name)
		save := func() {
			open.Set(false)
			p.App.Do(func(ctx context.Context, src client.Source) error {
				ops, ok := src.(client.NodeAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return ops.RenameNode(ctx, renameID(d), strings.TrimSpace(name.Peek()))
			}, nil)
		}
		nui.Modal(open, nui.T("Rename machine"), 400, func(func()) {
			ui.Column().Style(s.Gap(6)).Children(func() {
				nui.TextBox(name, "").OnSubmit(save).AutoFocus()
				ui.Text(nui.T("Only the name shown in Paddock. Empty for the default.")).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2))
			})
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnMd).OnClick(save)
		})
	})
}
