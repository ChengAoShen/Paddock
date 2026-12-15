package graph

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3, 16*time.Millisecond)
	var nid string
	a.Do(func(ctx context.Context, s client.Source) error {
		var err error
		nid, err = s.(client.TeamAPI).Handoff(ctx, "a-lead", client.HandoffInput{Agent: "codex", How: "history"})
		return err
	}, nil)
	frames(tt, 5, 16*time.Millisecond)
	if nid == "" {
		t.Fatal("no hand-off")
	}
	if s0.L.ByID["a-lead"] != nil {
		t.Error("the session handed off is drawn as an agent")
	}
	n := s0.L.ByID[nid]
	if n == nil {
		t.Fatalf("the new session is not drawn")
	}
	if n.Kind != KindLead {
		t.Errorf("the new session is %v, not the lead", n.Kind)
	}
	s0.selected = "a-lead" // selecting the old one shows the place now
	frames(tt, 5, 16*time.Millisecond)
	if s0.selected != nid || !tt.HasText("Earlier in this place") {
		t.Errorf("selected %q, panel %q", s0.selected, tt.Texts())
	}
}

// Where the Graph's area is too narrow for the docked panel, a small card
// floats beside the selected one instead: not over it, inside the area,
// and it moves with the selection; no sheet. Wide, the panel docks.
func TestGraphNarrowPopCard(t *testing.T) {
	a := newApp(t, "")
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	defer func() { pageStateOf(a).grab = nil }()
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 5, 16*time.Millisecond)
	r, ok := tt.Find("Coordinator")
	if !ok {
		t.Fatalf("no lead: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 5, 16*time.Millisecond)
	const docked = "Its place stays: name, role, team, queue and goal."
	if !tt.HasText(docked) || s0.sheet != "" {
		t.Fatalf("wide: no docked panel (sheet %q)", s0.sheet)
	}
	tt.SetSize(720, 800)
	frames(tt, 5, 16*time.Millisecond)
	if s0.outerW >= dockMin {
		t.Skipf("area %v wide at 720", s0.outerW)
	}
	if s0.sheet != "" || tt.HasText(docked) {
		t.Errorf("narrow: sheet %q, docked panel shown %v", s0.sheet, tt.HasText(docked))
	}
	check := func(id string) {
		t.Helper()
		p := s0.popB
		if p.W == 0 {
			t.Fatalf("narrow: no floating card for %s", id)
		}
		// what waits for the person (Approve / Reject there: card.go)
		// takes more room, scrolled past 120
		limit := float32(240)
		if ApprovalsOf(a.Workspace())[id] > 0 {
			limit = 360
		}
		if p.W > popW+1 || p.H > limit {
			t.Errorf("floating card %vx%v: too big", p.W, p.H)
		}
		r, _ := s0.screenRectOf(id)
		x0, y0 := s0.rootB.X+r.X, s0.rootB.Y+r.Y
		if p.X < x0+r.W && x0 < p.X+p.W && p.Y < y0+r.H && y0 < p.Y+p.H {
			t.Errorf("floating card %v over the selected card %v,%v %vx%v", p, x0, y0, r.W, r.H)
		}
		b := s0.rootB
		if p.X < b.X || p.Y < b.Y || p.X+p.W > b.X+b.W+0.5 || p.Y+p.H > b.Y+b.H+0.5 {
			t.Errorf("floating card %v outside the area %v", p, b)
		}
		gap := max(p.X-(x0+r.W), x0-(p.X+p.W), p.Y-(y0+r.H), y0-(p.Y+p.H))
		if gap > 24 {
			t.Errorf("floating card %v not beside the selected card (%v away)", p, gap)
		}
	}
	check(s0.selected)
	if !tt.HasText("Open conversation") {
		t.Errorf("no Open conversation on the card: %q", tt.Texts())
	}
	first := s0.popB
	// another card: the floating card follows
	var other string
	for _, n := range s0.L.Nodes {
		if n.Agent != nil && n.Agent.ID != s0.selected && s0.built[n.ID] && n.Kind != KindSub {
			if r, ok := s0.screenRectOf(n.ID); ok && r.X > 0 && r.Y > s0.top(false) && r.X+r.W < s0.W && r.Y+r.H < s0.H {
				other = n.ID
				break
			}
		}
	}
	if other == "" {
		t.Fatal("no other card in view")
	}
	ro, _ := s0.screenRectOf(other)
	tt.ClickAt(s0.rootB.X+ro.X+ro.W/2, s0.rootB.Y+ro.Y+ro.H/2)
	frames(tt, 5, 16*time.Millisecond)
	if s0.selected != other {
		t.Fatalf("selected %q, want %q", s0.selected, other)
	}
	check(other)
	if s0.popB == first {
		t.Errorf("the floating card stayed at %v", first)
	}
	// Escape lets go
	tt.Key(0, ui.KeyEscape)
	frames(tt, 3, 16*time.Millisecond)
	if s0.selected != "" || s0.popB.W != 0 {
		t.Errorf("after Escape: selected %q, card %v", s0.selected, s0.popB)
	}
}

// On a phone a tap on a card still opens its sheet; on a desktop it only
// selects (the docked panel, or in a narrow area the floating card).
func TestGraphPhoneSheet(t *testing.T) {
	n := &Node{ID: "a", Agent: &client.Agent{ID: "a"}}
	for _, phone := range []bool{true, false} {
		s := newState()
		g := &gview{s: &s, p: &nui.Page{Phone: phone}}
		g.tap(n)
		if want := map[bool]string{true: "a", false: ""}[phone]; s.selected != "a" || s.sheet != want {
			t.Errorf("phone %v: selected %q, sheet %q (want %q)", phone, s.selected, s.sheet, want)
		}
	}
}

// screenRectOf is a card's rectangle in the view (where its glide ends).
func (s *state) screenRectOf(id string) (Rect, bool) {
	n := s.L.ByID[id]
	if n == nil {
		return Rect{}, false
	}
	v := s.v
	return Rect{v.tx + n.X*v.k, v.ty + n.Y*v.k, n.W * v.k, n.H * v.k}, true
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
