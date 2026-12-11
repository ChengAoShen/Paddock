package graph

// The graph's cards (canvas_nodes.tsx): agents in four levels of detail
// (far — logo and status; mid — and name; normal — and model, one line of
// activity; near — and the last message, pending count, cost), the
// folded trees and regions, the "+N sub-agents" chips, workflow cards,
// the region and tree heads, and a card's hover actions and menu.
//
// One level shows at a time: when the zoom crosses a threshold the card
// shows the new level alone (the web crossfades both, and their text
// overlaps for a moment).

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Small pieces ──

// statusColor is a status word's dot color ("waiting", "running"…).
func statusColor(k *nui.Tokens, st string) ui.Color {
	switch st {
	case "running", "starting":
		return k.Green
	case "waiting":
		return k.Orange
	case "error":
		return k.Red
	}
	return k.Gray
}

// pill is a card's pill: one size from the small text, 1.8em high.
func pill(c *ui.Context, text string, tone nui.Tone, fs float32) ui.Element {
	k := nui.Tok(c)
	fg, bg := k.GrayFG, k.GrayBG
	switch tone {
	case nui.ToneOK:
		fg, bg = k.GreenFG, k.GreenBG
	case nui.ToneWarn:
		fg, bg = k.OrangeFG, k.OrangeBG
	case nui.ToneError:
		fg, bg = k.RedFG, k.RedBG
	case nui.ToneAccent:
		fg, bg = k.BlueFG, k.BlueBG
	case nui.ToneGold:
		fg, bg = k.GoldFG, k.Gold.Alpha(.2)
	}
	return ui.Row(c).Height(fs*1.8).Padding(0, fs*.65).Radius(999).Background(bg).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(fs).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// pillH is the height of a card's pill: 1.8em, down to 1.45em while the
// cards are tight (zoomed out towards the smallest size that shows their
// three lines: layer), so that the lines still fit the card.
func (g *gview) pillH(fs float32) float32 {
	if g.tight {
		return fs * (1.45 + .35*g.tightOf())
	}
	return fs * 1.8
}

// tightOf is how far the zoom is from midBelow (0) to tightBelow (1).
func (g *gview) tightOf() float32 {
	return min(1, max(0, (g.kq-midBelow)/(tightBelow-midBelow)))
}

// pill is a card's pill at the card's pill height.
func (g *gview) pill(text string, tone nui.Tone, fs float32) ui.Element {
	return pill(g.c, text, tone, fs).Height(g.pillH(fs))
}

// statePill is an agent's state (board.tsx StatePill).
func (g *gview) statePill(a *client.Agent, fs float32) {
	switch {
	case a.Offline:
		g.pill(nui.T("Offline"), nui.ToneWarn, fs)
		return
	case g.approvals[a.ID] > 0 || a.Status == client.StatusWaiting:
		g.pill(nui.T("Waiting for approval"), nui.ToneWarn, fs)
		return
	case a.Role == client.RoleLead && a.Status == client.StatusRunning:
		for _, x := range g.w.Agents {
			if x.TaskID == a.TaskID && x.Role != client.RoleLead && x.Role != client.RoleSubagent && x.Status == client.StatusRunning {
				g.pill(nui.T("Coordinating"), nui.ToneAccent, fs)
				return
			}
		}
	case a.Asleep:
		g.pill(nui.AsleepText(*a), nui.ToneGray, fs) // as the sidebar and the conversation's head say, not "Stopped"
		return
	}
	tone := nui.ToneGray
	switch a.Status {
	case client.StatusRunning, client.StatusStarting:
		tone = nui.ToneOK
	case client.StatusError:
		tone = nui.ToneError
	}
	if a.Background {
		g.pill(nui.T("Running in the background"), nui.ToneOK, fs)
		return
	}
	g.pill(stateWord(string(a.Status)), tone, fs)
}

func (g *gview) statusTag(a *client.Agent, fs float32) {
	if a.Planned {
		g.pill(nui.T("Planned"), nui.ToneGray, fs)
		return
	}
	if a.Draft {
		g.pill(nui.T("Draft"), nui.ToneGray, fs)
		return
	}
	if !g.machines.of(a).online {
		g.pill(nui.T("Offline"), nui.ToneGray, fs)
		return
	}
	if n := g.approvals[a.ID]; n > 0 {
		words := nui.T("Awaiting approval · {0}", n)
		if g.tight {
			// The count alone (the card's orange ring says what it
			// counts): the name keeps its room on a small card.
			g.pill(itoa(n), nui.ToneWarn, fs).Tooltip(words).Label(words)
			return
		}
		g.pill(words, nui.ToneWarn, fs)
		return
	}
	g.statePill(a, fs)
}

// bypass is the gold bypass mark, with a one-click revoke.
func (g *gview) bypass(a *client.Agent, fs float32) {
	c, k := g.c, g.k
	tip := nui.T("Bypass: everything runs without asking")
	if !a.ModeUntil.IsZero() {
		if left := int(math.Round(time.Until(a.ModeUntil).Minutes())); left > 0 {
			tip = nui.T("Bypass for {0} more min: everything runs without asking", left)
		}
	}
	ui.Row(c).Height(g.pillH(fs)).Padding(0, fs*.65).Gap(3).Radius(999).Background(k.Gold.Alpha(.2)).
		InsetShadow(0, 0, 0, 1, k.Gold.Alpha(.45)).Shrink(0).AlignItems(ui.Center).Tooltip(tip).Children(func() {
		ui.Text(c, nui.Bypass()).FontSize(fs).FontWeight(600).TextColor(k.GoldFG).SingleLine()
		if g.canFull {
			x := ui.ButtonBase(c).Size(fs, fs).Center().TextColor(k.GoldFG).Label(nui.T("Revoke bypass")).Tooltip(nui.T("Revoke bypass"))
			if x.Hovered() {
				x.TextColor(k.RedFG)
			}
			x.Children(func() { nui.Icon(c, "xmark", fs*.8) })
			if x.Clicked() {
				g.act("revoke", a.ID)
			}
		}
	})
}

// markDot is the vendor's mark with its status dot at the corner.
func (g *gview) markDot(a *client.Agent, size float32, st string, off bool) {
	c, k := g.c, g.k
	ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		nui.Mark(c, a.Icon, a.ProgramName, size)
		col := statusColor(k, st)
		if off {
			col = k.Gray
		}
		d := size * .38
		nui.Dot(c, col, d).Absolute().Right(-size*.12).Bottom(-size*.12).Border(2/g.kq, k.SegOn)
	})
}

func (g *gview) counts(gr *Group, fs float32) {
	c, k := g.c, g.k
	var run, wait, errs int
	for _, a := range working(gr.Agents) {
		switch {
		case g.approvals[a.ID] > 0 || a.Status == client.StatusWaiting:
			wait++
		case a.Status == client.StatusError:
			errs++
		case a.Status == client.StatusRunning || a.Status == client.StatusStarting:
			run++
		}
	}
	if run+wait+errs == 0 {
		return
	}
	ui.Row(c).Gap(fs * .6).Shrink(0).AlignItems(ui.Center).Children(func() {
		for _, x := range []struct {
			n   int
			col ui.Color
			tip string
		}{{run, k.Green, "Running"}, {wait, k.Orange, "Waiting for approval"}, {errs, k.Red, "Error"}} {
			if x.n == 0 {
				continue
			}
			ui.Row(c).Gap(fs * .3).AlignItems(ui.Center).Tooltip(nui.T(x.tip)).Children(func() {
				nui.Dot(c, x.col, fs*.6)
				ui.Text(c, itoa(x.n)).FontSize(fs).TextColor(k.Text2).FontFeatures("tnum")
			})
		}
	})
}

func itoa(n int) string { return strconv.Itoa(n) }

// ── Cards ──

// node builds one card where the layout puts it.
func (g *gview) node(n *Node, lifted bool) {
	c, s := g.c, g.s
	r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
	isHit := false
	if n.Agent != nil {
		isHit = g.hitSet[n.Agent.ID]
	} else if n.Sum != "" {
		isHit = g.hitSet[baseKey(n.Sum)]
	}
	dim := (len(g.hits) > 0 && !isHit) || n.Ghost
	if s.link.from != "" && (n.Agent == nil || n.Agent.ID != s.link.from && !g.linkOK[n.Agent.ID]) {
		dim = true // where the line may not end
	}
	op := float32(1)
	if dim {
		op = .32
	}
	if t0, ok := s.fade[n.ID]; ok && !g.fresh {
		p := min(1, float32(g.now.Sub(t0))/float32(glide))
		if p < 1 {
			g.c.AnimationFrame()
		}
		op *= p
	}
	s.built[n.ID] = true
	wrap := g.place(ui.Box(c.Key("n:"+n.ID)), r[0], r[1], r[2], r[3])
	if op < 1 {
		wrap.Opacity(op)
	}
	wrap.Children(func() {
		switch n.Kind {
		case KindSummary:
			g.summary(n, isHit)
		case KindStrip:
			g.strip(n)
		case KindChip:
			g.chip(n)
		case KindWf:
			g.wfCard(n)
		default:
			g.agentCard(n, isHit, lifted)
		}
	})
	_ = s
}

// ring draws an outline around a card (CSS outline with an offset).
func ring(p *ui.Painter, r ui.Rect, off, radius, width float32, col ui.Color) {
	o := off + width/2
	p.Stroke(ui.Rect{X: r.X - o, Y: r.Y - o, W: r.W + 2*o, H: r.H + 2*o}, col, radius+o, width)
}

func (g *gview) agentCard(n *Node, isHit, lifted bool) {
	c, k, s := g.c, g.k, g.s
	a := n.Agent
	pend := g.approvals[a.ID]
	m := g.machines.of(a)
	plan := a.Planned // a teammate not started yet: dimmed and dashed, nothing to open
	off := !m.online
	running := (a.Status == client.StatusRunning || a.Status == client.StatusStarting) && !off
	waiting := (pend > 0 || a.Status == client.StatusWaiting) && !off
	sub := n.Kind == KindSub
	radius := float32(nui.RStrip)
	if sub {
		radius = nui.RTile
	}
	border := k.FrostBorder
	advisor := n.Kind == KindAdvisor
	if n.Kind == KindLead {
		border = accentLine(k)
	}
	if advisor {
		border = k.Dash // a muted outline: it advises, it does not work
	}
	if a.Status == client.StatusError {
		border = k.Red.Alpha(.55)
	}
	if nui.Sleeping(*a) && a.Status != client.StatusError {
		border = k.Dash
	}
	card := ui.Column(c).Fill().Radius(radius).Background(k.FrostBG).Border(1, border).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Label(CardName(*a))
	if off || plan || a.Draft { // a draft is dashed as a planned teammate is (drafts.go)
		card.BorderStyle(ui.BorderDashed)
	}
	selected := s.selected == a.ID
	hovered := card.Hovered()
	switch {
	case selected:
		card.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 0, 0, 6, k.AccentGlow)
	case lifted:
		card.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 12, 40, 0, k.GlassShadow)
	case hovered:
		card.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 0, 0, 3, k.AccentGlow)
	default:
		card.Shadow(0, 2, 12, 0, k.AccentGlow)
	}
	still := g.fresh || !g.motion
	glow := vendorColor(k, a.Icon)
	if running {
		card.Draw(func(p *ui.Painter, r ui.Rect) {
			al := float32(.6)
			if !still {
				p.AnimationFrameRate(30)
				t := float64(p.Now().UnixMilli()%6400) / 3200 // 0..2, alternate
				if t > 1 {
					t = 2 - t
				}
				e := float32((1 - math.Cos(t*math.Pi)) / 2)
				al = .15 + .75*e
			}
			p.Shadow(r, radius, 0, 0, 26, 2, glow.Alpha(.45*al))
			ring(p, r, 0, radius, 1, glow.Alpha(.5*al))
		})
	}
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if waiting {
			al := float32(.8)
			if !still {
				p.AnimationFrameRate(30)
				t := float64(p.Now().UnixMilli()%1600) / 1600
				al = .2 + .7*float32((1+math.Cos(t*2*math.Pi))/2)
			}
			ring(p, r, 3, radius+3, 2, k.Orange.Alpha(al))
		}
		if s.link.over == a.ID {
			ring(p, r, 3, radius+3, 3, k.Accent)
		} else if g.linkOK[a.ID] {
			ring(p, r, 3, radius+3, 1.5, k.Accent.Alpha(.45))
		}
		if selected {
			ring(p, r, 2, radius+2, 2, k.Accent)
		} else if isHit {
			ring(p, r, 3, radius+3, 2, k.Accent)
		}
	})

	// Input: a click selects (the side panel), a double click opens the
	// conversation, a drag moves the card (a finger pans), a right click
	// opens the menu.
	if a.BgTask != "" && a.Activity != "" {
		card.Tooltip(a.Activity) // its last line of output
	}
	g.cardInput(card, n)
	menu := func(mn *ui.Menu) { g.s.menuLive = true; g.menuItems(mn, n, a) }
	if !plan {
		card.PopoverMenu(menu, nui.ContextLook(c))
	}

	card.Children(func() {
		layer := ui.Column(c).Fill().Clip().Radius(radius)
		op := g.lodIn
		if off || plan || a.Draft {
			op *= .55
		}
		if a.Ended { // a sub-agent or background task that is over: faint
			op *= .5
		}
		asleep := nui.Sleeping(*a)
		if asleep { // asleep: grey, with its moon (card.go)
			op *= .6
		}
		if op < 1 {
			layer.Opacity(op)
		}
		layer.Children(func() { g.layer(n, a, pend, off) })
		if asleep && g.lod != LodFar {
			fs := g.fz(11, 13, 16)
			nui.Icon(c, "moon", fs).TextColor(k.Text3).Absolute().Right(fs * .8).Bottom(fs * .6).Tooltip(nui.AsleepText(*a))
		}
		g.bubble(a) // card.go: "Approve?", "Blocked", "Conflict"
		if !plan && !sub && (hovered || selected) && g.lod != LodFar && !s.drag.moved && s.link.from == "" && g.canDraft() && !IsAdvisor(a) && a.BgTask == "" {
			g.addUnderButton(n, a)
		}
		showActs := !plan && (hovered || s.menuOpen == a.ID) && g.lod != LodFar && !(s.drag.moved) && !(g.lod == LodMid && sub) && !g.p.Phone
		if showActs && s.link.from == "" {
			g.actions(n, a, menu)
		}
		linking := s.link.from == a.ID
		if linking || !plan && s.link.from == "" && g.lod != LodFar && !s.drag.moved && (hovered || selected || s.menuOpen == a.ID) && g.canLink(n, a) {
			g.linkHandle(n, a)
		}
	})
}

// cardInput handles a card's clicks and drags.
func (g *gview) cardInput(card ui.Element, n *Node) {
	s := g.s
	if s.link.from != "" {
		return // the press is the line's (link.go)
	}
	if card.Pressed() && s.drag.id == "" {
		s.drag = dragState{id: n.ID}
		s.lastInput = g.now
		s.hoverID = ""
		pt, _, _ := card.PressedPointer()
		if pt == ui.PointerTouch || g.p.Phone || n.Agent == nil {
			s.drag.panning = true
		}
	}
	if dx, dy, ok := card.Dragged(); ok && s.drag.id == n.ID {
		s.lastInput = g.now
		if s.drag.panning {
			if dx != 0 || dy != 0 {
				s.drag.moved = true
				g.pan(dx*s.v.k, dy*s.v.k)
			}
		} else {
			s.drag.dx += dx
			s.drag.dy += dy
			if !s.drag.moved && math.Hypot(float64(s.drag.dx*s.v.k), float64(s.drag.dy*s.v.k)) > 4 {
				s.drag.moved = true
				s.markUser("nodes.go:419")
				s.pendingOpen = ""
			}
		}
	}
	if _, _, ended := card.DragEnded(); ended || card.PressCanceled() || (!card.Pressed() && s.drag.id == n.ID) {
		if s.drag.id == n.ID {
			if s.drag.moved {
				s.suppressClick = true
				if !s.drag.panning && !card.PressCanceled() {
					id, dx, dy := s.drag.id, s.drag.dx, s.drag.dy
					was, had := CurrentPrefs(g.p.App).Pos[CurrentPrefs(g.p.App).GroupBy][id]
					g.undoOffset(id, was, had) // ⌘Z puts it back (undo.go)
					SetPrefs(g.p.App, func(p *Prefs) {
						pos := p.Pos[p.GroupBy]
						if pos == nil {
							pos = map[string]Offset{}
						}
						cur := pos[id]
						pos[id] = Offset{cur.X + dx, cur.Y + dy}
						p.Pos[p.GroupBy] = pos
					})
				}
			}
			s.drag = dragState{}
		}
	}
	if card.DoubleClicked() {
		s.suppressClick = false
		if s.renaming == "" {
			g.doubleTap(n)
		}
		return
	}
	if card.Clicked() {
		if s.suppressClick {
			s.suppressClick = false
			return
		}
		if card.ClickModifiers()&ui.Cmd != 0 {
			g.openBeside(n) // ⌘-click (panel.go)
			return
		}
		g.tap(n)
	}
	// The hover card, after a moment on a card.
	if card.Hovered() && s.drag.id == "" {
		if s.hoverID != n.ID {
			s.hoverID, s.hoverSince = n.ID, g.now
		}
	} else if s.hoverID == n.ID {
		s.hoverID = ""
	}
}

// menuItems are a card's menu (canvas_nodes.tsx's MenuItems).
func (g *gview) menuItems(m *ui.Menu, n *Node, a *client.Agent) {
	g.s.menuLive = true
	if a.Draft {
		g.draftMenu(m, a)
		return
	}
	if a.BgTask != "" {
		g.bgTaskMenu(m, a)
		return
	}
	if IsAdvisor(a) {
		g.advisorMenu(m, a)
		return
	}
	sub := n.Kind == KindSub
	id := a.ID
	if m.Item(nui.T("Open conversation")).Chosen() {
		g.act("open", id)
	}
	if !sub && m.Item(nui.T("Fork")).Chosen() {
		g.act("fork", id)
	}
	m.Separator()
	if m.Item(nui.T("Rename")).Chosen() {
		g.act("rename", id)
	}
	if _, ok := g.p.App.Backend().(nui.Terminals); ok && !sub && m.Item(nui.T("Open in terminal")).Chosen() {
		g.act("terminal", id)
	}
	if g.subCount[id] > 0 && m.Item(nui.T("Show sub-agents")).Chosen() {
		setFold(g.p.App, "a:"+id, true)
	}
	if a.HandedTo != "" && m.Item(nui.HandedOffText(a.HandedToName)).Chosen() {
		g.p.Go("/session/" + a.HandedTo)
	}
	if g.canFull && a.Status == client.StatusError && !nui.Sleeping(*a) && m.Item(nui.T("Resume")).Chosen() {
		g.act("resume", id) // one that failed: Resume (Wake is for one asleep)
	}
	if g.canFull && a.TaskID != "" && g.p.App.CanReclaimMembers() && a.Role == client.RoleLead && g.hasKids(id) &&
		m.Item(nui.T("Put all idle to sleep")).Chosen() {
		g.p.App.ReclaimMembers(a.TaskID, "")
	}
	if g.canFull && !sub && m.Item(nui.T("Add an agent…")).Chosen() {
		g.act("addagent", id)
	}
	if !sub && g.canAddAdvisor(a) && m.Item(nui.T("Add an advisor…")).Chosen() {
		g.act("addadvisor", id)
	}
	if g.canLink(n, a) {
		m.Separator()
		if m.Item(nui.T("Move under…")).Chosen() {
			g.act("move-under", id)
		}
		if client.CanDetach(g.w, id) && m.Item(nui.T("Detach from team")).Chosen() {
			g.act("detach", id)
		}
	}
	if !sub && g.canSaveTemplate(a) && m.Item(nui.T("Save as template…")).Chosen() {
		g.askSaveTemplate(a)
	}
	if !sub {
		g.roleItems(m, a) // drafts.go: set as lead / member / reviewer, an advisor for it
	}
	if m.Item(nui.T("Only this project")).Chosen() {
		g.act("only", id)
	}
	if !sub {
		// The four close items, as the sidebar's and the conversation's
		// menus have them: stop this turn, put to sleep (wake), archive,
		// delete… (nui/closeitems.go).
		m.Separator()
		g.p.App.CloseItems(m, nui.NodeOfAgent(g.p.App.Workspace(), *a), false)
	}
}

// addUnderButton is the ＋ at a card's bottom right, on hover: the "＋ New"
// menu, making things under this agent (newmenu.go).
func (g *gview) addUnderButton(n *Node, a *client.Agent) {
	c, k := g.c, g.k
	sz := handleSize(g.kq)
	label := nui.T("Add under {0}", CardName(*a))
	b := ui.ButtonBase(c.Key("addunder:"+a.ID)).Absolute().Right(-sz/2).Bottom(-sz/2).Size(sz, sz).Radius(sz/2).Center().ZIndex(4).
		Background(k.SegOn).Border(max(1, 1.5/g.kq), k.Hairline).TextColor(k.Text2).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(k.Accent).TextColor(k.AccentInk)
	}
	b.Children(func() { nui.Icon(c, "plus", sz*.6) })
	if b.Clicked() {
		r, _ := g.screenRect(a.ID)
		g.openNew(newWhere{kind: "node", parent: a.ID}, r.X+r.W, r.Y+r.H+4)
	}
}

// hasKids says whether an agent has agents under it.
func (g *gview) hasKids(id string) bool {
	for i := range g.w.Agents {
		if g.w.Agents[i].ParentID == id && g.w.Agents[i].Role != client.RoleSubagent {
			return true
		}
	}
	return false
}

// actions is the glass capsule of hover actions over a card's top right edge.
func (g *gview) actions(n *Node, a *client.Agent, menu func(*ui.Menu)) {
	c, k, s := g.c, g.k, g.s
	nui.Glass(c, ui.Row(c).Absolute().Right(12).Top(-16).Height(32).Padding(0, 2).Radius(nui.RBtn).AlignItems(ui.Center)).
		Background(k.GlassBG.Over(k.WindowTint)).ZIndex(3).Children(func() {
		btn := func(icon, label string) ui.Element {
			b := ui.ButtonBase(c).Size(28, 28).Radius(6).Center().TextColor(k.Text2).Label(label).Tooltip(label)
			if b.Hovered() {
				b.Background(k.Hover).TextColor(k.Text)
			}
			return b.Children(func() { nui.Icon(c, icon, 14) })
		}
		if !a.Draft && btn("open", nui.T("Open conversation")).Clicked() {
			g.act("open", a.ID)
		}
		if a.Draft && g.canDraft() && btn("play", nui.T("Launch")).Clicked() {
			g.launchDrafts([]string{a.ID})
		}
		if !a.Draft && n.Kind != KindSub && n.Kind != KindAdvisor && btn("fork", nui.T("Fork")).Clicked() {
			g.act("fork", a.ID)
		}
		open := s.menuOpen == a.ID
		more := btn("more", nui.T("More"))
		more.PopoverMenuButton(menu, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &open}))
		if open {
			s.menuOpen = a.ID
		} else if s.menuOpen == a.ID {
			s.menuOpen = ""
		}
	})
}

// name is an agent's name, or the field renaming it.
func (g *gview) name(a *client.Agent, sub bool, fs float32, grow bool) {
	c, k, s := g.c, g.k, g.s
	if s.renaming == a.ID {
		in := ui.TextInput(c, &s.renameText).AutoFocus().FontSize(fs).FontWeight(600).Grow(1).MinWidth(0).Height(fs*1.6).
			Padding(0, 6).Radius(6).Border(1, k.Accent).Background(k.FieldBG).Shadow(0, 0, 0, 3, k.AccentSoft).MaxLength(40).Label(nui.T("Rename"))
		if in.Submitted() {
			g.rename(a.ID, s.renameText)
		} else if in.Shortcut(0, ui.KeyEscape) {
			s.renaming = ""
		} else if in.FocusLeft() {
			g.rename(a.ID, s.renameText)
		}
		return
	}
	name := CardName(*a)
	if sub {
		name = clipName(a.Name)
	}
	t := ui.Text(c, name).FontSize(fs).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
	if grow {
		t.Grow(1)
	}
}

// layer is the card's content at the zoom's level of detail.
func (g *gview) layer(n *Node, a *client.Agent, pend int, off bool) {
	c, k := g.c, g.k
	sub := n.Kind == KindSub
	st := string(a.Status)
	if a.Background {
		st = string(client.StatusRunning)
	}
	if pend > 0 {
		st = "waiting"
	}
	stCol := statusColor(k, st)
	if off {
		stCol = k.Gray
	}
	tName, tSm, tBody, tXs := g.fz(11, 14, 17), g.fz(11, 12, 14), g.fz(11, 13, 15), g.fz(11, 11, 13)
	tLogo := min(80, g.fz(14, 24, 24))
	px, py, gap := min(14, 14/g.kq), min(12, 12/g.kq), min(6, 6/g.kq)
	if sub {
		px, py, gap = min(10, 10/g.kq), min(8, 8/g.kq), min(2, 2/g.kq)
	}
	// Zoomed out near the mid level, the text holds its smallest readable
	// size and so takes more of the card: closer lines and slimmer pills
	// keep the three lines inside the same box. They close in step with
	// the zoom (tightOf), so nothing jumps at tightBelow.
	g.tight = g.lod == LodNormal && g.kq < tightBelow
	defer func() { g.tight = false }()
	if g.tight {
		t := g.tightOf()
		py, gap = 7+5*t, 2+4*t
		if sub {
			py, gap = 3+5*t, 2*t
		}
	}
	switch g.lod {
	case LodFar:
		ui.Box(c).Fill().Center().Padding(6).Children(func() {
			if sub {
				d := g.fz(6, 12, 10)
				nui.Dot(c, stCol, d)
			} else {
				g.markDot(a, tLogo, st, off)
			}
		})
		if g.multi() && !sub {
			sz := min(28, 8/g.kq)
			ui.Box(c).Absolute().Left(n.W*.08).Top((n.H-sz)/2).Size(sz, sz).Radius(sz / 2).Background(machineColor(k, g.machines.of(a).slot))
		}
		return
	case LodMid:
		ui.Row(c).Fill().Padding(py, px).Gap(tName * .55).AlignItems(ui.Center).Children(func() {
			if sub {
				nui.Dot(c, stCol, tSm*.55)
				g.name(a, true, tSm, true)
				return
			}
			g.markDot(a, tLogo, st, off)
			g.name(a, false, tName, true)
		})
		return
	}
	near := g.lod == LodNear
	var meta []string
	if near {
		if pend > 0 {
			meta = append(meta, nui.T("{0} pending", pend))
		}
		meta = append(meta, money(a.CostUSD), tokens(a.TokensIn+a.TokensOut)+" tokens")
		if t := nui.AgoText(a.Updated); t != "" {
			meta = append(meta, t)
		}
	}
	activity := func() string {
		switch {
		case a.Planned:
			return nui.T("Planned: not started yet")
		case a.Draft && a.Activity == client.NotLaunchedYet:
			return nui.T(client.NotLaunchedYet)
		case a.BgTask != "":
			return bgLine(a, g.now)
		case off:
			return nui.T("Offline, reconnecting")
		case sub && pend > 0 && !near:
			return nui.T("Awaiting approval · {0}", pend)
		case a.Asleep:
			return nui.AsleepText(*a)
		case a.Background:
			return nui.T("Running in the background")
		case a.Activity != "":
			return ShortPaths(a.Activity)
		}
		return stateWord(string(a.Status))
	}
	col := ui.Column(c).Fill().Padding(py, px).Gap(gap)
	if sub {
		col.Justify(ui.Center)
	}
	col.Children(func() {
		if sub {
			ui.Row(c).Gap(tSm * .5).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.Dot(c, stCol, tSm*.55)
				g.name(a, true, tSm, true)
				if near {
					g.statusTag(a, tSm)
				}
			})
			ui.Text(c, activity()).FontSize(tXs).TextColor(k.Text2).SingleLine().MinWidth(0)
			if near && a.BgTask == "" { // a background task has no cost of its own
				ui.Text(c, strings.Join(meta, " · ")).FontSize(tXs).TextColor(k.Text3).SingleLine().FontFeatures("tnum")
			}
			if a.Mode == "bypass" {
				ui.Box(c).Absolute().Right(8).Top(-9).Children(func() { g.bypass(a, tSm) })
			}
			return
		}
		ui.Row(c).Gap(tName * .55).AlignItems(ui.Center).MinWidth(0).Children(func() {
			nui.Mark(c, a.Icon, a.ProgramName, tLogo)
			g.name(a, false, tName, true)
			g.histCount(a, tXs)
			g.statusTag(a, tSm)
		})
		ui.Row(c).Gap(tSm * .5).AlignItems(ui.Center).MinWidth(0).Children(func() {
			line := modelLine(a, g.w, true)
			if n.Kind == KindAdvisor {
				line = g.advisorLine(a)
				nui.Icon(c, "suggest", tSm).TextColor(k.Text3).Shrink(0).Tooltip(nui.T("Advisor"))
			}
			ui.Text(c, line).FontSize(tSm).TextColor(k.Text2).SingleLine().Grow(1).MinWidth(0).Shrink(1)
			if g.multi() {
				m := g.machines.of(a)
				ui.Row(c).Gap(tSm * .4).AlignItems(ui.Center).Shrink(0).MaxWidth(n.W * .45).Tooltip(m.name).Children(func() {
					ui.Box(c).Size(tSm*.65, tSm*.65).Radius(2).Background(machineColor(k, m.slot))
					ui.Text(c, clipName(m.name)).FontSize(tSm).TextColor(k.Text2).SingleLine().Shrink(1)
				})
			}
			if a.Mode == "bypass" {
				g.bypass(a, tSm)
			}
		})
		t := ui.Text(c, activity()).FontSize(tBody).TextColor(k.Text2).SingleLine().MinWidth(0)
		if off {
			t.TextColor(k.Text3)
		}
		if a.Planned {
			t.Tooltip(nui.T(client.NotStartedYet))
		} else if a.Activity != "" {
			t.Tooltip(a.Activity)
		}
		if near {
			ui.Box(c).Radius(nui.RBtn).Background(k.Well).Padding(tXs*.3, tXs*.7).Shrink(0).Children(func() {
				if m, ok := g.lastMsg[a.ID]; ok {
					ui.RichText(c,
						ui.Span{Text: nameOf(g.w, m.From) + " → " + nameOf(g.w, m.To), Weight: 600, Color: k.Text, Size: tXs},
						ui.Span{Text: "：" + m.Text, Color: k.Text2, Size: tXs}).FontSize(tXs).MaxLines(2).LineHeight(1.35)
				} else {
					ui.Text(c, nui.T("No messages yet")).FontSize(tXs).TextColor(k.Text3)
				}
			})
			ui.Row(c).MinWidth(0).Children(func() {
				rest := meta
				if pend > 0 && len(meta) > 0 {
					ui.Text(c, meta[0]).FontSize(tXs).FontWeight(600).TextColor(k.OrangeFG).SingleLine().Shrink(0)
					rest = meta[1:]
					if len(rest) > 0 {
						ui.Text(c, "·").FontSize(tXs).TextColor(k.Text3).Padding(0, 4).Shrink(0) // a lone " · " loses its spaces
					}
				}
				ui.Text(c, strings.Join(rest, " · ")).FontSize(tXs).TextColor(k.Text3).SingleLine().MinWidth(0).FontFeatures("tnum")
			})
		}
	})
}

// chip is "+N sub-agents" (or "+N earlier rounds"). It stays inside its
// layout box at every zoom — never over the card above — with its icon
// and words centred: where the words would not fit the box, it says
// "+N", and at the far level it is a plain pill.
func (g *gview) chip(n *Node) {
	c, k := g.c, g.k
	// The words at their readable size, but never taller than the box
	// and the gap under it allow (a chip is its parent's last child: at
	// least the sub-agents' gap of 10 is free below), nor wider. It hangs
	// from its top, so it never reaches the card above.
	want := g.fz(11, 11, 13)
	bh := min(n.H+10, max(n.H, want*2))
	fs := min(want, bh*.5)
	label := ""
	tip := nui.T("Show sub-agents")
	if n.Rounds != "" {
		label = nui.T("{0} earlier rounds", n.Hidden)
		tip = nui.T("Show earlier rounds")
	} else if n.Finished {
		label = nui.T("{0} finished", n.Hidden)
	} else if n.Hidden == 1 {
		label = nui.T("1 sub-agent")
	} else {
		label = nui.T("{0} sub-agents", n.Hidden)
	}
	// The whole label, never cut: the chip is as wide as its words (it
	// may grow right, into the gap before the next column, as it is a
	// leaf); where they don't fit even so, or would be too small to
	// read, it says "+N".
	cw := n.W
	short := fs*g.s.v.k < 7
	if !short {
		need := fs + fs*.3 + textWidth(g.p.App, label, fs, 600) + 2*fs
		if need > n.W+56 {
			short = true
		} else {
			cw = max(n.W, need)
		}
	}
	b := ui.ButtonBase(c).Absolute().Left(0).Top(0).Width(cw).Height(bh).Radius(999).Justify(ui.Center).AlignItems(ui.Center)
	nui.Glass(c, b).Shadow(0, 2, 8, 0, k.GlassShadow)
	b.Label(label).Tooltip(tip)
	fg := k.Text2
	if b.Hovered() {
		fg = k.AccentInk
	}
	b.Children(func() {
		if g.lod == LodFar {
			return
		}
		ui.Row(c).Gap(fs * .3).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "plus", fs).TextColor(fg)
			t := label
			if short {
				t = itoa(n.Hidden)
			}
			ui.Text(c, t).FontSize(fs).FontWeight(600).TextColor(fg).NoWrap().LineHeight(1).Shrink(0)
		})
	})
	if b.Clicked() {
		if n.Rounds != "" {
			setFold(g.p.App, "l:"+n.Rounds, true)
		} else {
			setFold(g.p.App, "a:"+n.Parent, true)
		}
	}
}

// textWidth measures a line of text at a size and weight, shaped by the
// system's text engine at that size (the cards lay their text out in
// world units, and the system font tracks small sizes wider); kept for
// the next frames.
func textWidth(a *nui.App, s string, fs float32, weight int) float32 {
	key := fmt.Sprintf("%s|%.2f|%d", s, fs, weight)
	w, ok := pageStateOf(a).widths[key]
	if !ok {
		if len(pageStateOf(a).widths) > 4096 {
			pageStateOf(a).widths = map[string]float32{}
		}
		for _, gl := range ui.Shape(s, ui.Font{Size: fs, Weight: weight}) {
			w = max(w, gl.X+gl.Advance)
		}
		w = w*1.02 + 1
		pageStateOf(a).widths[key] = w
	}
	return w
}

// summary is a folded tree: status, agents, pending approvals, cost.
func (g *gview) summary(n *Node, isHit bool) {
	c, k := g.c, g.k
	gr := g.s.L.GroupByKey[n.Sum]
	if gr == nil {
		return
	}
	b := ui.ButtonBase(c).Fill().Radius(nui.RStrip).Background(k.FrostBG).Border(1, k.FrostBorder).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Column().AlignItems(ui.Stretch).Justify(ui.Start).Tooltip(nui.T("Expand the tree"))
	if b.Hovered() {
		b.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 0, 0, 3, k.AccentGlow)
	} else {
		b.Shadow(0, 2, 12, 0, k.AccentGlow)
	}
	if gr.Status == "waiting" || isHit {
		col := k.Orange
		if isHit {
			col = k.Accent
		}
		b.DrawOver(func(p *ui.Painter, r ui.Rect) { ring(p, r, 3, nui.RStrip+3, 2, col) })
	}
	var recent time.Time
	for _, a := range gr.Agents {
		if a.Updated.After(recent) {
			recent = a.Updated
		}
	}
	tName, tSm, tXs := g.fz(11, 14, 17), g.fz(11, 12, 14), g.fz(11, 11, 13)
	px, py := min(14, 14/g.kq), min(12, 12/g.kq)
	gap := float32(6)
	b.Children(func() {
		g.tight = g.lod == LodNormal && g.kq < tightBelow // as a card's (layer)
		defer func() { g.tight = false }()
		if g.tight {
			t := g.tightOf()
			py, gap = 7+5*t, 2+4*t
		}
		if g.lod <= LodMid {
			pad := float32(6)
			if g.lod == LodMid {
				pad = px
			}
			ui.Row(c).Fill().Padding(py, pad).Gap(tName * .55).AlignItems(ui.Center).Opacity(g.lodIn).Children(func() {
				nui.Dot(c, statusColor(k, gr.Status), tName*.55)
				ui.Text(c, gr.Title).FontSize(tName).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1).Grow(1)
				if g.lod == LodMid {
					g.counts(gr, tSm)
				}
			})
			return
		}
		ui.Column(c).Fill().Padding(py, px).Gap(gap).Opacity(g.lodIn).Children(func() {
			ui.Row(c).Gap(tName * .55).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.Dot(c, statusColor(k, gr.Status), tName*.55)
				ui.Text(c, gr.Title).FontSize(tName).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Grow(1).Shrink(1)
				g.wfBadge(gr.TaskID, tSm)
			})
			ui.Row(c).Children(func() {
				if gr.Approvals > 0 {
					g.pill(nui.T("Awaiting approval · {0}", gr.Approvals), nui.ToneWarn, tSm)
				} else {
					tone := nui.ToneGray
					switch gr.Status {
					case "running":
						tone = nui.ToneOK
					case "waiting":
						tone = nui.ToneWarn
					case "error":
						tone = nui.ToneError
					}
					g.pill(stateWord(gr.Status), tone, tSm)
				}
			})
			parts := []string{nui.AgentsText(started(gr.Agents)), money(gr.Cost)}
			if t := nui.AgoText(recent); t != "" {
				parts = append(parts, t)
			}
			ui.Text(c, strings.Join(parts, " · ")).FontSize(tXs).TextColor(k.Text3).SingleLine()
		})
	})
	if b.Clicked() {
		setFold(g.p.App, "g:"+baseKey(gr.Key), true)
	}
}

// wfBadge marks a tree run by a workflow (its kind's icon).
func (g *gview) wfBadge(taskID string, fs float32) {
	if taskID == "" {
		return
	}
	for _, t := range g.w.Tasks {
		if t.ID == taskID && len(t.Badges) > 0 {
			k := g.k
			ui.Row(g.c).Gap(3).Height(g.pillH(fs)).Padding(0, fs*.5).Radius(999).Background(k.Well).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, b := range t.Badges {
					nui.Icon(g.c, badgeIcon(b), fs).TextColor(k.Text2)
				}
			})
			return
		}
	}
}

func badgeIcon(b string) string {
	switch b {
	case "loop":
		return "loop"
	case "trigger":
		return "bolt"
	case "watch":
		return "eye"
	}
	return "schedule"
}

var regionIcons = map[GroupBy]string{ByProject: "folder", ByDevice: "cpu", ByVendor: "sparkle", ByStatus: "list.bullet"}

func regionIcon(a *nui.App) string {
	if i, ok := regionIcons[CurrentPrefs(a).GroupBy]; ok {
		return i
	}
	return "folder"
}

// strip is a folded region: one title strip.
func (g *gview) strip(n *Node) {
	c, k := g.c, g.k
	gr := g.s.L.GroupByKey[n.Sum]
	if gr == nil {
		return
	}
	fs := g.fz(11, nui.FS, 17)
	b := nui.Glass(c, ui.ButtonBase(c).Fill().Padding(0, 16).Gap(8).Radius(nui.RStrip).Justify(ui.Start).AlignItems(ui.Center)).
		Tooltip(nui.T("Expand the region"))
	if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	b.Children(func() {
		nui.Icon(c, "chevron.right", fs*.9).TextColor(k.Text3)
		nui.Icon(c, regionIcon(g.p.App), fs*1.05).TextColor(k.Text3)
		ui.Text(c, gr.Title).FontSize(fs).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
		ui.Text(c, nui.AgentsText(started(gr.Agents))).FontSize(fs).TextColor(k.Text3).SingleLine().Shrink(0)
		g.counts(gr, fs*.92)
		ui.Box(c).Grow(1)
		if gr.Cost > 0 {
			ui.Text(c, money(gr.Cost)).FontSize(fs).TextColor(k.Text3).FontFeatures("tnum").Shrink(0)
		}
	})
	if b.Clicked() {
		setFold(g.p.App, "g:"+gr.Key, true)
	}
}

// wfCard is a schedule or trigger with no run now.
func (g *gview) wfCard(n *Node) {
	c, k := g.c, g.k
	var f *client.WorkflowInfo
	for i := range g.w.Workflows {
		if g.w.Workflows[i].ID == n.Wf {
			f = &g.w.Workflows[i]
		}
	}
	if f == nil {
		return
	}
	tName, tSm := g.fz(11, 14, 17), g.fz(11, 12, 14)
	tLogo := min(80, g.fz(14, 24, 24))
	card := ui.Column(c).Fill().Radius(nui.RStrip).Background(k.FrostBG).Border(1, k.Dash).BorderStyle(ui.BorderDashed).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Tooltip(f.Title)
	icon := "schedule"
	if len(f.Badges) > 0 {
		icon = badgeIcon(f.Badges[0])
	}
	card.Children(func() {
		if g.lod == LodFar {
			ui.Box(c).Fill().Center().Children(func() { nui.Icon(c, icon, tLogo).TextColor(k.Text3) })
			return
		}
		ui.Column(c).Fill().Padding(min(12, 12/g.kq), min(14, 14/g.kq)).Gap(8).Justify(ui.Center).Children(func() {
			ui.Row(c).Gap(tName * .55).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.Icon(c, icon, tName*1.15).TextColor(k.Text3)
				ui.Text(c, f.Title).FontSize(tName).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
			})
			if g.lod >= LodNormal {
				var parts []string
				if f.Cron != "" {
					parts = append(parts, f.Cron)
				}
				if f.Paused {
					parts = append(parts, nui.T("Paused"))
				}
				if len(parts) > 0 {
					ui.Text(c, strings.Join(parts, " · ")).FontSize(tSm).TextColor(k.Text2).SingleLine()
				}
			}
		})
	})
}
