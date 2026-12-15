package graph

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"math"
	"net/url"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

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
	if !sub && m.Item(nui.T("Fork…")).Chosen() {
		g.act("fork", id)
	}
	m.Separator()
	if m.Item(nui.T("Rename")).Chosen() {
		g.act("rename", id)
	}
	if _, ok := g.p.App.Backend().(nui.Terminals); ok && !sub && m.Item(nui.T("Open in terminal")).Chosen() {
		g.act("terminal", id)
	}
	if t, ok := subTask(g.w, a); ok && g.canFull && m.Item(nui.T("Stop")).Chosen() {
		// a sub-agent in the background: its task stops it (bgtasks.go)
		g.p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.SessionAPI)
			if !ok {
				return errUnsupported
			}
			return ops.StopBackground(ctx, a.ParentID, t.ID)
		}, nil)
	}
	if g.subCount[id] > 0 && m.Item(nui.T("Show sub-agents")).Chosen() {
		setFold(g.p.App, "a:"+id, true)
	}
	if a.HandedTo != "" && m.Item(nui.HandedOffText(a.HandedToName)).Chosen() {
		g.p.Go("/session/" + a.HandedTo)
	}
	if g.canFull && a.State == client.StError && !nui.Sleeping(*a) && m.Item(nui.T("Resume")).Chosen() {
		g.act("resume", id) // one that failed: Resume (Wake is for one asleep)
	}
	if g.canFull && !sub && m.Item(nui.T("Add an agent…")).Chosen() {
		g.act("addagent", id)
	}
	if !sub && g.canAddAdvisor(a) && m.Item(nui.T("Add an advisor…")).Chosen() {
		g.act("addadvisor", id)
	}
	if !sub && g.p.App.CanMoreVersions(g.w, *a) {
		g.p.App.MoreVersionsMenu(m, *a)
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
	if g.canFull && !sub && m.Item(nui.T("Add to plan…")).Chosen() {
		// The plan page's new-plan drawer, going to this agent.
		g.p.Go("/plan?new=1&target=" + url.QueryEscape(a.ID))
	}
	if g.canFull && !sub && m.Item(nui.T("Automate after…")).Chosen() {
		nui.EditRule(g.p.App, client.AutoRule{
			Name: nui.T("After {0} finishes", CardName(*a)),
			When: client.AutoWhen{Kind: client.WhenDone, Place: a.ID},
			Where: client.AutoWhere{
				Place: a.ID,
				Dir:   a.Dir,
			},
			What: client.AutoWhat{Do: client.DoTask},
		})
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
	b := kit.Fill(ui.ButtonBase(c.Key("addunder:"+a.ID)).Absolute().Right(-sz/2).Bottom(-sz/2).Size(sz, sz), k.SegOn, sz/2).Center().ZIndex(4).Border(max(1, 1.5/g.kq), k.Hairline).TextColor(k.Text2).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(k.Accent).TextColor(k.AccentInk)
	}
	b.Children(func() { nui.Icon(c, "plus", sz*.6) })
	if b.Clicked() {
		r, _ := g.screenRect(a.ID)
		g.openNew(newWhere{kind: "node", parent: a.ID}, r.X+r.W, r.Y+r.H+4)
	}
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
		if !a.Draft && n.Kind != KindSub && n.Kind != KindAdvisor && btn("fork", nui.T("Fork…")).Clicked() {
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
