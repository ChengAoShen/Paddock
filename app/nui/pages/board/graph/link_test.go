package graph

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A line dragged from a solo agent's handle to a worker of another team:
// the agents it may not go under dim, the one under the line lights up,
// the drop asks, and Move puts it there. Dragging a card still moves it.
func TestGraphLinkDrag(t *testing.T) {
	a, m := newLinkApp(t)
	tt, g := open(t, a, 1440, 900)
	L := g.s.lay.Peek()
	from, to := L.ByID["a-ci"], L.ByID["a-backend"]
	if from == nil || to == nil {
		t.Fatalf("no a-ci or a-backend card")
	}
	// Both in view, at a size the cards show their names.
	minX, maxX := min(from.X, to.X), max(from.X+from.W, to.X+to.W)
	minY, maxY := min(from.Y, to.Y), max(from.Y+from.H, to.Y+to.H)
	k := min(float32(1), min(1100/(maxX-minX), 600/(maxY-minY)))
	g.look(tt, viewT{k: k, tx: g.s.W/2 - (minX+maxX)/2*k, ty: (g.s.H+80)/2 - (minY+maxY)/2*k})
	if LodOf(k) == LodFar {
		t.Fatalf("zoom %v is too far for the handle", k)
	}

	// The pointer rests on the card: its handle shows at the right edge.
	tt.MoveTo(screen(g, from.X+from.W/2, from.Y+from.H/2))
	tt.Frame()
	hb, ok := tt.AccessNamed(nui.T("Put under another agent"))
	if !ok {
		t.Fatalf("no handle on the hovered card")
	}
	h := mid(hb.Bounds)
	if e := screen(g, from.X+from.W, 0); h.X > e.X || h.X < e.X-40 {
		t.Errorf("the handle is at %v, the card's right edge at %v", h.X, e.X)
	}
	tt.MoveTo(h)
	tt.Press(h, 0)
	end := screen(g, to.X+to.W/2, to.Y+to.H/2)
	for i := 1; i <= 12; i++ {
		f := float32(i) / 12
		tt.MoveTo(ui.Point{X: h.X + (end.X-h.X)*f, Y: h.Y + (end.Y-h.Y)*f})
		if i == 3 {
			if l := g.s.link.Peek(); l.from != "a-ci" {
				t.Fatalf("no line drawn: %+v (drag %+v)", l, g.s.drag.Peek())
			}
			if ok := g.linkTargets(); ok["a-ci"] || !ok["a-backend"] || !ok["a-lead"] {
				t.Errorf("targets %v", ok)
			}
		}
	}
	if l := g.s.link.Peek(); l.over != "a-backend" {
		t.Fatalf("the line's end is over %q, want a-backend", l.over)
	}
	tt.Release(end)
	nuitest.Settle(tt)
	if g.s.link.Peek().from != "" || g.s.dialogs != 1 {
		t.Fatalf("after the drop: link %+v, %d dialogs", g.s.link.Peek(), g.s.dialogs)
	}
	if p := CurrentPrefs(a).Pos[ByProject]; len(p) > 0 {
		t.Errorf("the line moved cards: %v", p)
	}
	nuitest.Click(t, tt, "Move")
	if ci := agentOf(t, m, "a-ci"); ci.ParentID != "a-backend" || ci.TaskID != "t-passkey" {
		t.Fatalf("a-ci after the drop: parent %q task %q", ci.ParentID, ci.TaskID)
	}
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("the drop opened %q", p)
	}

	// A drag on the card itself still moves it.
	n := centre(t, tt, g, "a-frontend", k)
	at := screen(g, n.X+n.W/3, n.Y+n.H/2)
	tt.Drag(at, ui.Point{X: at.X + 60, Y: at.Y + 30})
	if off := CurrentPrefs(a).Pos[ByProject]["a-frontend"]; off.X <= 0 || off.Y <= 0 {
		t.Errorf("card drag after a link: offset %+v", off)
	}
	if g.s.dialogs != 0 {
		t.Error("a card drag asked to move an agent")
	}
}

// Without a drag: the card's menu has Move under…, a picker of where it may
// go; then Detach from team takes it out again.
func TestGraphLinkMenu(t *testing.T) {
	a, m := newLinkApp(t)
	tt, g := open(t, a, 1440, 900)
	rightClickCard(t, tt, g, "a-ci")
	choose(t, tt, "Move under…")
	opts := map[string]bool{}
	for _, o := range g.targetOptions("a-ci") {
		opts[o.Value] = true
	}
	if opts["a-ci"] || !opts["a-backend"] || opts["a-explore"] {
		t.Fatalf("options %v", opts)
	}
	nuitest.Want(t, tt, "Move here")
	// Choose in the dropdown.
	nuitest.Click(t, tt, "Choose an agent", nui.RoleName(agentOf(t, m, "a-backend"))+" · Codex", "Move here")
	if ci := agentOf(t, m, "a-ci"); ci.ParentID != "a-backend" {
		t.Fatalf("a-ci after Move here: parent %q", ci.ParentID)
	}

	// Out again, from its menu where it is now.
	rightClickCard(t, tt, g, "a-ci")
	choose(t, tt, "Detach from team")
	if ci := agentOf(t, m, "a-ci"); ci.ParentID != "" || ci.TaskID == "t-passkey" {
		t.Fatalf("a-ci after detach: parent %q task %q", ci.ParentID, ci.TaskID)
	}
}
