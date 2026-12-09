package graph

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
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
	grab = func(s *state) { s0 = s }
	defer func() { grab = nil }()
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3, 16*time.Millisecond)
	var nid string
	a.Do(func(ctx context.Context, s client.Source) error {
		var err error
		nid, err = s.(client.TeamOps).Handoff(ctx, "a-lead", client.HandoffInput{Agent: "codex", How: "history"})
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

// Pictures of the Graph with a card selected, for a person to look at:
// NUI_SHOTS=dir go test -run TestGraphSelectedShot.
func TestGraphSelectedShot(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, lang := range []string{"zh", "en"} {
		for _, sz := range [][2]int{{1440, 900}, {1000, 760}} {
			a := newApp(t, "")
			client.Language, client.EnglishRoles = lang, lang == "en"
			nui.SetLang(lang)
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			var s0 *state
			grab = func(s *state) { s0 = s }
			tt := ui.NewTester(a.View, sz[0], sz[1])
			frames(tt, 3, 16*time.Millisecond)
			// A hand-off first, for the history in the panel.
			var nid string
			a.Do(func(ctx context.Context, s client.Source) error {
				var err error
				nid, err = s.(client.TeamOps).Handoff(ctx, "a-lead", client.HandoffInput{Agent: "codex", How: "history"})
				return err
			}, nil)
			frames(tt, 10, 50*time.Millisecond)
			if n := s0.L.ByID[nid]; n == nil {
				t.Logf("%s %d: no card %s; selected by hand", lang, sz[0], nid)
				s0.selected = nid
			} else if r, ok := tt.Find(CardName(*n.Agent)); ok {
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			} else {
				s0.selected = nid
			}
			frames(tt, 30, 30*time.Millisecond)
			tt.SetScale(2)
			tt.Frame()
			f, err := os.Create(filepath.Join(dir, "graph-selected-"+lang+"-"+itoa(sz[0])+".png"))
			if err == nil {
				png.Encode(f, tt.Image())
				f.Close()
			}
			grab = nil
		}
	}
}
