// Package graph is the Graph view of the Team board, the native port of
// frontend/src/pages/canvas.tsx (and canvas_nodes.tsx, canvas_edges.tsx,
// canvas_layout.ts): one global agent map — each project a region, each
// task's team a tree in it — on a surface that pans and zooms.
//
// The board page builds it, below its own toolbar:
//
//	graph.View(c, p, agents) // agents: those the board's filters keep
//
// View fills the room its parent gives it (it grows), and keeps the top 80
// DIPs (64 on a phone) for the board's toolbar floating over it: the
// first view fits the work below it, and the view only moves while a
// card's centre stays below it. The rest of the workspace (tasks,
// messages, approvals, machines) comes from p.Workspace().
//
// The board's toolbar drives it through the package's state:
// CurrentPrefs / SetPrefs (group, sort, direction, spacing, folding),
// Tidy, QuickFold, and SetSearch for the search field.
//
// Pan with a drag on the background, the wheel or the touchpad; zoom with
// a pinch, Ctrl/Cmd + wheel, Cmd +/−/0/1 or the corner control. Cards show
// more as the view zooms in (far, mid, normal, near). A click selects an
// agent and shows its side panel (panel.go), a double click opens its
// session, ⌘-click opens it beside, a drag moves it (and its
// subtree), a right click opens its menu, and a line dragged from its
// handle to another card puts the agent under that one (link.go). Layout
// changes animate, but not the first placement.
package graph

import (
	"github.com/egoist/mygo/ui"
	"math"
	"net/url"
	"paddock/app/client"
	"paddock/app/nui"
	"time"
)

// View builds the graph of the workspace's agents; agents are those the
// board's filters keep (all the workspace's when none filter; the
// ancestors of those kept show as ghosts, for context). It returns its
// root, which grows in its parent.
func View(c *ui.Context, p *nui.Page, agents []client.Agent) ui.Element {
	// The canvas, and beside it the selected card's docked panel (panel.go).
	outer := ui.Row(c).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch)
	outer.Children(func() { canvas(c, p, agents, outer.LayoutBounds().W, false) })
	return outer
}

// Compact is the graph for the overview's widget: the same layout and
// cards, fitted to the box it is given, read-only. It has a view of its
// own (the board's zoom, selection and card positions are left as they
// are), writes no prefs, takes no keys and no wheel (the overview
// scrolls); a click on a card opens it (nui.OpenAgent, ⌘-click beside).
func Compact(c *ui.Context, p *nui.Page, agents []client.Agent) ui.Element {
	outer := ui.Row(c).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch)
	outer.Children(func() { canvas(c, p, agents, outer.LayoutBounds().W, true) })
	return outer
}

func canvas(c *ui.Context, p *nui.Page, agents []client.Agent, outerW float32, compact bool) {
	k := nui.Tok(c)
	w := p.Workspace()
	root := ui.Box(c).Grow(1).MinHeight(0).MinWidth(0).Clip().Label(nui.T("Agent graph"))
	key := "graph"
	if compact {
		key = "graph-compact"
	}
	s := ui.Local(root, key, newState)
	page := pageStateOf(p.App)
	if s.epoch != epoch || (s.owner != nil && s.owner != page) {
		// A state this process didn't make (mygo dev brings a view's state
		// back across restarts): start afresh, as on opening.
		*s = newState()
	}
	s.owner, s.compact = page, compact
	if w == nil {
		root.Children(func() { nui.Loading(c) })
		return
	}
	if !compact {
		if pageStateOf(p.App).grab != nil {
			pageStateOf(p.App).grab(s)
		}
		pageStateOf(p.App).last, pageStateOf(p.App).menuAt = s, s
		if id := pageStateOf(p.App).selectNext; id != "" {
			// a draft the "＋ New" menu made while the Graph was not drawn
			pageStateOf(p.App).selectNext = ""
			s.selected, s.ed, s.newDraft = id, draftEd{}, id
			s.lastInput, s.editAt = c.Now(), c.Now()
		}
	}
	now := c.Now()
	// Opening counts from the first frame the person can see with the
	// graph in place (a window opened in the background shows later):
	// until then and for a moment after, nothing glides.
	fresh := s.opened.IsZero() || now.Sub(s.opened) < freshFor
	if !s.opened.IsZero() && fresh {
		c.After(freshFor - now.Sub(s.opened))
	}
	motion := !c.Preferences().ReduceMotion
	if outerW > 0 {
		s.outerW = outerW
	}
	g := &gview{c: c, p: p, k: k, w: w, s: s, now: now, fresh: fresh, motion: motion, root: root,
		docked: !compact && !p.Phone && s.outerW >= dockMin}
	g.canFull = w.Hub.Perm == "" || w.Hub.Perm == "full" // input's keys read it before build
	if p.Phone && s.selected != "" && s.sheet == "" && s.panelFor != "" {
		s.sheet = s.selected // the area narrowed under the panel: the sheet instead
	}

	// The viewport's size, from the last frame (none yet: measure first).
	b := root.LayoutBounds()
	if b.W > 0 && (b.W != s.W || b.H != s.H) {
		s.W, s.H = b.W, b.H
		s.cullOK = false
		// Until the person moves the view, it fits the work at any size
		// (the docked panel's coming or going changes no fit: autoFit).
		if s.placed && !s.userView && s.L != nil {
			s.anim = nil
			s.v = g.autoFit()
		}
	}
	if s.W == 0 || c.WindowHidden() {
		// No size yet, or a window out of sight (one opened in the
		// background builds once, then draws no frames): build again as
		// soon as frames run, rather than wait for the person's input.
		c.Invalidate()
		c.After(100 * time.Millisecond)
	}
	// A frame that changes the view's size (the window resized, the
	// approvals docking beside it) reads the size of the frame before:
	// once painted at its new size, build again, so that the layout, the
	// fit and the culling follow it rather than wait for the next input.
	app := p.App
	root.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W > 0 && (r.W != s.W || r.H != s.H) {
			go app.Update(func() {})
		}
	})
	g.layout(agents)
	if compact {
		g.compactInput()
	} else {
		g.input()
	}
	g.timers()
	g.build()
	if s.opened.IsZero() && s.placed && !c.WindowHidden() {
		s.opened = now
		c.After(freshFor)
	}
	if g.docked {
		g.sidePanel()
	} else {
		s.panelFor = ""
	}
}

func (g *gview) build() {
	s, c, k := g.s, g.c, g.k
	L := s.L
	g.lod = LodOf(s.v.k)
	// A new level of detail fades its cards' content in, rather than swap
	// it in one frame (the cards' boxes stay as they are).
	if g.lod != s.lod {
		if s.lodSet && !g.fresh && g.motion {
			s.lodAt = g.now
		}
		s.lod, s.lodSet = g.lod, true
	}
	g.lodIn = 1
	if d := g.now.Sub(s.lodAt); d < lodFade {
		g.lodIn = 0.25 + 0.75*float32(d)/float32(lodFade)
		c.AnimationFrame()
	}
	g.kq = float32(math.Round(float64(s.v.k)/0.02) * 0.02)
	if g.kq <= 0 {
		g.kq = 0.02
	}
	g.machines = machinesOf(g.w)
	_, g.hist = Folded(g.w.Agents)
	g.canFull = g.w.Hub.Perm == "" || g.w.Hub.Perm == "full"
	g.subCount = map[string]int{}
	for _, a := range g.w.Agents {
		if a.Role == client.RoleSubagent && a.ParentID != "" {
			g.subCount[a.ParentID]++
		}
	}
	g.lastMsg = map[string]client.TeamMessage{}
	for _, m := range g.w.Messages {
		if x, ok := g.lastMsg[m.To]; !ok || x.Time.Before(m.Time) {
			g.lastMsg[m.To] = m
		}
	}
	for _, m := range g.w.Messages {
		g.lastMsg[m.From] = m // its own words win
	}
	if s.placed && s.anim == nil {
		g.apply()
	}
	g.linkOK = g.linkTargets()
	s.menuSeen, s.menuLive = s.menuLive, false
	cu := g.cull()
	s.built = map[string]bool{}
	s.heads = map[string]ui.Rect{}
	s.rootB = g.root.Bounds()
	s.popB = ui.Rect{}
	var dragIDs map[string]bool
	if s.drag.moved && !s.drag.panning {
		dragIDs = map[string]bool{}
		for _, id := range L.Subtree(s.drag.id) {
			dragIDs[id] = true
		}
	}
	g.root.Children(func() {
		if !s.placed {
			return
		}
		// Regions under everything.
		for _, gr := range cu.Groups {
			if gr.Level != "region" {
				continue
			}
			r := g.pos("G"+gr.Key, [4]float32{gr.X, gr.Y, gr.W, gr.H})
			g.place(ui.Box(c.Key("rg:"+gr.Key)), r[0], r[1], r[2], r[3]).Radius(nui.RSection+8).Border(1, k.Hairline).
				Background(k.Hover.Alpha(0.55)).IgnoreInput(true)
		}
		// Connectors.
		g.edges(cu)
		// Words on the lines: the near level only.
		if g.lod == LodNear {
			g.lineWords(cu)
		}
		// Cards; the dragged subtree on top.
		var lifted []*Node
		for _, n := range cu.Nodes {
			if dragIDs[n.ID] {
				lifted = append(lifted, n)
				continue
			}
			g.node(n, false)
		}
		for _, n := range lifted {
			g.node(n, true)
		}
		if s.link.from != "" {
			g.linkLine()
		}
		// Heads over the cards (a stuck region head floats over them).
		for _, gr := range cu.Groups {
			if gr.Level == "tree" && g.lod != LodFar {
				g.treeHead(gr)
			}
		}
		// The compact copy shows no region heads: the widget around it
		// names the project above it, not over its cards.
		for _, gr := range cu.Groups {
			if gr.Level == "region" && !s.compact {
				g.regionHead(gr)
			}
		}
		if len(L.Nodes) == 0 {
			g.empty()
		}
		if s.compact {
			g.compactCatcher()
			return
		}
		g.corner()
		g.newMenuView()
		s.fp.Dialog(c, g.p, g.w)
		g.hoverCard()
		switch {
		case g.p.Phone:
			g.sheetView()
		case !g.docked:
			g.popCard()
		}
		g.attachDialog()
		g.askDialog()
		g.roleDialog()
		g.sleepDialog()
		g.saveTemplateView()
	})
}

// empty says there are no agents, and what to do.
func (g *gview) empty() {
	c, k := g.c, g.k
	filtered := g.s.sig.keep != 0
	ui.Column(c).Absolute().Fill().Center().Gap(12).TextColor(k.Text2).Children(func() {
		nui.Icon(c, "board", 28).TextColor(k.Text3)
		if filtered {
			ui.Text(c, nui.T("No agents match the filters.")).Bold().TextColor(k.Text2)
			if nui.Btn(c, nui.T("Clear filters"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				g.boardQuery(map[string]string{"project": "", "status": "", "agent": "", "device": ""})
			}
		} else {
			ui.Text(c, nui.T("No agents yet.")).Bold().TextColor(k.Text2)
			NewTaskButton(c, g.p)
		}
	})
}

// NewTaskButton opens the task form from an empty board or graph.
func NewTaskButton(c *ui.Context, p *nui.Page) {
	if nui.Btn(c, nui.T("New task"), "plus", nui.BtnDefault, nui.BtnMd).Clicked() {
		goToNewTask(p)
	}
}

// goToNewTask opens the task form with the board's project when exactly one is selected.
func goToNewTask(p *nui.Page) {
	to := "/new"
	if projects := nui.BoardFiltersOf(p).Project; len(projects) == 1 {
		to += "?project=" + url.QueryEscape(projects[0])
	}
	p.Go(to)
}
