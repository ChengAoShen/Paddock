package graph

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// open shows the board (testBoard) of a in a window, settled, and gives its
// graph.
func open(t *testing.T, a *nui.App, w, h float32, o ...ui.TesterOptions) (*ui.Tester, *gview) {
	t.Helper()
	tt := nuitest.Window(t, a.View, w, h, o...)
	g := pageStateOf(a).last
	if g == nil {
		t.Fatalf("no graph: %q", tt.Texts())
	}
	return tt, g
}

// newLinkApp is the sample's board, the solo task's card open, not its
// summary.
func newLinkApp(t *testing.T) (*nui.App, *sample.Mock) {
	t.Helper()
	m := sample.New(false)
	m.SetTurnTime(5 * time.Millisecond)
	a, _ := nuitest.App(t, m, "en", "/board")
	SetPrefs(a, func(p *Prefs) { p.Fold["g:t:t-ci"] = true })
	return a, m
}

func newAdvisorApp(t *testing.T) (*nui.App, *sample.Mock, *ui.Tester, *gview) {
	t.Helper()
	m := sample.New(false)
	m.SetTurnTime(5 * time.Millisecond)
	a, _ := nuitest.App(t, m, "en", "/board")
	SetPrefs(a, func(p *Prefs) { p.Fold["g:t:t-retry"] = true })
	tt, g := open(t, a, 1440, 900)
	return a, m, tt, g
}

// frames runs frames while time passes, as a window would.
func frames(tt *ui.Tester, n int, step time.Duration) {
	for range n {
		tt.Advance(step)
	}
}

// settle runs frames until the workspace brings a change made on the mock
// (it comes on its own goroutine: slow when the whole suite runs).
func settle(tt *ui.Tester, done func() bool) {
	for i := 0; i < 300 && !done(); i++ {
		tt.Advance(16 * time.Millisecond)
		time.Sleep(2 * time.Millisecond)
	}
}

// look puts the view at v, as the person would.
func (g *gview) look(tt *ui.Tester, v viewT) {
	g.moveTo(v)
	frames(tt, 3, 16*time.Millisecond)
}

// centre shows card id in the middle at zoom k.
func centre(t *testing.T, tt *ui.Tester, g *gview, id string, k float32) *Node {
	t.Helper()
	n := g.s.lay.Peek().ByID[id]
	if n == nil {
		t.Fatalf("no card %s", id)
	}
	g.look(tt, viewT{k: k, tx: g.s.W/2 - (n.X+n.W/2)*k, ty: g.s.H/2 - (n.Y+n.H/2)*k})
	return n
}

// screen is where a world point shows in the window.
func screen(g *gview, x, y float32) ui.Point {
	b, v := g.root.Bounds(), g.s.view.Peek()
	return ui.Point{X: b.X + v.tx + x*v.k, Y: b.Y + v.ty + y*v.k}
}

func mid(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

// clickCard centres the view on a card at full size and clicks it.
func clickCard(t *testing.T, tt *ui.Tester, g *gview, id string) {
	t.Helper()
	n := centre(t, tt, g, id, 1)
	tt.ClickAt(screen(g, n.X+n.W/3, n.Y+n.H/2))
	frames(tt, 3, 16*time.Millisecond)
}

// rightClickCard centres the view on a card at full size and opens its menu.
func rightClickCard(t *testing.T, tt *ui.Tester, g *gview, id string) {
	t.Helper()
	n := centre(t, tt, g, id, 1)
	tt.RightClickAt(screen(g, n.X+n.W/3, n.Y+n.H/2))
	tt.Frame()
}

// menu are the items of the menu open, in order.
func menu(tt *ui.Tester) []string {
	var out []string
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleMenuItem || a.Role == ui.RoleMenuItemCheckBox {
			out = append(out, a.Name)
		}
	}
	return out
}

// choose clicks an item of the menu open.
func choose(t *testing.T, tt *ui.Tester, item string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if (a.Role == ui.RoleMenuItem || a.Role == ui.RoleMenuItemCheckBox) && a.Name == item {
			tt.ClickAt(mid(a.Bounds))
			frames(tt, 4, 16*time.Millisecond)
			return
		}
	}
	t.Fatalf("no %q in the menu %q", item, menu(tt))
}

func agentOf(t *testing.T, m *sample.Mock, id string) client.Agent {
	t.Helper()
	if a := agentByID(mustWS(t, m), id); a != nil {
		return *a
	}
	t.Fatalf("no agent %s", id)
	return client.Agent{}
}

func mustWS(t *testing.T, m *sample.Mock) *client.Workspace {
	t.Helper()
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func drafts(t *testing.T, m *sample.Mock) []client.Draft {
	t.Helper()
	return mustWS(t, m).Drafts
}
