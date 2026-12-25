package nui_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ⌘K with nothing typed lists the conversations of late first; typed, it
// finds projects and the sub-agents the programs run, and a sub-agent
// opens its record beside its parent's conversation.
func TestPaletteRecentProjectsSubAgents(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/board")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	texts := tt.Texts()
	recent := slices.Index(texts, "Recent")
	if recent < 0 || recent > slices.Index(texts, "Actions") {
		t.Fatalf("no recent conversations first: %q", texts)
	}
	if slices.Contains(texts, "Tasks") {
		t.Errorf("an empty query lists every task: %q", texts)
	}

	tt.Type("Research")
	tt.Frame()
	if !tt.HasText("Projects") {
		t.Fatalf("no project found: %q", tt.Texts())
	}

	for range len("Research") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("Explore")
	tt.Frame()
	if !tt.HasText("Sub-agents") || !tt.HasText("Sub-agent of Coordinator") {
		t.Fatalf("no sub-agent found: %q", tt.Texts())
	}
	if err := tt.Click("Sub-agent of Coordinator"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	// Its own conversation, read-only, beside its parent (the session
	// page's nui.OpenSubAgent), or its parent when that page is not
	// linked in.
	if got := a.Router.Path(); got != "/session/a-lead" && got != "/session/a-explore" {
		t.Fatalf("went to %q", got)
	}
}

// A folded agent row says the most urgent state among those under it, the
// approvals waiting under it; not how many there are.
func TestFoldedRowShowsBelow(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	a, _ := newApp(t, "/settings")
	tt := tester(t, a.View, 1440, 1200)
	tt.Frame()
	tt.Frame()
	after := func() []string {
		texts := tt.Texts()
		i := slices.Index(texts, "Passkey sign-in for the web app")
		if i < 0 {
			t.Fatalf("no task row: %q", texts)
		}
		return texts[i:min(len(texts), i+10)]
	}
	if row := after(); slices.Contains(row, "6") {
		t.Fatalf("open, the row counts those under it: %q", row)
	}
	r, ok := tt.Find("Passkey sign-in for the web app")
	if !ok {
		t.Fatal("no row")
	}
	// The twisty, at the row's indent (r is the row: its label).
	tt.ClickAt(ui.Point{X: r.X + 27, Y: r.Y + r.H/2})
	tt.MoveTo(ui.Point{X: 800, Y: 600}) // off the row: hovered, its ＋ and ⋯ take the count's place
	tt.Frame()
	tt.Frame()
	row := after()
	n := 0
	for _, s := range row {
		if s == "6" {
			n++
		}
	}
	if n != 1 { // six approvals waiting under it, no count of members
		t.Fatalf("folded row %q", row)
	}
}
