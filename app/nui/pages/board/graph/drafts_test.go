package graph

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// emptySpot is a world point inside rect r that no card covers.
func emptySpot(g *gview, r Rect) (float32, float32, bool) {
	for y := r.Y + r.H - 20; y > r.Y+20; y -= 24 {
		for x := r.X + r.W - 20; x > r.X+20; x -= 24 {
			free := true
			for _, n := range g.s.lay.Peek().Nodes {
				if x >= n.X-8 && x <= n.X+n.W+8 && y >= n.Y-8 && y <= n.Y+n.H+8 {
					free = false
					break
				}
			}
			if free {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

// A right click on a team's empty room adds a draft under its lead: a
// dashed "Draft" card the side panel edits (its edits saved after a
// moment), whose tree's head offers Launch; launching makes it an agent
// of the team. Nothing reorders while the editor is open.
func TestGraphAddDraftAndLaunch(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	var tree *Group
	for _, gr := range g.s.lay.Peek().Groups {
		if gr.Level == "tree" && gr.TaskID == "t-retry" && !gr.Collapsed {
			tree = gr
		}
	}
	if tree == nil {
		t.Fatal("no open tree t-retry")
	}
	g.look(tt, viewT{k: 1, tx: g.s.W/2 - (tree.X + tree.W/2), ty: g.s.H/2 - (tree.Y + tree.H/2)})
	wx, wy, ok := emptySpot(g, Rect{tree.X, tree.Y + 40, tree.W, tree.H - 40})
	if !ok {
		t.Fatalf("no empty room in the tree %+v", tree)
	}
	at := screen(g, wx, wy)
	tt.RightClickAt(at)
	nuitest.Settle(tt)
	// the "＋ New" menu, where it was clicked (newmenu.go)
	if r, ok := tt.Find("Blank Agent"); !ok || !g.newMenuOpen() || r.X < at.X-340 || r.X > at.X+340 {
		t.Fatalf("no New menu at the right click %v: %+v", at, r)
	}
	nuitest.Click(t, tt, "Blank Agent")
	frames(tt, 6, 16*time.Millisecond)
	w, _ := m.Workspace(t.Context())
	if len(w.Drafts) != 1 || w.Drafts[0].Parent != "a-retry" || w.Drafts[0].Team != "t-retry" {
		t.Fatalf("drafts %+v", w.Drafts)
	}
	id := w.Drafts[0].ID
	n := g.s.lay.Peek().ByID[id]
	if n == nil || n.Agent == nil || !n.Agent.Draft || n.Agent.TaskID != "t-retry" {
		t.Fatalf("no draft card: %+v", n)
	}
	if g.s.selected.Peek() != id {
		t.Fatalf("the new draft is not selected (%q)", g.s.selected.Peek())
	}
	for _, s := range []string{"Duty", "What it may do", "First task (optional)", "Launch"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the editor: %q", s, tt.Texts())
		}
	}
	// The editor holds the reorder.
	g.reorderIn(time.Millisecond)
	frames(tt, 2, 16*time.Millisecond)
	if g.s.reorderDue.IsZero() {
		t.Fatal("the graph reordered under the draft's editor")
	}
	// An edit is saved once it rests.
	g.s.form.Edit(func(d *client.Draft) { d.Name, d.Duty = "Docs", "Keeps the README true" })
	tt.Advance(nui.FormDelay + 50*time.Millisecond)
	frames(tt, 3, 16*time.Millisecond)
	w, _ = m.Workspace(t.Context())
	if w.Drafts[0].Name != "Docs" || w.Drafts[0].Duty != "Keeps the README true" {
		t.Fatalf("not saved: %+v", w.Drafts[0])
	}

	// Its menu launches it.
	rightClickCard(t, tt, g, id)
	items := menu(tt)
	for _, s := range []string{"Launch", "Set as lead", "Set as member", "Set as reviewer", "Add an advisor…", "Delete draft"} {
		found := false
		for _, x := range items {
			found = found || x == s
		}
		if !found {
			t.Fatalf("no %q in the draft's menu %q", s, items)
		}
	}
	choose(t, tt, "Launch")
	w, _ = m.Workspace(t.Context())
	if len(w.Drafts) != 0 {
		t.Fatalf("drafts left %+v", w.Drafts)
	}
	var got *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == "a-"+id {
			got = &w.Agents[i]
		}
	}
	if got == nil || got.ParentID != "a-retry" || got.TaskID != "t-retry" || got.Name != "Docs" {
		t.Fatalf("launched %+v", got)
	}
}

// A right click on the empty background outside every region starts a
// new tree of drafts; its head has Launch; a running agent's menu has the
// role items, and a phone gets no background menu.
func TestGraphDraftTreeHead(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	// This change comes from the source, so the graph must receive it
	// through the backend's change subscription.
	draft, err := m.PutDraft(t.Context(), client.Draft{Name: "Planner", Program: "claude", Dir: "/tmp/newproj"})
	if err != nil {
		t.Fatal(err)
	}
	var tree *Group
	settle(tt, func() bool { tree = g.s.lay.Peek().GroupByKey["t:draft:"+draft.ID]; return tree != nil })
	if tree == nil {
		t.Fatal("no tree for the drafts")
	}
	g.look(tt, viewT{k: 1, tx: g.s.W/2 - (tree.X + tree.W/2), ty: g.s.H/2 - (tree.Y + tree.H/2)})
	nuitest.Want(t, tt, "Launch", "Planner", "Draft")
	nuitest.Click(t, tt, "Launch")
	frames(tt, 6, 16*time.Millisecond)
	w, _ := m.Workspace(t.Context())
	if len(w.Drafts) != 0 {
		t.Fatalf("drafts left %+v", w.Drafts)
	}

	rightClickCard(t, tt, g, "a-retry")
	items := menu(tt)
	has := map[string]bool{}
	for _, x := range items {
		has[x] = true
	}
	if !has["Set as lead"] || !has["Set as member"] {
		t.Fatalf("role items missing from %q", items)
	}
}

// Choosing a folder for the selected draft moves its card to that
// project's region: the card stays where it is on screen and the zoom
// stays, in the page's own view and in the person's.
func TestGraphFolderChoiceHoldsSelectedCard(t *testing.T) {
	for _, own := range []bool{true, false} {
		_, m, tt, g := newAdvisorApp(t)
		w := mustWS(t, m)
		path := ""
		for _, p := range w.Projects {
			if p.Path != "" {
				path = p.Path
				break
			}
		}
		if path == "" {
			t.Fatal("the sample has no project with a folder")
		}
		d, err := m.PutDraft(t.Context(), client.Draft{Name: "Folder to choose", Program: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		// The card arrives with the workspace's next push.
		card := func() *Node { return g.s.lay.Peek().ByID[d.ID] }
		settle(tt, func() bool { return card() != nil })
		if card() == nil {
			t.Fatal("no draft card")
		}
		if !own {
			n := card()
			g.look(tt, viewT{k: 0.9, tx: g.s.W/3 - n.X*0.9, ty: g.s.H/2 - n.Y*0.9})
		}
		g.s.selected.Set(d.ID)
		frames(tt, 40, 16*time.Millisecond)
		was, k := *card(), g.s.view.Peek().k
		at := screen(g, was.X, was.Y)
		g.s.form.Edit(func(d *client.Draft) { d.Dir = path }) // the editor's folder choice, saved by its form
		tt.Advance(nui.FormDelay)
		moved := func() bool { n := card(); return n != nil && (n.X != was.X || n.Y != was.Y) }
		settle(tt, moved)
		frames(tt, 60, 16*time.Millisecond) // and the view settles
		if !moved() {
			t.Fatalf("own view %v: the folder moved the card nowhere: the test tests nothing", own)
		}
		if now := g.s.view.Peek().k; now != k {
			t.Errorf("own view %v: the zoom went from %v to %v", own, k, now)
		}
		if p := screen(g, card().X, card().Y); abs32(p.X-at.X) > 1 || abs32(p.Y-at.Y) > 1 {
			t.Errorf("own view %v: the selected card went from %v to %v on screen", own, at, p)
		}
	}
}

// N makes a draft at the view's centre, in the tree there.
func TestNewHereDraftUsesTreeLayout(t *testing.T) {
	a, m, tt, g := newAdvisorApp(t)
	lead := g.s.lay.Peek().ByID["a-retry"]
	if lead == nil {
		t.Fatal("missing lead")
	}
	g.look(tt, viewT{k: 1, tx: g.s.W/2 - lead.X - lead.W/2, ty: (g.s.H+g.s.top(false))/2 - lead.Y - lead.H/2})
	tt.Key(0, ui.KeyN)
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Blank Agent")
	frames(tt, 8, 16*time.Millisecond)
	ds := drafts(t, m)
	if len(ds) != 1 || ds[0].Parent != "a-retry" {
		t.Fatalf("expected a child draft, got %+v", ds)
	}
	L := g.s.lay.Peek()
	draft := L.ByID[ds[0].ID]
	lead = L.ByID["a-retry"]
	if draft == nil || lead == nil {
		t.Fatal("missing draft or lead card")
	}
	for _, card := range []*Node{lead, L.ByID["a-retry-adv"]} {
		if card == nil {
			t.Fatal("missing advisor card")
		}
		if hit(Rect{card.X, card.Y, card.W, card.H}, draft.X, draft.Y, draft.W, draft.H) {
			t.Fatalf("draft overlaps %s", card.ID)
		}
	}
	prefs := CurrentPrefs(a)
	_, hasOffset := prefs.Pos[prefs.GroupBy][draft.ID]
	if draft.Pinned || hasOffset || draft.Parent != lead.ID {
		t.Fatalf("expected an automatically laid out child, got %+v", draft)
	}
}

func TestNearestDraftSpot(t *testing.T) {
	draft := &Node{W: 20, H: 20}
	layout := &Layout{Nodes: []*Node{
		draft,
		{X: 30, Y: 30, W: 30, H: 30},
		{X: 30, Y: -40, W: 30, H: 60},
	}}
	for _, tc := range []struct{ x, y, wantX, wantY float32 }{
		{40, 18, 64, 18}, // The requested point is blocked above and below.
		{90, 18, 90, 18}, // A free request stays where it was.
	} {
		x, y := nearestDraftSpot(layout, draft, tc.x, tc.y)
		if x != tc.wantX || y != tc.wantY {
			t.Errorf("nearest free position to (%v, %v) = (%v, %v), want (%v, %v)", tc.x, tc.y, x, y, tc.wantX, tc.wantY)
		}
	}
}
