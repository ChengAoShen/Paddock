package graph

import (
	"math"
	"net/url"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// dragged reports whether the press just let go moved something: its click
// does nothing then.
func (g *gview) dragged() bool { return g.s.noClick }

// cardInput handles an agent's card: a click selects it (the side panel), a
// double click opens the conversation, a drag moves the card (a finger pans).
func (g *gview) cardInput(card ui.Element, id string, n *ui.Memo[Node]) {
	s := g.s
	g.dragCard(card, id, func(e ui.PointerEvent) bool { return e.Pointer == ui.PointerTouch || g.p.Phone })
	card.OnClick(func() {
		switch {
		case g.dragged():
		case s.clicks == 2:
			if s.renaming.Peek() == "" {
				g.doubleTap(n.Peek())
			}
		case nui.CmdClick():
			g.openBeside(n.Peek()) // ⌘-click (panel.go)
		default:
			g.tap(n.Peek())
		}
	}).OnHover(func(in bool) {
		switch {
		case in:
			s.over.Set(id)
			g.hoverSoon()
		case s.over.Peek() == id:
			s.over.Set("")
			g.unhover()
		}
	})
}

// panOnly has a drag on a card that is no agent's pan the view.
func (g *gview) panOnly(card ui.Element, id string) {
	g.dragCard(card, id, func(ui.PointerEvent) bool { return true })
}

// dragCard has the pointer drag card id: the view, where pans says so, else
// the card and its subtree.
func (g *gview) dragCard(card ui.Element, id string, pans func(ui.PointerEvent) bool) {
	s := g.s
	card.OnPointer(func(e ui.PointerEvent) {
		d := s.drag.Peek()
		switch e.Kind {
		case ui.PointerPress:
			s.noClick, s.at, s.clicks = false, e.Window, e.Clicks
			if e.Button != 0 {
				return
			}
			s.lastInput = g.now()
			g.unhover()
			s.drag.Set(dragState{id: id, panning: pans(e)})
		case ui.PointerMove:
			if d.id != id {
				return
			}
			dx, dy := e.Window.X-s.at.X, e.Window.Y-s.at.Y
			if !d.moved && math.Hypot(float64(dx), float64(dy)) <= 4 {
				return // a click may move a little
			}
			d.moved, s.noClick, s.at, s.lastInput = true, true, e.Window, g.now()
			if d.panning {
				g.pan(dx, dy)
			} else {
				k := s.view.Peek().k
				d.dx, d.dy = d.dx+dx/k, d.dy+dy/k
				s.userView = true
			}
			s.drag.Set(d)
		default:
			if d.id != id {
				return
			}
			if d.moved && !d.panning && e.Kind == ui.PointerRelease {
				g.dropCard(d)
			}
			s.drag.Set(dragState{})
			if s.over.Peek() == id {
				g.hoverSoon()
			}
		}
	})
}

// dropCard keeps a card where it was dragged; ⌘Z puts it back (undo.go).
func (g *gview) dropCard(d dragState) {
	g.s.arrangedAt = g.now()
	pr := CurrentPrefs(g.p.App)
	was, had := pr.Pos[pr.GroupBy][d.id]
	g.undoOffset(d.id, was, had)
	g.offset(d.id, d.dx, d.dy)
}

// offset moves a card by dx, dy from where the layout has it.
func (g *gview) offset(id string, dx, dy float32) {
	SetPrefs(g.p.App, func(p *Prefs) {
		pos := p.Pos[p.GroupBy]
		if pos == nil {
			pos = map[string]Offset{}
			p.Pos[p.GroupBy] = pos
		}
		cur := pos[id]
		pos[id] = Offset{cur.X + dx, cur.Y + dy}
	})
}

// hoverSoon shows the hover card after a moment on a card; unhover puts it
// away, and starts the moment again.
func (g *gview) hoverSoon() {
	s := g.s
	if s.hoverStop != nil {
		s.hoverStop()
	}
	id := s.over.Peek()
	s.hoverStop = g.c.After(hoverDelay, func() {
		if s.over.Peek() == id && s.drag.Peek().id == "" && s.tipped == 0 {
			s.hover.Set(id)
		}
	})
}

// tip gives a part of a card a tooltip of its own. Over it the card's
// hover card goes away, so that only the innermost shows; tip "" is none.
func (g *gview) tip(part ui.Element, tip func() string) ui.Element {
	s := g.s
	over := false
	leave := func() {
		if over {
			over = false
			s.tipped--
			if s.over.Peek() != "" {
				g.hoverSoon()
			}
		}
	}
	ui.OnCleanup(leave)
	return part.Tooltip(tip).OnHover(func(in bool) {
		if !in {
			leave()
		} else if !over && ui.Untrack(tip) != "" {
			over = true
			s.tipped++
			s.hover.Set("")
		}
	})
}

func (g *gview) unhover() {
	g.s.hover.Set("")
	if g.s.over.Peek() != "" {
		g.hoverSoon()
	}
}

// menuItems are a card's menu (canvas_nodes.tsx's MenuItems).
func (g *gview) menuItems(m *nui.Menu, id string) {
	g.s.menus++ // nothing reorders under a menu
	ui.OnCleanup(func() { g.s.menus-- })
	n := g.s.lay.Get().ByID[id]
	if n == nil || n.Agent == nil {
		return
	}
	a, w := n.Agent, g.w()
	switch {
	case a.Draft:
		g.draftMenu(m, a)
		return
	case a.BgTask != "":
		g.bgTaskMenu(m, a)
		return
	case IsAdvisor(a):
		g.advisorMenu(m, a)
		return
	}
	sub, full, from := n.Kind == KindSub, g.full(), m.From()
	act := func(label, what string) { m.Item(nui.T(label)).OnClick(func() { g.act(what, id) }) }
	act("Open conversation", "open")
	if !sub {
		act("Fork…", "fork")
	}
	m.Separator()
	act("Rename", "rename")
	if _, ok := g.p.App.Backend().(nui.Terminals); ok && !sub {
		act("Open in terminal", "terminal")
	}
	if t, ok := subTask(w, a); ok && full {
		// a sub-agent in the background: its task stops it (bgtasks.go)
		m.Item(nui.T("Stop")).OnClick(func() { g.stopTask(a.ParentID, t.ID) })
	}
	if g.f().subCount[id] > 0 {
		m.Item(nui.T("Show sub-agents")).OnClick(func() { g.fold("a:"+id, true) })
	}
	if a.HandedTo != "" {
		m.Item(nui.HandedOffText(a.HandedToName)).OnClick(func() { g.p.Go("/session/" + a.HandedTo) })
	}
	if full && !sub {
		// the "＋ New" menu, under it
		m.Item(nui.T("Add an agent…")).OnClick(func() { nui.AddAgentUnder(g.p.App, id, from) })
	}
	if !sub && g.canAddAdvisor(a) {
		act("Add an advisor…", "addadvisor")
	}
	if !sub && g.p.App.CanMoreVersions(w, *a) {
		g.p.App.MoreVersionsMenu(m, *a)
	}
	if g.canLink(*n) {
		m.Separator()
		act("Move under…", "move-under")
		if client.CanDetach(w, id) {
			act("Detach from team", "detach")
		}
	}
	if !sub && g.canSaveTemplate(a) {
		m.Item(nui.T("Save as template…")).OnClick(func() { g.askSaveTemplate(id) })
	}
	if full && !sub {
		// The plan page's new-plan drawer, going to this agent.
		m.Item(nui.T("Add to plan…")).OnClick(func() { g.p.Go("/plan?new=1&target=" + url.QueryEscape(id)) })
		m.Item(nui.T("Automate after…")).OnClick(func() {
			nui.EditRule(g.p.App, client.AutoRule{
				Name:  nui.T("After {0} finishes", CardName(*a)),
				When:  client.AutoWhen{Kind: client.WhenDone, Place: id},
				Where: client.AutoWhere{Place: id, Dir: a.Dir},
				What:  client.AutoWhat{Do: client.DoTask},
			})
		})
	}
	if !sub {
		g.roleItems(m, a) // drafts.go: set as lead / member / reviewer
	}
	// A tree of one agent has no title to drag or right-click: its card has
	// the title's items.
	if key := g.soloTree(id); !sub && key != "" {
		m.Separator()
		g.moveItems(m, key)
		m.Separator()
	}
	act("Only this project", "only")
	if !sub {
		// The close items, as the sidebar's and the conversation's menus
		// have them: stop this turn, archive, delete… (nui/closeitems.go).
		m.Separator()
		g.p.App.CloseItems(m, nui.NodeOfAgent(w, *a))
	}
}

// addUnderButton is the ＋ at a card's bottom right, on hover: the "＋ New"
// menu, making things under this agent (newmenu.go).
func (g *gview) addUnderButton(id string, n *ui.Memo[Node]) {
	k := g.k
	label := func() string { return nui.T("Add under {0}", CardName(*n.Get().Agent)) }
	b := kit.Fill(ui.ButtonBase().Style(style.Position(style.Absolute), style.Right(times(g.handle, -.5)), style.Bottom(times(g.handle, -.5)), style.Width(g.handle), style.Height(g.handle)), k.SegOn, 14)
	b.Style(style.ZIndex(4), style.BorderWidth(g.handleRim), style.BorderColor(k.Hairline), style.TextColor(k.Text2), style.Hover(style.Background(k.Accent), style.TextColor(k.AccentInk))).
		Label(label).Children(func() { icon("plus", times(g.handle, .6)) })
	g.tip(b, label).OnClick(func() { g.openNew(newWhere{kind: "node", parent: id}, b.Bounds()) })
}

// actions is the glass capsule of hover actions over a card's top right edge.
func (g *gview) actions(c cardKey, menu func(*nui.Menu), open *ui.Signal[bool]) {
	k := g.k
	nui.Glass(ui.Row().Style(style.Position(style.Absolute), style.Right(12), style.Top(-16), style.Height(32), style.Padding(0, 2), style.Radius(nui.RBtn), style.Align(style.Center))).
		Style(style.Background(k.GlassBG.Over(k.WindowTint)), style.ZIndex(3)).Children(func() {
		btn := func(name, label string) ui.Element {
			return g.tip(ui.ButtonBase().Style(style.Width(28), style.Height(28), style.Radius(6), style.TextColor(k.Text2), style.Hover(style.Background(k.Hover), style.TextColor(k.Text))).
				Label(label), words(label)).Children(func() { nui.Icon(name, 14) })
		}
		if !c.draft {
			btn("open", nui.T("Open conversation")).OnClick(func() { g.act("open", c.id) })
		} else {
			ui.Show(g.canDraft, func() { btn("play", nui.T("Launch")).OnClick(func() { g.launchDrafts([]string{c.id}) }) })
		}
		if !c.draft && c.kind != KindSub && c.kind != KindAdvisor {
			btn("fork", nui.T("Fork…")).OnClick(func() { g.act("fork", c.id) })
		}
		nui.MenuButton(btn("more", nui.T("More")), menu, nui.MenuOpts{Placement: ui.Placement{Align: style.End}, Open: open})
	})
}
