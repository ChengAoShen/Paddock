// Package graph is the Graph view of the Team board, the native port of
// frontend/src/pages/canvas.tsx (and canvas_nodes.tsx, canvas_edges.tsx,
// canvas_layout.ts): one global agent map — each project a region, each
// task's team a tree in it — on a surface that pans and zooms.
//
// The board page builds it, below its own toolbar:
//
//	graph.View(p, agents, hidden) // agents: those the board's filters keep, followed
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
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// gview is a Graph shown: made once with its view, its methods read by the
// view's bindings and called by its handlers.
type gview struct {
	c  *ui.Context
	p  *nui.Page
	k  *nui.Tokens
	ws func() *client.Workspace
	s  *state
	// agents are those the board's filters keep, followed.
	agents func() []client.Agent
	shown  func() bool // the window shows (nui.ViewShown): moving drawings ask for frames
	outer  ui.Element  // the canvas and the docked panel
	root   ui.Element  // the canvas
	loop   *ui.FrameLoop

	factsM   *ui.Memo[*facts]
	lod      *ui.Memo[Lod]
	lodIn    *ui.Animated      // the cards' content fading in at a new level of detail, 0…1
	kq       *ui.Memo[float32] // the zoom in steps of .02, which the type sizes follow
	cull     *ui.Memo[Culled]
	hitSet   *ui.Memo[map[string]bool]
	linkOK   *ui.Memo[map[string]bool] // while a line is drawn: the agents it may end at
	docked   *ui.Memo[bool]            // the selected card's panel docks beside the canvas (panel.go)
	lifted   *ui.Memo[map[string]bool] // the subtree being dragged
	overIs   *ui.Selector[string]
	selected *ui.Selector[string]
	legend   *ui.Signal[bool] // the legend is open (legend.go)
	hidden   func() int       // the idle members left out (View)
	// The canvas's size, and with the docked panel's, in the frame that lays
	// them out (room).
	size, outerSize *ui.Signal[ui.Size]
}

// View builds the graph of the workspace's agents; agents, followed, are
// those the board's filters keep (all the workspace's when none filter; the
// ancestors of those kept show as ghosts, for context); hidden, followed,
// is how many idle members they leave out (FilterAsleep). It returns its
// root, which grows in its parent.
func View(p *nui.Page, agents func() []client.Agent, hidden func() int) ui.Element {
	g := newView(p, newState())
	g.agents, g.hidden = agents, hidden
	s := g.s
	st := pageStateOf(p.App)
	st.last = g
	ui.OnCleanup(func() {
		if st.last == g {
			st.last = nil
		}
	})
	g.memos()
	g.loop = ui.OnFrame(g.step)
	// The canvas, and beside it the selected card's docked panel (panel.go).
	return ui.Row().Ref(&g.outer).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Align(style.Stretch)).Children(func() {
		room(g.outerSize)
		ui.Box().Ref(&g.root).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Clip)).Label(nui.T("Agent graph"))
		g.input()
		g.keys()
		g.watches()
		g.root.Children(g.canvas)
		ui.Show(func() bool { return g.docked.Get() && s.selected.Get() != "" }, g.sidePanel)
	})
}

// room fills the element around it, unseen, and tells its size in the frame
// that lays it out (Element.Size tells it after that frame). The first
// frame so has the cards: where the system held back the second, the Graph
// stood empty until something moved.
func room(size *ui.Signal[ui.Size]) {
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).IgnoreInput(true).Placer(roomPlacer{size})
}

type roomPlacer struct{ size *ui.Signal[ui.Size] }

func (roomPlacer) ContentSize() (w, h float32) { return 0, 0 }
func (r roomPlacer) Place(w, h float32)        { r.size.Set(ui.Size{Width: w, Height: h}) }

func newView(p *nui.Page, s *state) *gview {
	return &gview{c: ui.Current(), p: p, k: nui.Tok(), ws: p.Workspace, s: s, shown: nui.ViewShown(), legend: ui.NewSignal(false),
		agents: func() []client.Agent { return nil }, hidden: func() int { return 0 },
		size: ui.NewSignal(ui.Size{}), outerSize: ui.NewSignal(ui.Size{})}
}

// memos are what many cards read.
func (g *gview) memos() {
	s := g.s
	g.factsM = ui.NewMemoFunc(func() *facts { return factsOf(g.w()) }, nil)
	g.lod = ui.NewMemo(func() Lod { return LodOf(s.view.Get().k) })
	g.kq = ui.NewMemo(func() float32 { return max(0.02, float32(math.Round(float64(s.view.Get().k)/0.02)*0.02)) })
	g.lodIn = ui.NewAnimated(1, ui.Animation{Duration: lodFade, Ease: ui.Linear, NonMotion: true})
	g.cull = ui.NewMemoFunc(func() Culled { return s.lay.Get().Cull(s.cullRect.Get()) }, nil)
	g.hitSet = ui.NewMemoFunc(func() map[string]bool {
		set := map[string]bool{}
		for _, h := range hits(g.w(), SearchQuery(g.p.App)) {
			set[h.id] = true
		}
		return set
	}, equalSets)
	g.linkOK = ui.NewMemoFunc(g.linkTargets, equalSets)
	g.lifted = ui.NewMemoFunc(func() map[string]bool {
		d := s.drag.Get()
		if !d.moved || d.panning {
			return nil
		}
		set := map[string]bool{}
		for _, id := range s.lay.Get().Subtree(d.id) {
			set[id] = true
		}
		return set
	}, equalSets)
	g.docked = ui.NewMemo(func() bool { return !g.p.Phone && g.outerSize.Get().Width >= dockMin })
	g.overIs, g.selected = ui.NewSelector(s.over), ui.NewSelector(s.selected)
}

func equalSets(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for id := range a {
		if a[id] != b[id] {
			return false
		}
	}
	return true
}

func (g *gview) now() time.Time { return g.c.Now() }

// motion: things may move (the desktop does not ask for less motion).
func (g *gview) motion() bool { return !ui.Untrack(g.c.Preferences).ReduceMotion }

// freshLeft is how long the graph is still opening: until then nothing
// glides.
func (g *gview) freshLeft() time.Duration {
	if g.s.opened.IsZero() {
		return freshFor
	}
	return max(0, freshFor-g.now().Sub(g.s.opened))
}

// moves says, in a Draw, whether what it paints moves by itself now, and
// then asks to paint it again, fps times a second.
func (g *gview) moves(p *ui.Painter, fps float32) bool {
	if p.ReduceMotion() {
		return false
	}
	if left := g.freshLeft(); left > 0 {
		p.RepaintAfter(left)
		return false
	}
	if g.shown() {
		p.AnimationFrameRate(fps)
	}
	return true
}

// watches keep the layout, the view and the selection after what changes.
func (g *gview) watches() {
	s := g.s
	ui.Watch(g.frameSig, g.follow)
	ui.Watch(g.lod.Get, func(_, was Lod) {
		// A new level of detail fades its cards' content in, rather than
		// swap it in one frame (the cards' boxes stay as they are).
		if s.placed.Peek() && g.freshLeft() == 0 && g.motion() {
			g.lodIn.Jump(0.25)
			g.lodIn.Set(1)
		}
	})
	// Search: show the asked-for match.
	type asked struct {
		searchVal
		placed bool
	}
	ui.Watch(func() asked { return asked{pageStateOf(g.p.App).search.Get(), s.placed.Get()} }, func(v, _ asked) {
		if hs := hits(g.w(), v.q); v.placed && len(hs) > 0 {
			g.reveal(hs[min(v.i, len(hs)-1)])
		}
	})
	// The selected agent: the session in its place after a hand-off, nobody
	// once it is gone.
	ui.Watch(func() string {
		id := s.selected.Get()
		if id == "" {
			return ""
		}
		if a := g.selectedAgent(); a != nil {
			return a.ID
		} else if id == s.newDraft { // a draft just made: the workspace brings it soon
			return id
		}
		return ""
	}, func(id, _ string) { s.selected.Set(id) })
	ui.Watch(s.selected.Get, func(id, was string) {
		if id != was {
			s.line.Set("")
			if s.peek.Peek() != id {
				s.peek.Set("")
			}
		}
	})
	type seen struct {
		id string
		w  float32
		on bool
	}
	ui.Watch(func() seen { return seen{s.selected.Get(), g.size.Get().Width, g.docked.Get()} }, func(v, _ seen) {
		if v.on {
			g.keepVisible()
		} else {
			s.panelFor = ""
		}
	})
}

// canvas is what the canvas holds: the world, moved and zoomed as one, and
// what floats over it.
func (g *gview) canvas() {
	s := g.s
	room(g.size)
	ui.Show(func() bool { return g.ws() == nil }, func() { nui.Loading() })
	ui.Show(s.placed, func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(0), style.Height(0), ui.LivePose(func() style.Transform {
			v := s.view.Get()
			return style.Transform{X: v.tx, Y: v.ty, Scale: v.k, OriginX: style.Frac(0), OriginY: style.Frac(0)}
		})).Children(g.world)
		ui.Show(func() bool { return len(s.lay.Get().Nodes) == 0 }, g.empty)
		g.corner()
		g.hoverCard()
		g.movingChip()
		if g.p.Phone {
			g.sheetView()
			return
		}
		ui.Show(func() bool { return !g.docked.Get() }, g.popCard)
	})
}

// The world's layers over the cards.
const (
	zLifted = 1 + iota
	zLink
	zTreeHead
	zRegionHead // a stuck region head floats over all
)

// world is what is laid out, in world units.
func (g *gview) world() {
	groups := func(level string, keep func(*Group) bool) *ui.Memo[[]string] {
		return ui.NewMemoFunc(func() []string {
			var keys []string
			for _, gr := range g.cull.Get().Groups {
				if gr.Level == level && keep(gr) {
					keys = append(keys, gr.Key)
				}
			}
			return keys
		}, slices.Equal)
	}
	id := func(key string) string { return key }
	regions := groups("region", func(*Group) bool { return true })
	ui.For(regions, id, func(key string) {
		size := func(i int) func() float32 { return func() float32 { return g.pos("G" + key)[i] } }
		kit.Fill(g.at("G"+key, 0, 0), g.k.Hover.Alpha(0.55), nui.RSection+8).
			Style(style.Width(size(2)), style.Height(size(3)), style.BorderWidth(1), style.BorderColor(g.k.Hairline)).IgnoreInput(true)
	})
	g.edges()
	ui.Show(func() bool { return g.lod.Get() == LodNear }, g.lineWords)
	g.cards()
	ui.Show(func() bool { return g.s.link.Get().from != "" }, g.linkLine)
	ui.For(groups("tree", func(gr *Group) bool { return !gr.Solo && g.lod.Get() != LodFar }), id, g.treeHead)
	ui.For(regions, id, g.regionHead)
	g.landing()
}

// at is a box at (dx, dy) from where id shows.
func (g *gview) at(id string, dx, dy float32) ui.Element {
	return atWorld(ui.Box(), func() (float32, float32) { r := g.pos(id); return r[0] + dx, r[1] + dy })
}

// empty says there are no agents, and what to do.
func (g *gview) empty() {
	k := g.k
	bold := style.Of(style.FontWeight(style.Bold), style.TextColor(k.Text2))
	ui.Column().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.TextColor(k.Text2)).Children(func() {
		nui.Icon("board", 28).Style(style.TextColor(k.Text3))
		ui.Show(func() bool { _, keep := keepOf(g.w(), g.agents()); return keep != 0 }, func() {
			ui.Text(nui.T("No agents match the filters.")).Style(bold)
			nui.Btn(nui.T("Clear filters"), "", nui.BtnDefault, nui.BtnMd).OnClick(func() {
				g.boardQuery(map[string]string{"project": "", "status": "", "agent": "", "device": ""})
			})
		}, func() {
			ui.Text(nui.T("No agents yet.")).Style(bold)
			NewTaskButton(g.p)
		})
	})
}

// NewTaskButton starts a task from an empty board or graph, in the board's
// project when exactly one is selected.
func NewTaskButton(p *nui.Page) {
	b := nui.Btn(nui.T("New task"), "plus", nui.BtnDefault, nui.BtnMd)
	b.OnClick(func() { p.App.OpenNew(nui.NewAt{Anchor: b.Bounds()}) })
}

// dialog opens a dialog over the window, made with a view of the graph that
// lasts as long as it does.
func (g *gview) dialog(show func(d *gview, open *ui.Signal[bool])) {
	d := *g
	d.ws, d.factsM = g.p.App.Workspace, nil
	g.p.App.OpenDialog(func(open *ui.Signal[bool]) {
		g.s.dialogs++
		ui.OnCleanup(func() { g.s.dialogs-- })
		show(&d, open)
	})
}

// regionKey is the region agent a is in.
func (g *gview) regionKey(a *client.Agent) string {
	switch CurrentPrefs(g.p.App).GroupBy {
	case ByDevice:
		if a.Device != "" {
			return "d:" + a.Device
		}
		return "d:" + g.w().Hub.Name
	case ByVendor:
		return "v:" + a.Program
	case ByStatus:
		return "s:" + rankNames[Rank(a, g.f().approvals)]
	}
	if t := findTask(g.w(), a.TaskID); t != nil {
		return "p:" + t.ProjectID
	}
	return "p:"
}

// reveal opens a search hit's region, tree and its parent's sub-agents,
// and goes there.
func (g *gview) reveal(h hitRef) {
	s, w := g.s, g.w()
	if gk := h.group; gk != "" {
		if gk[:2] == "p:" && CurrentPrefs(g.p.App).GroupBy != ByProject {
			return
		}
		region := ""
		if gk[:2] == "t:" {
			for i := range w.Agents {
				if w.Agents[i].TaskID == gk[2:] {
					region = g.regionKey(&w.Agents[i])
					break
				}
			}
		}
		s.pendingFocus = "g:" + gk
		SetPrefs(g.p.App, func(p *Prefs) {
			p.Fold["g:"+gk] = true
			if region != "" {
				p.Fold["g:"+region] = true
			}
		})
		return
	}
	a := agentByID(w, h.id)
	if a == nil {
		return
	}
	s.selected.Set(a.ID)
	if n := s.lay.Peek().ByID[a.ID]; n != nil {
		g.animateTo(g.centerOn(n.X, n.Y, n.W, n.H, max(s.view.Peek().k, 0.85)), 300*time.Millisecond)
		return
	}
	s.pendingFocus = a.ID
	// A sub-agent folded into its parent's chip is shown for now; the
	// parent's fold is the person's and stays as it is.
	if a.Role == client.RoleSubagent && a.ParentID != "" {
		s.peek.Set(a.ID)
	}
	rk := g.regionKey(a)
	SetPrefs(g.p.App, func(p *Prefs) {
		p.Fold["g:"+rk] = true
		p.Fold["g:t:"+a.TaskID] = true
	})
}
