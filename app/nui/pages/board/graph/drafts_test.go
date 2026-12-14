package graph

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui/nuitest"
)

// emptySpot is a world point inside rect r that no card covers.
func emptySpot(s0 *state, r Rect) (float32, float32, bool) {
	for y := r.Y + r.H - 20; y > r.Y+20; y -= 24 {
		for x := r.X + r.W - 20; x > r.X+20; x -= 24 {
			free := true
			for _, n := range s0.L.Nodes {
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
	_, m, tt, s0 := newAdvisorApp(t)
	var tree *Group
	for _, gr := range s0.L.Groups {
		if gr.Level == "tree" && gr.TaskID == "t-retry" && !gr.Collapsed {
			tree = gr
		}
	}
	if tree == nil {
		t.Fatal("no open tree t-retry")
	}
	s0.v = viewT{k: 1, tx: s0.W/2 - (tree.X + tree.W/2), ty: s0.H/2 - (tree.Y + tree.H/2)}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	wx, wy, ok := emptySpot(s0, Rect{tree.X, tree.Y + 40, tree.W, tree.H - 40})
	if !ok {
		t.Fatalf("no empty room in the tree %+v", tree)
	}
	x, y := screen(s0, wx, wy)
	tt.RightClickAt(x, y)
	tt.Frame()
	frames(tt, 2, 16*time.Millisecond)
	// the "＋ New" menu, where it was clicked (newmenu.go)
	if !s0.nm.m.IsOpen() || s0.nm.at.kind != "bg" {
		t.Fatalf("no New menu at the right click: %+v", s0.nm)
	}
	if err := tt.Click("Blank Agent"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	w, _ := m.Workspace(t.Context())
	if len(w.Drafts) != 1 || w.Drafts[0].Parent != "a-retry" || w.Drafts[0].Team != "t-retry" {
		t.Fatalf("drafts %+v", w.Drafts)
	}
	id := w.Drafts[0].ID
	n := s0.L.ByID[id]
	if n == nil || n.Agent == nil || !n.Agent.Draft || n.Agent.TaskID != "t-retry" {
		t.Fatalf("no draft card: %+v", n)
	}
	if s0.selected != id {
		t.Fatalf("the new draft is not selected (%q)", s0.selected)
	}
	for _, s := range []string{"Duty", "What it may do", "First task (optional)", "When it is done", "Launch"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the editor: %q", s, tt.Texts())
		}
	}
	// The editor holds the reorder.
	s0.reorderDue = tt.Now().Add(-time.Second)
	frames(tt, 2, 16*time.Millisecond)
	if s0.reorderDue.IsZero() {
		t.Fatal("the graph reordered under the draft's editor")
	}
	// An edit is saved once it rests.
	s0.ed.Local.Name, s0.ed.Local.Duty = "Docs", "Keeps the README true"
	frames(tt, 3, 16*time.Millisecond)
	tt.Advance(draftSave + 50*time.Millisecond)
	frames(tt, 3, 16*time.Millisecond)
	w, _ = m.Workspace(t.Context())
	if w.Drafts[0].Name != "Docs" || w.Drafts[0].Duty != "Keeps the README true" {
		t.Fatalf("not saved: %+v", w.Drafts[0])
	}
	if dir := os.Getenv("PADDOCK_SHOTS"); dir != "" {
		frames(tt, 30, 20*time.Millisecond)
		nuitest.SavePNG(t, filepath.Join(dir, "graph-draft-editor.png"), tt.Image())
	}

	// Its menu launches it.
	rightClickCard(t, tt, s0, id)
	menu := tt.Menu()
	for _, s := range []string{"Launch", "Set as lead", "Set as member", "Set as reviewer", "Add an advisor for it…", "Delete draft"} {
		found := false
		for _, x := range menu {
			found = found || x == s
		}
		if !found {
			t.Fatalf("no %q in the draft's menu %q", s, menu)
		}
	}
	if err := tt.ChooseMenuItem("Launch"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 6, 16*time.Millisecond)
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
	_, m, tt, s0 := newAdvisorApp(t)
	// This change comes from the source, so the graph must receive it
	// through the backend's change subscription.
	draft, err := m.PutDraft(t.Context(), client.Draft{Name: "Planner", Program: "claude", Dir: "/tmp/newproj"})
	if err != nil {
		t.Fatal(err)
	}
	var tree *Group
	settle(tt, func() bool {
		for _, gr := range s0.L.Groups {
			if gr.Level == "tree" && gr.TaskID == "draft:"+draft.ID {
				tree = gr
				return true
			}
		}
		return false
	})
	if tree == nil {
		t.Fatal("no tree for the drafts")
	}
	s0.v = viewT{k: 1, tx: s0.W/2 - (tree.X + tree.W/2), ty: s0.H/2 - (tree.Y + tree.H/2)}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	if !tt.HasText("Launch") || !tt.HasText("Planner") || !tt.HasText("Draft") {
		t.Fatalf("no draft tree head: %q", tt.Texts())
	}
	if dir := os.Getenv("PADDOCK_SHOTS"); dir != "" {
		frames(tt, 30, 20*time.Millisecond)
		nuitest.SavePNG(t, filepath.Join(dir, "graph-draft-tree.png"), tt.Image())
	}
	if err := tt.Click("Launch"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 6, 16*time.Millisecond)
	w, _ := m.Workspace(t.Context())
	if len(w.Drafts) != 0 {
		t.Fatalf("drafts left %+v", w.Drafts)
	}

	rightClickCard(t, tt, s0, "a-retry")
	menu := tt.Menu()
	has := map[string]bool{}
	for _, x := range menu {
		has[x] = true
	}
	if !has["Set as lead"] || !has["Set as member"] || !has["Add an advisor for it…"] {
		t.Fatalf("role items missing from %q", menu)
	}
	tt.CloseMenu()
}

// Choosing a folder for the selected draft moves its card to that
// project's region: the card stays where it is on screen and the zoom
// stays, in the page's own view and in the person's.
func TestGraphFolderChoiceHoldsSelectedCard(t *testing.T) {
	for _, own := range []bool{true, false} {
		_, m, tt, s0 := newAdvisorApp(t)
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
		for range 50 {
			frames(tt, 6, 16*time.Millisecond)
			if s0.L != nil && s0.L.ByID[d.ID] != nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if s0.L == nil || s0.L.ByID[d.ID] == nil {
			t.Fatal("no draft card")
		}
		if !own {
			n := s0.L.ByID[d.ID]
			s0.v = viewT{k: 0.9, tx: s0.W/3 - n.X*0.9, ty: s0.H/2 - n.Y*0.9}
			s0.userView = true
		}
		s0.selected = d.ID
		frames(tt, 40, 16*time.Millisecond)
		n := s0.L.ByID[d.ID]
		if n == nil {
			t.Fatal("no draft card")
		}
		wx, wy, k := n.X, n.Y, s0.v.k
		sx, sy := screen(s0, n.X, n.Y)
		s0.ed.Local.Dir = path // the editor's folder choice, saved by its form
		// The save is another goroutine's: as many frames as it takes.
		for range 50 {
			frames(tt, 20, 16*time.Millisecond)
			if n = s0.L.ByID[d.ID]; n != nil && (n.X != wx || n.Y != wy) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		frames(tt, 60, 16*time.Millisecond) // and the view settles
		n = s0.L.ByID[d.ID]
		if n == nil || n.X == wx && n.Y == wy {
			t.Fatalf("own view %v: the folder moved the card nowhere (%+v): the test tests nothing", own, n)
		}
		if s0.v.k != k {
			t.Errorf("own view %v: the zoom went from %v to %v", own, k, s0.v.k)
		}
		if x, y := screen(s0, n.X, n.Y); abs32(x-sx) > 1 || abs32(y-sy) > 1 {
			t.Errorf("own view %v: the selected card went from %v,%v to %v,%v on screen", own, sx, sy, x, y)
		}
	}
}

func TestToolbarDraftUsesTreeLayout(t *testing.T) {
	a, m, tt, s := newAdvisorApp(t)
	lead := s.L.ByID["a-retry"]
	if lead == nil {
		t.Fatal("missing lead")
	}
	s.v = viewT{k: 1, tx: s.W/2 - lead.X - lead.W/2, ty: (s.H+s.top(false))/2 - lead.Y - lead.H/2}
	s.userView = true
	frames(tt, 3, 16*time.Millisecond)
	// Send the request the toolbar posts when its New button is clicked.
	pageStateOf(a).newAsk.on = true
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("Blank Agent"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 8, 16*time.Millisecond)
	w := mustWS(t, m)
	if len(w.Drafts) != 1 || w.Drafts[0].Parent != "a-retry" {
		t.Fatalf("expected a child draft, got %+v", w.Drafts)
	}
	draft := s.L.ByID[w.Drafts[0].ID]
	lead = s.L.ByID["a-retry"]
	if draft == nil || lead == nil {
		t.Fatal("missing draft or lead card")
	}
	for _, card := range []*Node{lead, s.L.ByID["a-retry-adv"]} {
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
