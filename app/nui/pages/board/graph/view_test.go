package graph

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A stand-in for the board page (another package's), for these tests: the
// graph in a panel under a glass toolbar, as the board shows it.
func init() {
	nui.Register(nui.PageDef{Head: "board", Title: "Team board", OwnStage: true, View: testBoard})
}

func testBoard(p *nui.Page) {
	k := nui.Tok()
	nui.Panel().Style(style.Grow(1)).Children(func() {
		View(p, func() []client.Agent {
			var agents []client.Agent
			if w := p.Workspace(); w != nil {
				for _, a := range w.Agents {
					if f := p.Query("agent"); f == "" || a.Program == f {
						agents = append(agents, a)
					}
				}
			}
			return agents
		}, func() int { return 0 })
		nui.Glass(ui.Row().Style(style.Position(style.Absolute), style.Left(12), style.Right(12), style.Top(12), style.Height(48), style.Padding(0, 8), style.Gap(8), style.Radius(nui.RBtn+8), style.Align(style.Center))).
			Style(style.Background(k.GlassBG.Over(k.WindowTint))).Children(func() {
			ui.Text("toolbar (the board's)").Style(style.TextColor(k.Text3))
		})
	})
}

func newApp(t *testing.T, agents string) *nui.App {
	t.Helper()
	if agents != "" {
		t.Setenv("PADDOCK_MOCK_AGENTS", agents)
	}
	a, _ := nuitest.App(t, sample.New(false), "en", "/board")
	return a
}

func TestGraphShowsTheTeams(t *testing.T) {
	tt, _ := open(t, newApp(t, ""), 1440, 900)
	// the sample lead's sub-agent that is over (graphkids.go) is one: no plural
	nuitest.Want(t, tt, "Paddock", "Coordinator", "Fit", "1 finished")
	nuitest.Gone(t, tt, "1 sub-agents")
}

// Opening the graph places the cards at once: nothing glides or fades in.
func TestGraphOpensStill(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	defer tt.Close()
	for i := range 6 {
		tt.Advance(16 * time.Millisecond)
		g := pageStateOf(a).last
		if g.loop.Running() && i > 0 || len(g.s.fade) > 0 {
			t.Fatalf("frame %d: something moves on opening", i)
		}
	}
	if g := pageStateOf(a).last; !g.s.placed.Peek() {
		t.Fatal("never placed")
	}
}

// Panning never loses the work: a drag far off keeps a card in view.
func TestGraphPanKeepsWorkInView(t *testing.T) {
	tt, g := open(t, newApp(t, ""), 1440, 900)
	at := ui.Point{X: 800, Y: 500}
	for range 40 {
		tt.Scroll(at, 0, 400) // the touchpad: content goes up
	}
	for range 40 {
		tt.Scroll(at, 600, 0)
	}
	if v := g.s.view.Peek(); !g.s.sees(v, false) {
		t.Fatalf("the view lost the work: %+v", v)
	}
	// Zooming far in at a corner too.
	for range 30 {
		tt.Pinch(ui.Point{X: 300, Y: 860}, 1.3)
	}
	if v := g.s.view.Peek(); !g.s.sees(v, false) {
		t.Fatalf("the zoom lost the work: %+v", v)
	}
}

// Zooming across a level of detail shows one version of a card's words.
func TestGraphOneLevelAtATime(t *testing.T) {
	tt, _ := open(t, newApp(t, ""), 1440, 900)
	count := func() int {
		n := 0
		for _, s := range tt.Texts() {
			if s == "Coordinator" {
				n++
			}
		}
		return n
	}
	base := count() // the graph's card and the sidebar's row
	for i := range 12 {
		tt.Pinch(ui.Point{X: 800, Y: 500}, 1.15)
		if n := count(); n > base {
			t.Fatalf("step %d: %d Coordinator labels", i, n)
		}
	}
}

// A layout change after opening glides, then rests.
func TestGraphChangesGlide(t *testing.T) {
	a := newApp(t, "")
	tt, g := open(t, a, 1440, 900)
	tt.Advance(2 * time.Second)
	SetPrefs(a, func(p *Prefs) { p.Spacing = "spacious" })
	frames(tt, 2, 16*time.Millisecond)
	if !g.loop.Running() {
		t.Error("nothing glides after a change")
	}
	frames(tt, 40, 20*time.Millisecond)
	if g.loop.Running() {
		t.Error("it glides for ever")
	}
}

// TestShots renders the graph to PNGs, to compare with the last version's:
// NUI_SHOTS=<dir> go test ./nui/pages/board/graph -run TestShots.
func TestShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, agents string
		dark         bool
		zoom         int // pinch steps of ×1.25 (<0 out)
		setup        func(*nui.App)
		focus        float32 // centre the lead at this zoom
	}{
		{name: "fit-light"},
		{name: "fit-dark", dark: true},
		{name: "100-light", focus: 1},
		{name: "near-light", focus: 1.8},
		{name: "near-dark", focus: 1.8, dark: true},
		{name: "mid-light", focus: 0.5},
		{name: "far-light", zoom: -4},
		{name: "many-fit", agents: "150"},
		{name: "many-mid", agents: "150", zoom: 3},
		{name: "open-all", setup: func(a *nui.App) { QuickFold(a, "open") }},
		{name: "by-computer", setup: func(a *nui.App) { SetPrefs(a, func(p *Prefs) { p.GroupBy = ByDevice }) }},
		{name: "top-down", setup: func(a *nui.App) { SetPrefs(a, func(p *Prefs) { p.Dir = "tb" }) }},
		{name: "search", setup: func(a *nui.App) { SetSearch(a, "Backend", 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(t, tc.agents)
			if tc.setup != nil {
				tc.setup(a)
			}
			tt, g := open(t, a, 1440, 900, ui.TesterOptions{Dark: tc.dark})
			tt.Advance(2 * time.Second)
			step := float32(1.25)
			if tc.zoom < 0 {
				step = 0.8
			}
			for range max(tc.zoom, -tc.zoom) {
				tt.Pinch(ui.Point{X: 780, Y: 450}, step)
			}
			for _, n := range g.s.lay.Peek().Nodes {
				if n.Kind == KindLead && tc.focus > 0 {
					g.look(tt, viewT{k: tc.focus, tx: g.s.W/2 - (n.X+n.W/2)*tc.focus, ty: (g.s.H+80)/2 - (n.Y+n.H/2)*tc.focus})
					break
				}
			}
			frames(tt, 40, 20*time.Millisecond)
			nuitest.Shot(t, tt, dir, "graph-"+tc.name)
		})
	}
}

// 60 agents: an agent's new state touches its own card alone, and a
// refresh that changes nothing touches none; panning makes nothing but the
// cards that come near.
func TestGraphRedrawsOnlyWhatChanged(t *testing.T) {
	t.Setenv("PADDOCK_MOCK_AGENTS", "60")
	m := sample.New(false)
	a, _ := nuitest.App(t, m, "en", "/board")
	SetPrefs(a, func(p *Prefs) { p.Base = "open" })
	tt, g := open(t, a, 1440, 900)
	g.fitAll()
	tt.Advance(2 * time.Second)
	cards := len(g.s.rows)
	if cards < 60 {
		t.Fatalf("%d cards made", cards)
	}
	was := map[string]uint64{}
	for id, el := range g.s.rows {
		was[id] = el.ID()
	}
	same := func(what string, made int) {
		t.Helper()
		for id, el := range g.s.rows {
			if was[id] != el.ID() {
				t.Errorf("%s: card %s was made anew", what, id)
			}
		}
		if made > 40 {
			t.Errorf("%s: %d nodes made", what, made)
		}
	}
	before := tt.Stats()
	a.Refresh()
	frames(tt, 4, 16*time.Millisecond)
	now := tt.Stats()
	if n := now.Made - before.Made; n != 0 {
		t.Errorf("a refresh that changes nothing made %d nodes", n)
	}
	same("a refresh", now.Made-before.Made)

	id := ""
	for _, n := range g.s.lay.Peek().Nodes {
		if n.Kind == KindWorker && n.Agent.Status == client.StatusRunning {
			id = n.ID
		}
	}
	if id == "" {
		t.Fatal("no worker runs")
	}
	before = tt.Stats()
	if err := m.Control(t.Context(), id, "stop"); err != nil {
		t.Fatal(err)
	}
	settle(tt, func() bool { return g.findAgent(id).Status != client.StatusRunning })
	frames(tt, 4, 16*time.Millisecond)
	same("a new state", tt.Stats().Made-before.Made)

	before = tt.Stats()
	for range 10 {
		tt.Scroll(ui.Point{X: 800, Y: 500}, 3, 2)
	}
	same("a pan", tt.Stats().Made-before.Made)
}

// A refresh of the workspace leaves the person's view, selection, open
// menu, typed line and drag as they are.
func TestGraphRefreshKeepsWhatThePersonDoes(t *testing.T) {
	a, m, tt, g := newAdvisorApp(t)
	n := 0
	refresh := func() {
		t.Helper()
		n++
		w := g.w()
		m.SetReport("a-pv-agy", "done", strings.Repeat("again ", n), nil)
		settle(tt, func() bool { return g.w() != w })
		frames(tt, 3, 16*time.Millisecond)
	}
	clickCard(t, tt, g, "a-frontend")
	frames(tt, 30, 20*time.Millisecond)
	if err := tt.Click("Send it a line"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Use the shared ")
	v := g.s.view.Peek()
	refresh()
	if got := g.s.view.Peek(); got != v {
		t.Errorf("the view went from %+v to %+v", v, got)
	}
	tt.Type("styles") // the field still has the keyboard
	if got := g.s.line.Peek(); g.s.selected.Peek() != "a-frontend" || got != "Use the shared styles" {
		t.Errorf("selected %q, line %q", g.s.selected.Peek(), got)
	}

	c := g.s.lay.Peek().ByID["a-frontend"]
	at := screen(g, c.X+c.W/3, c.Y+c.H/2)
	tt.RightClickAt(at)
	tt.Frame()
	items := strings.Join(menu(tt), "|")
	refresh()
	if got := strings.Join(menu(tt), "|"); items == "" || got != items {
		t.Errorf("the open menu went from %q to %q", items, got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	tt.Press(at, 0)
	tt.MoveTo(ui.Point{X: at.X + 30, Y: at.Y + 10})
	refresh()
	tt.MoveTo(ui.Point{X: at.X + 60, Y: at.Y + 20})
	tt.Release(ui.Point{X: at.X + 60, Y: at.Y + 20})
	if off := CurrentPrefs(a).Pos[ByProject]["a-frontend"]; off.X != 60 || off.Y != 20 {
		t.Errorf("the drag ended at %+v, want 60,20", off)
	}
}

// A moment over a card shows its hover card; a right click its menu; a
// click selects it and shows its side panel, never over it; ⌘-click opens
// it beside; a click on the background lets go; a double click opens its
// conversation.
func TestGraphCardInput(t *testing.T) {
	a := newApp(t, "")
	tt, g := open(t, a, 1440, 900)
	var lead *Node
	for _, n := range g.s.lay.Peek().Nodes {
		if n.Kind == KindLead {
			lead = n
			break
		}
	}
	centre(t, tt, g, lead.ID, 1)
	card := func() ui.Rect { return g.s.rows[lead.ID].Bounds() }
	// The pointer rests on the card.
	tt.MoveTo(mid(card()))
	frames(tt, 40, 20*time.Millisecond)
	nuitest.Want(t, tt, "Model")
	tt.RightClickAt(mid(card()))
	tt.Frame()
	items := strings.Join(menu(tt), "|")
	for _, want := range []string{"Open conversation", "Rename", "Only this project"} {
		if !strings.Contains(items, want) {
			t.Errorf("menu %q has no %q", items, want)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	// A click selects: the side panel, beside the card, not over it.
	const docked = "Its place stays: name, role, team, queue and goal."
	tt.ClickAt(mid(card()))
	frames(tt, 30, 20*time.Millisecond)
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("a click opened %q", p)
	}
	if g.s.selected.Peek() != lead.ID || !tt.HasText(docked) {
		t.Fatalf("no panel after a click (selected %q): %q", g.s.selected.Peek(), tt.Texts())
	}
	panel, ok := tt.Find("Agent details")
	if c := card(); !ok || c.X+c.W > panel.X {
		t.Errorf("the panel %+v covers the card %+v", panel, c)
	}
	// Docked: beside the canvas, over none of it.
	rb := g.root.Bounds()
	if panel.X < rb.X+rb.W {
		t.Errorf("the panel %+v is over the canvas %+v", panel, rb)
	}
	// ⌘-click opens beside (the columns' hook).
	var beside string
	was := nui.OpenBeside
	nui.OpenBeside = func(_ *nui.App, id string) { beside = id }
	defer func() { nui.OpenBeside = was }()
	tt.HoldModifiers(ui.Cmd)
	tt.ClickAt(mid(card()))
	tt.HoldModifiers(0)
	if beside != lead.ID {
		t.Errorf("⌘-click opened %q beside, want %s", beside, lead.ID)
	}
	// A click on the background lets go.
	tt.ClickAt(ui.Point{X: rb.X + 20, Y: rb.Y + rb.H - 20})
	frames(tt, 5, 20*time.Millisecond)
	if g.s.selected.Peek() != "" || tt.HasText(docked) {
		t.Errorf("still selected %q after a click on the background", g.s.selected.Peek())
	}
	// A double click opens the conversation.
	tt.ClickCount(mid(card()), 1)
	tt.ClickCount(mid(card()), 2)
	if p := a.Router.Path(); p != "/session/"+lead.ID {
		t.Errorf("path %q after a double click on the lead, want /session/%s", p, lead.ID)
	}
}

// Dragging a card moves it (and its subtree) and keeps the offset; it
// opens and selects nothing.
func TestGraphDragCard(t *testing.T) {
	a := newApp(t, "")
	tt, g := open(t, a, 1440, 900)
	var lead string
	for _, n := range g.s.lay.Peek().Nodes {
		if n.Kind == KindLead {
			lead = n.ID
			break
		}
	}
	at := mid(g.s.rows[lead].Bounds())
	tt.Press(at, 0)
	for i := 1; i <= 10; i++ {
		tt.MoveTo(ui.Point{X: at.X + float32(i)*6, Y: at.Y + float32(i)*3})
	}
	tt.Release(ui.Point{X: at.X + 60, Y: at.Y + 30})
	frames(tt, 30, 20*time.Millisecond)
	if off := CurrentPrefs(a).Pos[ByProject][lead]; off.X < 50 || off.Y < 20 {
		t.Errorf("offset %+v after the drag, want about 60/k, 30/k", off)
	}
	if p := a.Router.Path(); p != "/board" || g.s.selected.Peek() != "" {
		t.Errorf("a drag opened %q, selected %q", p, g.s.selected.Peek())
	}
}

// At fit, in the board panel's size with the approvals docked (about
// 840 × 700), every card of the first view is made and inside it: all
// the sample's, or the team kept open (homeView).
func TestGraphFitBuildsEverything(t *testing.T) {
	for name, animate := range map[string]bool{"still": false, "live": true} {
		t.Run(name, func(t *testing.T) {
			m := sample.New(animate)
			a, _ := nuitest.App(t, m, "en", "/board")
			tt, g := open(t, a, 930, 780)
			for range 60 {
				if animate {
					time.Sleep(50 * time.Millisecond) // the sample changes as time goes
				}
				tt.Advance(50 * time.Millisecond)
			}
			// The page's own fit stops at the floor (the board is larger
			// than the view there): what it does not show is near enough to
			// be made, and the content's top left corner is in view.
			L, v := g.s.lay.Peek(), g.s.view.Peek()
			if v.k < fitFloor-0.001 {
				t.Errorf("k %.2f at fit, under the floor %v", v.k, fitFloor)
			}
			if x, y := v.tx+L.Bounds.X*v.k, v.ty+L.Bounds.Y*v.k; x < 0 || y < 0 || x > g.s.W/2 || y > 120 {
				t.Errorf("the board's top left at %v,%v at fit", x, y)
			}
			g.wantHome(t)
			// Freeze the mock's ticker before clicking "Fit": manual Fit
			// leaves auto-fit, so a new loop round added mid-animation on a
			// slow runner would sit outside the fit computed before it existed.
			_ = m.Close()
			tt.Frame()
			// "Fit" shows everything, under the floor.
			nuitest.Click(t, tt, "Fit")
			frames(tt, 12, 50*time.Millisecond)
			v = g.s.view.Peek()
			if v.k >= fitFloor {
				t.Errorf("k %.2f after Fit: the sample fits this view only under the floor", v.k)
			}
			for _, n := range g.s.lay.Peek().Nodes {
				if x, y := v.tx+n.X*v.k, v.ty+n.Y*v.k; x < -1 || y < -1 || x+n.W*v.k > g.s.W+1 || y+n.H*v.k > g.s.H+1 {
					t.Errorf("%s outside the view at fit: %v,%v in %vx%v", n.ID, x, y, g.s.W, g.s.H)
				}
			}
		})
	}
}

// wantHome fails t for each card of the first view not made.
func (g *gview) wantHome(t *testing.T) {
	t.Helper()
	L := g.s.lay.Peek()
	for _, n := range L.Nodes {
		if h := L.Home; n.X >= h.X-1 && n.Y >= h.Y-1 && n.X+n.W <= h.X+h.W+1 && n.Y+n.H <= h.Y+h.H+1 && !g.s.rows[n.ID].Valid() {
			t.Errorf("%s (%s) not made", n.ID, n.Kind)
		}
	}
}

// When the view's size changes (a window resized, the approvals docking),
// the layout and the fit follow it.
func TestGraphFollowsSize(t *testing.T) {
	tt, g := open(t, newApp(t, ""), 1440, 900)
	tt.Advance(2 * time.Second)
	tt.Resize(930, 780)
	frames(tt, 3, 16*time.Millisecond)
	if g.s.W > 860 {
		t.Fatalf("width %v after the resize", g.s.W)
	}
	if v, want := g.s.view.Peek(), g.autoFit(); v != want {
		t.Errorf("view %+v after the resize, want the fit %+v", v, want)
	}
	g.wantHome(t)
}

// Selecting a card docks its panel and narrows the canvas: the zoom stays
// (the page's fit does not shrink the board for the panel), and the view
// pans only when the card would be under the panel.
func TestGraphSelectKeepsZoom(t *testing.T) {
	tt, g := open(t, newApp(t, ""), 1440, 900)
	frames(tt, 30, 50*time.Millisecond)
	k0, w0 := g.s.view.Peek().k, g.s.W
	if k0 < fitFloor-0.001 {
		t.Fatalf("k %.2f at fit, under the floor", k0)
	}
	for _, id := range []string{"a-lead", "a-backend"} {
		tt.ClickAt(mid(g.s.rows[id].Bounds()))
		frames(tt, 30, 50*time.Millisecond)
		if g.s.selected.Peek() != id {
			t.Fatalf("%s: selected %q", id, g.s.selected.Peek())
		}
		if g.s.W >= w0 {
			t.Fatalf("%s: canvas %v wide with the panel, %v without", id, g.s.W, w0)
		}
		if k := g.s.view.Peek().k; k != k0 {
			t.Errorf("%s: selecting zoomed %.3f → %.3f", id, k0, k)
		}
		if r, rb := g.s.rows[id].Bounds(), g.root.Bounds(); r.X+r.W > rb.X+rb.W+1 {
			t.Errorf("%s: card %+v not in the canvas %+v", id, r, rb)
		}
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 20, 50*time.Millisecond)
	if k := g.s.view.Peek().k; k != k0 || g.s.selected.Peek() != "" {
		t.Errorf("letting go zoomed %.3f → %.3f (selected %q)", k0, k, g.s.selected.Peek())
	}
}

// The levels of detail: the card's three lines from 55 %, its name alone
// under it, a mark under 25 %.
func TestLodThresholds(t *testing.T) {
	for _, c := range []struct {
		k    float32
		want Lod
	}{{0.1, LodFar}, {0.249, LodFar}, {0.25, LodMid}, {0.5, LodMid}, {0.549, LodMid}, {0.55, LodNormal},
		{fitFloor, LodNormal}, {0.7, LodNormal}, {1.5, LodNormal}, {1.51, LodNear}} {
		if got := LodOf(c.k); got != c.want {
			t.Errorf("LodOf(%v) = %v, want %v", c.k, got, c.want)
		}
	}
	if LodOf(fitFloor) != LodNormal {
		t.Errorf("the fit's floor %v shows no activity line", fitFloor)
	}
}

// The page's fit: never under the floor, from the top left when the board
// is larger than the view there, centred when it fits.
func TestAutoFitFloor(t *testing.T) {
	s := newState()
	g := &gview{s: s, p: &nui.Page{}}
	s.W, s.H = 800, 600
	s.lay.Set(&Layout{Bounds: Rect{X: 10, Y: 20, W: 3000, H: 2000}})
	v := g.autoFit()
	if v.k != fitFloor {
		t.Errorf("k %v for a large board, want the floor %v", v.k, fitFloor)
	}
	if x, y := v.tx+10*v.k, v.ty+20*v.k; x != 40 || y != s.top(false) {
		t.Errorf("a large board starts at %v,%v, want its top left at 40,%v", x, y, s.top(false))
	}
	s.lay.Set(&Layout{Bounds: Rect{W: 400, H: 200}})
	v = g.autoFit()
	if v.k != 1 {
		t.Errorf("k %v for a small board, want 1", v.k)
	}
	if x := v.tx + 400*v.k/2; x != 400 {
		t.Errorf("a small board centred at %v, want 400", x)
	}
	// The docked panel narrowing the canvas changes no fit.
	s.lay.Set(&Layout{Bounds: Rect{W: 1400, H: 500}})
	s.W, s.outerW = 800, 800
	before := g.autoFit()
	s.W = 800 - panelW - 12
	if after := g.autoFit(); after != before {
		t.Errorf("fit %+v with the panel docked, %+v without", after, before)
	}
}

// The page's own fit (autoFit) and the kept-open team: everything while
// it shows at fitFloor or more; else the kept team, never below the
// floor; a person's "Fit" (fitAll's view) still takes in all of it, and
// a phone fits its width as before.
func TestAutoFitFramesKeptTeam(t *testing.T) {
	w := mockWorkspace(t, "")
	L := Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 730, 620), nil)
	if L.Kept == "" {
		t.Fatal("no team kept open at 730 × 620")
	}
	s := newState()
	s.lay.Set(L)
	s.W, s.H, s.outerW = 730, 620, 730
	g := &gview{s: s, p: &nui.Page{}}
	all := g.fitView(L.Bounds, 1, minK)
	if all.k >= fitFloor {
		t.Fatalf("all of it fits at %.2f: nothing to frame", all.k)
	}
	v := g.autoFit()
	if v.k < fitFloor {
		t.Errorf("auto fit at %.2f, below the floor %.2f", v.k, fitFloor)
	}
	h := L.Home
	if x0, x1 := v.tx+h.X*v.k, v.tx+(h.X+h.W)*v.k; x0 < 0 || x1 > s.W {
		t.Errorf("kept team %.0f…%.0f on screen, outside 0…%v", x0, x1, s.W)
	}
	if y0 := v.ty + h.Y*v.k; y0 < s.top(false)-1 {
		t.Errorf("kept team's top %.0f under the toolbar", y0)
	}
	// a view the work fits in: everything, as before
	wide := Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 1600, 1000), nil)
	s.lay.Set(wide)
	s.W, s.H, s.outerW = 1600, 1000, 1600
	if got, want := g.autoFit(), g.fitView(wide.Bounds, 1, fitFloor); got != want {
		t.Errorf("wide: %+v, want everything %+v", got, want)
	}
	// a phone: the width, from the top, as before
	s.lay.Set(L)
	s.W, s.H, s.outerW = 730, 620, 730
	g.p.Phone = true
	if got, want := g.autoFit(), g.fitIn(L.Bounds, 1, fitFloor, 730); got != want {
		t.Errorf("phone: %+v, want %+v", got, want)
	}
}
