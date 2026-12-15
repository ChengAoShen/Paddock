package graph

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func newLinkApp(t *testing.T) (*nui.App, *sample.Mock) {
	t.Helper()
	client.SetLanguage("en", true)
	nui.SetLang("en")
	m := sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)

	pageStateOf(a).prefsNow = defaultPrefs()
	pageStateOf(a).prefsVer++

	SetSearch(a, "", 0)
	SetPrefs(a, func(p *Prefs) { p.Fold["g:t:t-ci"] = true }) // the solo task's card, not its summary
	return a, m
}

// screen is where a world point shows in the window.
func screen(s *state, x, y float32) (float32, float32) {
	return s.rootB.X + s.v.tx + x*s.v.k, s.rootB.Y + s.v.ty + y*s.v.k
}

func agentOf(t *testing.T, m *sample.Mock, id string) client.Agent {
	t.Helper()
	w, _ := m.Workspace(context.Background())
	for _, a := range w.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no agent %s", id)
	return client.Agent{}
}

// A line dragged from a solo agent's handle to a worker of another team:
// the agents it may not go under dim, the one under the line lights up,
// the drop asks, and Move puts it there. Dragging a card still moves it.
func TestGraphLinkDrag(t *testing.T) {
	a, m := newLinkApp(t)
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 4, 16*time.Millisecond)
	from, to := s0.L.ByID["a-ci"], s0.L.ByID["a-backend"]
	if from == nil || to == nil {
		t.Fatalf("no a-ci or a-backend card")
	}
	// Both in view, at a size the cards show their names.
	minX, maxX := min(from.X, to.X), max(from.X+from.W, to.X+to.W)
	minY, maxY := min(from.Y, to.Y), max(from.Y+from.H, to.Y+to.H)
	k := min(float32(1), min(1200/(maxX-minX), 600/(maxY-minY)))
	s0.v = viewT{k: k, tx: s0.W/2 - (minX+maxX)/2*k, ty: (s0.H+80)/2 - (minY+maxY)/2*k}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	if LodOf(s0.v.k) == LodFar {
		t.Fatalf("zoom %v is too far for the handle", s0.v.k)
	}

	// The pointer rests on the card: its handle shows at the right edge.
	cx, cy := screen(s0, from.X+from.W/2, from.Y+from.H/2)
	tt.Move(cx, cy)
	frames(tt, 2, 16*time.Millisecond)
	hb, ok := tt.Access(nui.T("Put under another agent"))
	if !ok {
		t.Fatalf("no handle on the hovered card")
	}
	hx, hy := hb.Bounds.X+hb.Bounds.W/2, hb.Bounds.Y+hb.Bounds.H/2
	if ex, _ := screen(s0, from.X+from.W, 0); hx > ex || hx < ex-40 {
		t.Errorf("the handle is at %v, the card's right edge at %v", hx, ex)
	}
	tt.Move(hx, hy)
	tt.Frame()
	tt.Press(hx, hy)
	tt.Frame()
	tx, ty := screen(s0, to.X+to.W/2, to.Y+to.H/2)
	for i := 1; i <= 12; i++ {
		f := float32(i) / 12
		tt.Move(hx+(tx-hx)*f, hy+(ty-hy)*f)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if i == 3 {
			if s0.link.from != "a-ci" {
				t.Fatalf("no line drawn: %+v (drag %+v)", s0.link, s0.drag)
			}
			ok := (&gview{w: mustWS(t, m), s: s0}).linkTargets()
			if ok["a-ci"] || !ok["a-backend"] || !ok["a-lead"] {
				t.Errorf("targets %v", ok)
			}
		}
	}
	if s0.link.over != "a-backend" {
		t.Fatalf("the line's end is over %q, want a-backend", s0.link.over)
	}
	tt.Release(tx, ty)
	frames(tt, 3, 16*time.Millisecond)
	if s0.link.from != "" || !s0.dlg.open || s0.dlg.parent != "a-backend" {
		t.Fatalf("after the drop: link %+v dlg %+v", s0.link, s0.dlg)
	}
	if p := CurrentPrefs(a).Pos[ByProject]; len(p) > 0 {
		t.Errorf("the line moved cards: %v", p)
	}
	if err := tt.Click("Move"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 3, 16*time.Millisecond)
	if ci := agentOf(t, m, "a-ci"); ci.ParentID != "a-backend" || ci.TaskID != "t-passkey" {
		t.Fatalf("a-ci after the drop: parent %q task %q", ci.ParentID, ci.TaskID)
	}
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("the drop opened %q", p)
	}

	// A drag on the card itself still moves it.
	frames(tt, 3, 16*time.Millisecond)
	n := s0.L.ByID["a-frontend"]
	x, y := screen(s0, n.X+n.W/3, n.Y+n.H/2)
	tt.Press(x, y)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.Move(x+float32(i)*6, y+float32(i)*3)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Release(x+60, y+30)
	frames(tt, 3, 16*time.Millisecond)
	if off := CurrentPrefs(a).Pos[ByProject]["a-frontend"]; off.X <= 0 || off.Y <= 0 {
		t.Errorf("card drag after a link: offset %+v", off)
	}
	if s0.dlg.open {
		t.Error("a card drag asked to move an agent")
	}
}

// Without a drag: the card's menu has Move under…, a picker of where it may
// go; then Detach from team takes it out again.
func TestGraphLinkMenu(t *testing.T) {
	a, m := newLinkApp(t)
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	frames(tt, 4, 16*time.Millisecond)
	n := s0.L.ByID["a-ci"]
	s0.v = viewT{k: 1, tx: s0.W/2 - (n.X + n.W/2), ty: s0.H/2 - (n.Y + n.H/2)}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	x, y := screen(s0, n.X+n.W/3, n.Y+n.H/2)
	tt.RightClickAt(x, y)
	tt.Frame()
	if err := tt.ChooseMenuItem("Move under…"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 2, 16*time.Millisecond)
	if !s0.dlg.open || !s0.dlg.pick {
		t.Fatalf("no picker: %+v", s0.dlg)
	}
	opts := map[string]bool{}
	for _, o := range (&gview{w: mustWS(t, m), s: s0}).targetOptions("a-ci") {
		opts[o.Value] = true
	}
	if opts["a-ci"] || !opts["a-backend"] || opts["a-explore"] {
		t.Fatalf("options %v", opts)
	}
	if !tt.HasText("Move here") {
		t.Fatalf("no Move here in %q", tt.Texts())
	}
	// Choose in the dropdown.
	if err := tt.Click("Choose an agent"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	label := nui.RoleName(agentOf(t, m, "a-backend")) + " · Codex"
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if s0.dlg.parent != "a-backend" {
		t.Fatalf("chose %q", s0.dlg.parent)
	}
	if err := tt.Click("Move here"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	if ci := agentOf(t, m, "a-ci"); ci.ParentID != "a-backend" {
		t.Fatalf("a-ci after Move here: parent %q", ci.ParentID)
	}

	// Out again, from its menu where it is now.
	frames(tt, 2, 16*time.Millisecond)
	n = s0.L.ByID["a-ci"]
	s0.v = viewT{k: 1, tx: s0.W/2 - (n.X + n.W/2), ty: s0.H/2 - (n.Y + n.H/2)}
	frames(tt, 3, 16*time.Millisecond)
	x, y = screen(s0, n.X+n.W/3, n.Y+n.H/2)
	tt.RightClickAt(x, y)
	tt.Frame()
	if err := tt.ChooseMenuItem("Detach from team"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 3, 16*time.Millisecond)
	if ci := agentOf(t, m, "a-ci"); ci.ParentID != "" || ci.TaskID == "t-passkey" {
		t.Fatalf("a-ci after detach: parent %q task %q", ci.ParentID, ci.TaskID)
	}
}

func mustWS(t *testing.T, m *sample.Mock) *client.Workspace {
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return w
}
