package board

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// Each compact mode draws in a small box with the board never opened,
// shows the board's data, and leaves the board's own state alone.
func TestCompactModesStandAlone(t *testing.T) {
	a, _, _ := boardAppAt(t, "en", "/settings", 1440)
	w := a.Workspace()
	if w == nil {
		t.Fatal("no workspace")
	}
	p := &nui.Page{App: a, Router: a.Router}
	before := pageStateOf(a).st.tl
	for name, draw := range map[string]func(c *ui.Context){
		"graph":    func(c *ui.Context) { CompactGraph(c, p, w, "") },
		"timeline": func(c *ui.Context) { CompactTimeline(c, p, w, "", 3) },
		"columns":  func(c *ui.Context) { CompactColumns(c, p, w, "") },
	} {
		t.Run(name, func(t *testing.T) {
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Size(400, 300).Children(func() { draw(c) })
			}, 400, 300)
			for range 4 {
				tt.Frame()
			}
			if len(tt.Texts()) == 0 {
				t.Fatalf("%s drew nothing", name)
			}
			switch name {
			case "columns":
				for _, want := range []string{"Needs you", "In progress", "To accept", "Finished", "Today "} {
					if !hasText(tt, want) {
						t.Errorf("no %q: %q", want, tt.Texts())
					}
				}
				if hasText(tt, "Send back to its lead") || hasText(tt, "Accept") && hasText(tt, "Undo accept") {
					t.Errorf("compact columns carry actions: %q", tt.Texts())
				}
			case "graph":
				// The cards, and no project head over them (the widget
				// names the project above the graph).
				if !hasText(tt, "Coordinator") || hasText(tt, "Paddock") {
					t.Errorf("compact graph: no team, or a project head over it: %q", tt.Texts())
				}
			case "timeline":
				if !hasText(tt, nui.T("Last {0} hours", 3)) || hasText(tt, "Fit") {
					t.Errorf("compact timeline: %q", tt.Texts())
				}
			}
		})
	}
	if after := pageStateOf(a).st.tl; after.rng != before.rng || after.ppm != before.ppm {
		t.Errorf("compact modes changed the board's timeline state")
	}
}

// The compact graph at an overview widget's size (a third of 1440, the
// large height) draws its cards at a zoom that still names the agents,
// from the top left when the whole board would not read.
func TestCompactGraphReadable(t *testing.T) {
	a, _, _ := boardAppAt(t, "en", "/settings", 1440)
	w := a.Workspace()
	p := &nui.Page{App: a, Router: a.Router}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Size(440, 420).Children(func() { CompactGraph(c, p, w, "") })
	}, 440, 420)
	for range 6 {
		tt.Frame()
	}
	r, ok := tt.Find("Coordinator")
	if !ok || r.H < 40 { // 23 high when the whole workspace was squeezed in
		t.Fatalf("the cards are unreadable: %v %q", r, tt.Texts())
	}
}

// One project's graph in a widget as wide as a third of 1440 fits its
// width: no card runs past the box's right edge, and the graph uses the
// width (fitted to the height it left a band empty on the right).
func TestCompactGraphFitsWidth(t *testing.T) {
	a, _, _ := boardAppAt(t, "en", "/settings", 1440)
	w := a.Workspace()
	p := &nui.Page{App: a, Router: a.Router}
	project := ""
	for _, pr := range w.Projects {
		if pr.Name == "Paddock" {
			project = pr.ID
		}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Size(440, 420).Children(func() { CompactGraph(c, p, w, project) })
	}, 440, 420)
	for range 6 {
		tt.Frame()
	}
	right := float32(0)
	for _, name := range []string{"Coordinator", "Sign-in page", "Backend"} {
		r, ok := tt.Find(name)
		if !ok || r.H < 40 || r.X+r.W > 440 {
			t.Errorf("%s at %v: cut off by the right edge or unreadable", name, r)
		}
		right = max(right, r.X+r.W)
	}
	if right < 440*.84 { // 365 when fitted to the height
		t.Errorf("the graph ends at %.0f of 440: not fitted to the width", right)
	}
}
