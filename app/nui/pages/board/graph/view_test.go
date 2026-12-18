package graph

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func testBoard(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	w := p.Workspace()
	nui.Panel(c).Grow(1).Children(func() {
		var agents []client.Agent
		if w != nil {
			agents = w.Agents
			if f := p.Query("agent"); f != "" {
				agents = nil
				for _, a := range w.Agents {
					if a.Program == f {
						agents = append(agents, a)
					}
				}
			}
		}
		View(c, p, agents, nil)
		nui.Glass(c, ui.Row(c).Absolute().Left(12).Right(12).Top(12).Height(48).Padding(0, 8).Gap(8).Radius(nui.RBtn+8).AlignItems(ui.Center)).
			Background(k.GlassBG.Over(k.WindowTint)).Children(func() {
			ui.Text(c, "toolbar (the board's)").TextColor(k.Text3)
			ui.Box(c).Grow(1)
		})
	})
}

func newApp(t *testing.T, agents string) *nui.App {
	t.Helper()
	if agents != "" {
		t.Setenv("PADDOCK_MOCK_AGENTS", agents)
	}
	client.SetLanguage("en", true)
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)

	pageStateOf(a).prefsNow = defaultPrefs()
	pageStateOf(a).prefsVer++

	SetSearch(a, "", 0)
	return a
}

// frames runs frames while time passes, as a window would.
func frames(tt *ui.Tester, n int, step time.Duration) {
	for i := 0; i < n; i++ {
		tt.Advance(step)
		tt.Frame()
	}
}

func TestGraphShowsTheTeams(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3, 16*time.Millisecond)
	for _, s := range []string{"Paddock", "Coordinator", "Fit"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if !tt.HasText("1 finished") { // the sample lead's sub-agent that is over (graphkids.go)
		t.Errorf("no singular chip in %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "1 sub-agents") {
			t.Errorf("plural for one: %q", s)
		}
	}
}

// Opening the graph places the cards at once: nothing glides.
func TestGraphOpensStill(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	for i := 0; i < 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if s0 == nil {
			continue
		}
		for id, tw := range s0.tw {
			if !tw.t0.IsZero() {
				t.Fatalf("frame %d: %s glides on opening", i, id)
			}
		}
		if len(s0.fade) > 0 {
			t.Fatalf("frame %d: cards fade in on opening", i)
		}
	}
	if s0 == nil || !s0.placed {
		t.Fatal("never placed")
	}
}

// Panning never loses the work: a drag far off keeps a card in view.
func TestGraphPanKeepsWorkInView(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 3, 16*time.Millisecond)
	for i := 0; i < 40; i++ {
		tt.Scroll(800, 500, 0, 400) // the touchpad: content goes up
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	for i := 0; i < 40; i++ {
		tt.Scroll(800, 500, 600, 0)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !visibleCard(s0, false) {
		t.Fatalf("the view lost the work: %+v", s0.v)
	}
	// Zooming far in at a corner too.
	for i := 0; i < 30; i++ {
		tt.Pinch(300, 860, 1.3)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !visibleCard(s0, false) {
		t.Fatalf("the zoom lost the work: %+v", s0.v)
	}
}

func visibleCard(s *state, phone bool) bool {
	v := s.v
	for _, n := range s.L.Nodes {
		cx, cy := v.tx+(n.X+n.W/2)*v.k, v.ty+(n.Y+n.H/2)*v.k
		if cx > 24 && cx < s.W-24 && cy > s.top(phone)+24 && cy < s.H-24 {
			return true
		}
	}
	return false
}

// Zooming across a level of detail shows one version of a card's words.
func TestGraphOneLevelAtATime(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3, 16*time.Millisecond)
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
	for i := 0; i < 12; i++ {
		tt.Pinch(800, 500, 1.15)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if n := count(); n > base {
			t.Fatalf("step %d: %d Coordinator labels", i, n)
		}
	}
}

// A layout change after opening glides.
func TestGraphChangesGlide(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 3, 16*time.Millisecond)
	tt.Advance(2 * time.Second)
	tt.Frame()
	SetPrefs(a, func(p *Prefs) { p.Spacing = "spacious" })
	tt.Frame()
	gliding := 0
	for _, tw := range s0.tw {
		if !tw.t0.IsZero() {
			gliding++
		}
	}
	if gliding == 0 {
		t.Error("nothing glides after a change")
	}
}

// TestShots renders the graph to PNGs, to compare with the web's:
// NUI_SHOTS=<dir> go test ./nui/pages/board/graph -run TestShots.
func TestShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, agents string
		dark         bool
		zoom         float32 // pinch steps of ×1.25 (<0 out)
		w, h         int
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
			var s0 *state
			pageStateOf(a).grab = func(s *state) { s0 = s }
			defer func() { pageStateOf(a).grab = nil }()
			if tc.setup != nil {
				tc.setup(a)
			}
			w, h := tc.w, tc.h
			if w == 0 {
				w, h = 1440, 900
			}
			tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			frames(tt, 4, 16*time.Millisecond)
			tt.Advance(2 * time.Second)
			tt.Frame()
			step := float32(1.25)
			n := int(tc.zoom)
			if n < 0 {
				step, n = 0.8, -n
			}
			for i := 0; i < n; i++ {
				tt.Pinch(float32(w)/2+60, float32(h)/2, step)
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			if tc.focus > 0 && s0 != nil {
				for _, n := range s0.L.Nodes {
					if n.Kind == KindLead {
						s0.v = viewT{k: tc.focus, tx: s0.W/2 - (n.X+n.W/2)*tc.focus, ty: (s0.H+80)/2 - (n.Y+n.H/2)*tc.focus}
						s0.userView = true
						break
					}
				}
			}
			frames(tt, 40, 20*time.Millisecond)
			nuitest.SavePNG(t, filepath.Join(dir, "graph-"+tc.name+".png"), tt.Image())
		})
	}
}

// Panning 150 agents: a frame's cost (the view builds the cards in view
// and a margin, not all of them).
func TestGraphPanCost150(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}
	a := newApp(t, "150")
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 4, 16*time.Millisecond)
	for _, k := range []float32{0.28, 0.6, 1} {
		s0.v.k = k
		frames(tt, 3, 16*time.Millisecond)
		start := time.Now()
		const n = 60
		for i := 0; i < n; i++ {
			dx := float32(8)
			if i%30 >= 15 {
				dx = -8
			}
			tt.Scroll(800, 500, dx, 3)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		per := time.Since(start) / n
		t.Logf("zoom %.2f: %v a frame, %d of %d cards built", k, per, len(s0.L.Cull(s0.cullRect).Nodes), len(s0.L.Nodes))
	}
}

// A moment over a card shows its hover card; a right click its menu; a
// click selects it and shows its side panel, never over it; ⌘-click opens
// it beside; a click on the background lets go; a double click opens its
// conversation.
func TestGraphCardInput(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 3, 16*time.Millisecond)
	s0.v = viewT{k: 1}
	var lead *Node
	for _, n := range s0.L.Nodes {
		if n.Kind == KindLead {
			lead = n
			break
		}
	}
	// Centre the lead.
	s0.v = viewT{k: 1, tx: s0.W/2 - (lead.X + lead.W/2), ty: s0.H/2 - (lead.Y + lead.H/2)}
	s0.userView = true
	frames(tt, 2, 16*time.Millisecond)
	r, ok := tt.Find("Coordinator")
	if !ok {
		t.Fatalf("no lead card: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	// The pointer rests on the card.
	tt.Move(x, y)
	frames(tt, 40, 20*time.Millisecond)
	if !tt.HasText("Model") {
		t.Errorf("no hover card: %q", tt.Texts())
	}
	if err := tt.RightClick("Coordinator"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := strings.Join(tt.Menu(), "|")
	for _, want := range []string{"Open conversation", "Rename", "Only this project"} {
		if !strings.Contains(menu, want) {
			t.Errorf("menu %q has no %q", menu, want)
		}
	}
	tt.Press(5, 5)
	tt.Release(5, 5)
	frames(tt, 2, 16*time.Millisecond)
	// A click selects: the side panel, beside the card, not over it.
	tt.ClickAt(x, y)
	frames(tt, 30, 20*time.Millisecond)
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("a click opened %q", p)
	}
	if s0.selected != lead.ID || !tt.HasText("Its place stays: name, role, team, queue and goal.") {
		t.Fatalf("no panel after a click (selected %q): %q", s0.selected, tt.Texts())
	}
	panel, ok := tt.Find("Agent details")
	card, _ := tt.Find("Coordinator")
	if !ok || card.X+card.W > panel.X {
		t.Errorf("the panel %+v covers the card %+v", panel, card)
	}
	// Docked: beside the canvas, over none of it.
	if rb := s0.rootB; panel.X < rb.X+rb.W {
		t.Errorf("the panel %+v is over the canvas %+v", panel, rb)
	}
	// ⌘-click opens beside (the columns' hook).
	var beside string
	nui.OpenBeside = func(_ *nui.App, id string) { beside = id }
	defer func() { nui.OpenBeside = nil }()
	x, y = card.X+card.W/2, card.Y+card.H/2
	tt.ClickAtWith(ui.Cmd, x, y)
	frames(tt, 5, 20*time.Millisecond)
	if beside != lead.ID {
		t.Errorf("⌘-click opened %q beside, want %s", beside, lead.ID)
	}
	// A click on the background lets go.
	rb := s0.rootB
	tt.ClickAt(rb.X+20, rb.Y+rb.H-20)
	frames(tt, 5, 20*time.Millisecond)
	if s0.selected != "" || tt.HasText("Its place stays: name, role, team, queue and goal.") {
		t.Errorf("still selected %q after a click on the background", s0.selected)
	}
	// A double click opens the conversation.
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	frames(tt, 5, 20*time.Millisecond)
	if p := a.Router.Path(); p != "/session/"+lead.ID {
		t.Errorf("path %q after a double click on the lead, want /session/%s", p, lead.ID)
	}
}

// Dragging a card moves it (and its subtree) and keeps the offset; it
// opens nothing.
func TestGraphDragCard(t *testing.T) {
	a := newApp(t, "")
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 3, 16*time.Millisecond)
	r, ok := tt.Find("Coordinator")
	if !ok {
		t.Fatal("no lead")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.Move(x+float32(i)*6, y+float32(i)*3)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Release(x+60, y+30)
	frames(tt, 30, 20*time.Millisecond)
	pos := CurrentPrefs(a).Pos[ByProject]
	var lead string
	for _, n := range s0.L.Nodes {
		if n.Kind == KindLead {
			lead = n.ID
			break
		}
	}
	if off := pos[lead]; off.X < 50 || off.Y < 20 {
		t.Errorf("offset %+v after the drag, want about 60/k, 30/k", off)
	}
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("a drag opened %q", p)
	}
}

// At fit, in the board panel's size with the approvals docked (about
// 840 × 700), every card of the first view is built and inside it: all
// the sample's, or the team kept open (homeView).
func TestGraphFitBuildsEverything(t *testing.T) {
	for _, animate := range []bool{false, true} {
		t.Run(fmt.Sprint("animate=", animate), func(t *testing.T) {
			client.SetLanguage("en", true)
			nui.SetLang("en")
			mock := sample.New(animate)
			b := nui.NewSourceBackend(mock, nui.Platform{Sample: true, ShellVersion: "test"})
			defer b.Close()
			a := nui.New(b, nui.Options{Start: "/board", Sync: true})
			defer a.Close()

			pageStateOf(a).prefsNow = defaultPrefs()
			pageStateOf(a).prefsVer++

			var s0 *state
			pageStateOf(a).grab = func(s *state) { s0 = s }
			defer func() { pageStateOf(a).grab = nil }()
			tt := ui.NewTester(a.View, 930, 780)
			for i := 0; i < 60; i++ {
				if animate {
					time.Sleep(50 * time.Millisecond) // the sample changes as time goes
				}
				tt.Advance(50 * time.Millisecond)
				tt.Frame()
			}
			t.Logf("view %vx%v k %.2f", s0.W, s0.H, s0.v.k)
			// The page's own fit stops at the floor (the board is larger
			// than the view there): what it does not show is near enough to
			// be built, and the content's top left corner is in view.
			if s0.v.k < fitFloor-0.001 {
				t.Errorf("k %.2f at fit, under the floor %v", s0.v.k, fitFloor)
			}
			B := s0.L.Bounds
			if x, y := s0.v.tx+B.X*s0.v.k, s0.v.ty+B.Y*s0.v.k; x < 0 || y < 0 || x > s0.W/2 || y > 120 {
				t.Errorf("the board's top left at %v,%v at fit", x, y)
			}
			for _, n := range s0.L.Nodes {
				if !inHome(s0.L, n) {
					continue
				}
				if !s0.built[n.ID] {
					t.Errorf("%s (%s) not built at fit", n.ID, n.Kind)
				}
			}
			// Freeze the mock's ticker before clicking "Fit": manual Fit
			// leaves auto-fit, so a new loop round added mid-animation on a
			// slow runner would sit outside the fit computed before it existed.
			_ = mock.Close()
			tt.Frame()
			// "Fit" shows everything, under the floor.
			if err := tt.Click("Fit"); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 12; i++ {
				tt.Advance(50 * time.Millisecond)
				tt.Frame()
			}
			if s0.v.k >= fitFloor {
				t.Errorf("k %.2f after Fit: the sample fits this view only under the floor", s0.v.k)
			}
			for _, n := range s0.L.Nodes {
				v := s0.v
				x0, y0 := v.tx+n.X*v.k, v.ty+n.Y*v.k
				if x0 < -1 || y0 < -1 || x0+n.W*v.k > s0.W+1 || y0+n.H*v.k > s0.H+1 {
					t.Errorf("%s outside the view at fit: %v,%v in %vx%v", n.ID, x0, y0, s0.W, s0.H)
				}
			}
		})
	}
}

// When the view's size changes (a window resized, the approvals docking),
// the layout and the fit follow it.
func TestGraphFollowsSize(t *testing.T) {
	a := newApp(t, "")
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 4, 16*time.Millisecond)
	tt.Advance(2 * time.Second)
	tt.Frame()
	tt.SetSize(930, 780)
	frames(tt, 3, 16*time.Millisecond)
	if s0.W > 860 {
		t.Fatalf("width %v after the resize", s0.W)
	}
	if want := s0.autoFitFor(); s0.v != want {
		t.Errorf("view %+v after the resize, want the fit %+v", s0.v, want)
	}
	for _, n := range s0.L.Nodes {
		if !inHome(s0.L, n) {
			continue
		}
		if !s0.built[n.ID] {
			t.Errorf("%s not built after the resize", n.ID)
		}
	}
}

// Selecting a card docks its panel and narrows the canvas: the zoom stays
// (the page's fit does not shrink the board for the panel), and the view
// pans only when the card would be under the panel.
func TestGraphSelectKeepsZoom(t *testing.T) {
	a := newApp(t, "")
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 30, 50*time.Millisecond)
	k0, w0 := s0.v.k, s0.W
	if k0 < fitFloor-0.001 {
		t.Fatalf("k %.2f at fit, under the floor", k0)
	}
	for _, name := range []string{"Coordinator", "Backend"} {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no %s card: %q", name, tt.Texts())
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		frames(tt, 30, 50*time.Millisecond)
		if s0.selected == "" {
			t.Fatalf("%s: nothing selected", name)
		}
		if s0.W >= w0 {
			t.Fatalf("%s: canvas %v wide with the panel, %v without", name, s0.W, w0)
		}
		if s0.v.k != k0 {
			t.Errorf("%s: selecting zoomed %.3f → %.3f", name, k0, s0.v.k)
		}
		if r, ok := tt.Find(name); !ok || r.X+r.W > s0.rootB.X+s0.rootB.W+1 {
			t.Errorf("%s: card %+v not in the canvas %+v", name, r, s0.rootB)
		}
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 20, 50*time.Millisecond)
	if s0.v.k != k0 {
		t.Errorf("letting go zoomed %.3f → %.3f", k0, s0.v.k)
	}
}

// autoFitFor is the page's own fit of the state's layout (tests).
func (s *state) autoFitFor() viewT {
	g := &gview{s: s, p: &nui.Page{}}
	return g.autoFit()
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
	s.W, s.H = 800, 600
	s.L = &Layout{Bounds: Rect{X: 10, Y: 20, W: 3000, H: 2000}}
	v := s.autoFitFor()
	if v.k != fitFloor {
		t.Errorf("k %v for a large board, want the floor %v", v.k, fitFloor)
	}
	if x, y := v.tx+10*v.k, v.ty+20*v.k; x != 40 || y != s.top(false) {
		t.Errorf("a large board starts at %v,%v, want its top left at 40,%v", x, y, s.top(false))
	}
	s.L.Bounds = Rect{W: 400, H: 200}
	v = s.autoFitFor()
	if v.k != 1 {
		t.Errorf("k %v for a small board, want 1", v.k)
	}
	if x := v.tx + 400*v.k/2; x != 400 {
		t.Errorf("a small board centred at %v, want 400", x)
	}
	// The docked panel narrowing the canvas changes no fit.
	s.L.Bounds = Rect{W: 1400, H: 500}
	s.W, s.outerW = 800, 800
	before := s.autoFitFor()
	s.W = 800 - panelW - 12
	if after := s.autoFitFor(); after != before {
		t.Errorf("fit %+v with the panel docked, %+v without", after, before)
	}
}

// A view state brought back from another process (mygo dev restores a
// view's state across restarts) starts afresh: fit, not the old view.
func TestGraphRestoredStateStartsAfresh(t *testing.T) {
	a := newApp(t, "")
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 4, 16*time.Millisecond)
	fit := s0.v
	s0.epoch, s0.userView, s0.v = 1, true, viewT{tx: 900, ty: -400, k: 2}
	frames(tt, 4, 16*time.Millisecond)
	if s0.userView || s0.v != fit {
		t.Errorf("restored state kept: %+v, want the fit %+v", s0.v, fit)
	}
}

// inHome: the node is in what the first view frames.
func inHome(L *Layout, n *Node) bool {
	h := L.Home
	return n.X >= h.X-1 && n.Y >= h.Y-1 && n.X+n.W <= h.X+h.W+1 && n.Y+n.H <= h.Y+h.H+1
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
	s.L, s.W, s.H, s.outerW = L, 730, 620, 730
	g := &gview{s: &s, p: &nui.Page{}}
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
	s.L = Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 1600, 1000), nil)
	s.W, s.H, s.outerW = 1600, 1000, 1600
	if got, want := g.autoFit(), g.fitView(s.L.Bounds, 1, fitFloor); got != want {
		t.Errorf("wide: %+v, want everything %+v", got, want)
	}
	// a phone: the width, from the top, as before
	s.L, s.W, s.H, s.outerW = L, 730, 620, 730
	g.p.Phone = true
	if got, want := g.autoFit(), g.fitIn(L.Bounds, 1, fitFloor, 730); got != want {
		t.Errorf("phone: %+v, want %+v", got, want)
	}
}
