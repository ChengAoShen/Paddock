package graph

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// Hand-off history is no agent of its own: the Hub's (RoleHistory under
// its successor) and an older record's (HandedTo, in the old place) fold
// into the place held now, chains too, and a teammate under a session
// handed off moves under the one in its place.
func TestFolded(t *testing.T) {
	agents := []client.Agent{
		{ID: "lead", Role: client.RoleLead},
		{ID: "h1", Role: client.RoleHistory, ParentID: "lead", Started: time.Unix(10, 0)},
		{ID: "h0", Role: client.RoleHistory, ParentID: "h1", Started: time.Unix(5, 0)},
		{ID: "old", Role: client.RoleWorker, ParentID: "lead", HandedTo: "new"},
		{ID: "new", Role: client.RoleWorker, ParentID: "lead"},
		{ID: "kid", Role: client.RoleWorker, ParentID: "old"},
		{ID: "lost", Role: client.RoleHistory, HandedTo: "gone"},
	}
	kept, hist := Folded(agents)
	ids := map[string]client.Agent{}
	for _, a := range kept {
		ids[a.ID] = a
	}
	for _, id := range []string{"h1", "h0", "old"} {
		if _, ok := ids[id]; ok {
			t.Errorf("history %s drawn as an agent", id)
		}
	}
	if _, ok := ids["lost"]; !ok {
		t.Error("history whose place is not shown was dropped")
	}
	if ids["kid"].ParentID != "new" {
		t.Errorf("kid under %q, want new", ids["kid"].ParentID)
	}
	if h := hist["lead"]; len(h) != 2 || h[0].ID != "h1" {
		t.Errorf("lead's history %+v", h)
	}
	if h := hist["new"]; len(h) != 1 || h[0].ID != "old" {
		t.Errorf("new's history %+v", h)
	}
}

// After a hand-off the place shows once on the graph, with its history
// counted on the card and listed in the panel.
func TestGraphFoldsHandoff(t *testing.T) {
	a := newApp(t, "")
	tt, g := open(t, a, 1440, 900)
	var nid string
	a.Do(func(ctx context.Context, s client.Source) (err error) {
		nid, err = s.(client.TeamAPI).Handoff(ctx, "a-lead", client.HandoffInput{Agent: "codex", How: "history"})
		return err
	}, nil)
	frames(tt, 5, 16*time.Millisecond)
	L := g.s.lay.Peek()
	if nid == "" || L.ByID["a-lead"] != nil {
		t.Fatalf("handed to %q; the session handed off drawn as an agent: %v", nid, L.ByID["a-lead"] != nil)
	}
	if n := L.ByID[nid]; n == nil || n.Kind != KindLead {
		t.Fatalf("the new session is not drawn as the lead: %+v", n)
	}
	g.s.selected.Set("a-lead") // selecting the old one shows the place now
	frames(tt, 5, 16*time.Millisecond)
	if g.s.selected.Peek() != nid {
		t.Errorf("selected %q", g.s.selected.Peek())
	}
	nuitest.Want(t, tt, "Earlier in this place")
}

// Where the Graph's area is too narrow for the docked panel, a small card
// floats beside the selected one instead: not over it, inside the area,
// and it moves with the selection; no sheet. Wide, the panel docks.
func TestGraphNarrowPopCard(t *testing.T) {
	a := newApp(t, "")
	tt, g := open(t, a, 1440, 900)
	s := g.s
	tt.ClickAt(mid(s.rows["a-lead"].Bounds()))
	frames(tt, 30, 16*time.Millisecond)
	const docked = "Its place stays: name, role, team, queue and goal."
	if !tt.HasText(docked) || s.sheet.Peek() != "" {
		t.Fatalf("wide: no docked panel (sheet %q)", s.sheet.Peek())
	}
	tt.Resize(720, 800)
	frames(tt, 30, 16*time.Millisecond)
	if s.outerW >= dockMin {
		t.Fatalf("area %v wide at 720", s.outerW)
	}
	if s.sheet.Peek() != "" || tt.HasText(docked) {
		t.Errorf("narrow: sheet %q, docked panel shown %v", s.sheet.Peek(), tt.HasText(docked))
	}
	check := func(id string) ui.Rect {
		t.Helper()
		if !s.pop.Valid() {
			t.Fatalf("narrow: no floating card for %s", id)
		}
		p, c, b := s.pop.Bounds(), s.rows[id].Bounds(), g.root.Bounds()
		// what waits for the person (answered there: card.go) takes more
		// room, scrolled past 175
		limit := float32(240)
		if ApprovalsOf(a.Workspace())[id] > 0 {
			limit = 400
		}
		if p.W > popW+1 || p.H > limit {
			t.Errorf("floating card %vx%v: too big", p.W, p.H)
		}
		if p.X < c.X+c.W && c.X < p.X+p.W && p.Y < c.Y+c.H && c.Y < p.Y+p.H {
			t.Errorf("floating card %v over the selected card %v", p, c)
		}
		if p.X < b.X || p.Y < b.Y || p.X+p.W > b.X+b.W+0.5 || p.Y+p.H > b.Y+b.H+0.5 {
			t.Errorf("floating card %v outside the area %v", p, b)
		}
		if gap := max(p.X-(c.X+c.W), c.X-(p.X+p.W), p.Y-(c.Y+c.H), c.Y-(p.Y+p.H)); gap > 24 {
			t.Errorf("floating card %v not beside the selected card (%v away)", p, gap)
		}
		return p
	}
	first := check(s.selected.Peek())
	nuitest.Want(t, tt, "Open conversation")
	// another card: the floating card follows
	other := ""
	b := g.root.Bounds()
	for id, el := range s.rows {
		r := el.Bounds()
		over := r.X < first.X+first.W && first.X < r.X+r.W && r.Y < first.Y+first.H && first.Y < r.Y+r.H
		if n := s.lay.Peek().ByID[id]; n.Agent != nil && id != s.selected.Peek() && n.Kind != KindSub && !over &&
			r.X > b.X && r.Y > b.Y+s.top(false) && r.X+r.W < b.X+b.W && r.Y+r.H < b.Y+b.H {
			other = id
		}
	}
	if other == "" {
		t.Fatal("no other card in view")
	}
	tt.ClickAt(mid(s.rows[other].Bounds()))
	frames(tt, 5, 16*time.Millisecond)
	if s.selected.Peek() != other {
		t.Fatalf("selected %q, want %q", s.selected.Peek(), other)
	}
	if check(other) == first {
		t.Errorf("the floating card stayed at %v", first)
	}
	// Escape lets go
	tt.Key(0, ui.KeyEscape)
	frames(tt, 3, 16*time.Millisecond)
	if s.selected.Peek() != "" || s.pop.Valid() {
		t.Errorf("after Escape: selected %q, card %v", s.selected.Peek(), s.pop.Valid())
	}
}

// On a phone a tap on a card still opens its sheet; on a desktop it only
// selects (the docked panel, or in a narrow area the floating card).
func TestGraphPhoneSheet(t *testing.T) {
	ui.NewTester(func() {
		for _, phone := range []bool{true, false} {
			g := &gview{c: ui.Current(), s: newState(), p: &nui.Page{Phone: phone}}
			g.tap(Node{ID: "a", Agent: &client.Agent{ID: "a"}})
			want := map[bool]string{true: "a", false: ""}[phone]
			if sel, sheet := g.s.selected.Peek(), g.s.sheet.Peek(); sel != "a" || sheet != want {
				t.Errorf("phone %v: selected %q, sheet %q (want %q)", phone, sel, sheet, want)
			}
		}
	}, 10, 10)
}

// popPlace: beside the card on the side that covers least, inside the
// area; below it when neither side has room.
func TestPopPlace(t *testing.T) {
	r := Rect{100, 200, 200, 80}
	x, y := popPlace(r, nil, 264, 150, 800, 600, 80)
	if x != 310 || y != 200 {
		t.Errorf("free: %v,%v, want right of the card", x, y)
	}
	// a card to the right: the left side is free
	x, _ = popPlace(Rect{300, 200, 200, 80}, []Rect{{520, 180, 200, 200}}, 264, 150, 800, 600, 80)
	if x != 26 {
		t.Errorf("blocked right: x %v, want the left (26)", x)
	}
	// a card as wide as the area: below it, inside
	x, y = popPlace(Rect{20, 100, 700, 80}, nil, 264, 150, 740, 600, 80)
	if y != 190 || x < 8 || x+264 > 732 {
		t.Errorf("wide card: %v,%v, want below and inside", x, y)
	}
	// near the bottom: clamped up, still inside
	_, y = popPlace(Rect{100, 520, 200, 60}, nil, 264, 150, 800, 600, 80)
	if y+150 > 592 {
		t.Errorf("bottom: y %v, outside", y)
	}
}

// A hand-off of a lead in an older record: the new session sits under the
// one handed off (Origin handoff, ParentID the old). Folding the old one
// into the new must leave the new one in its place, not under itself
// (it was then drawn nowhere), with the old one's teammates under it.
func TestFoldedKeepsSuccessor(t *testing.T) {
	agents := []client.Agent{
		{ID: "old", Role: client.RoleLead, HandedTo: "new"},
		{ID: "new", Role: client.RoleLead, ParentID: "old"},
		{ID: "mate", Role: client.RoleWorker, ParentID: "old"},
		{ID: "top", Role: client.RoleLead},
		{ID: "h", Role: client.RoleWorker, ParentID: "top", HandedTo: "n2"},
		{ID: "n2", Role: client.RoleWorker, ParentID: "h"},
	}
	kept, hist := Folded(agents)
	got := map[string]client.Agent{}
	for _, a := range kept {
		got[a.ID] = a
	}
	n, ok := got["new"]
	if !ok {
		t.Fatal("the successor was folded away")
	}
	if n.ParentID != "" {
		t.Errorf("the successor sits under %q, want the top", n.ParentID)
	}
	if got["mate"].ParentID != "new" {
		t.Errorf("mate under %q, want new", got["mate"].ParentID)
	}
	if n2 := got["n2"]; n2.ParentID != "top" {
		t.Errorf("n2 under %q, want top (its predecessor's place)", n2.ParentID)
	}
	if len(hist["new"]) != 1 || len(hist["n2"]) != 1 {
		t.Errorf("history %+v", hist)
	}
}
