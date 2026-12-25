package session

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	_ "paddock/app/nui/newmenu" // the ＋ New menu
)

func taskAgents(t *testing.T, m *sample.Mock, task string) []client.Agent {
	t.Helper()
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []client.Agent
	for _, a := range w.Agents {
		if a.TaskID == task {
			out = append(out, a)
		}
	}
	return out
}

// addAgentFromMenu chooses "Add an agent…" in the header's ⋯.
func addAgentFromMenu(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add an agent…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Texts())
	}
	tt.Frame()
}

// With full permission the header's ⋯ offers "Add an agent…"; a device
// that may only view is not offered it.
func TestAddAgentEntryPoints(t *testing.T) {
	// The desktop's ⋯ has it: TestOpsMenuGroups.
	v, _ := newAppOn(t, func(m *sample.Mock) client.Source { return viewHub{m} }, "/session/a-lead", false)
	vt := window(t, v.View, 1440, 900)
	vt.Frame()
	if vt.HasText("Add an agent…") {
		t.Errorf("a view-only device is offered it: %q", vt.Texts())
	}
	if err := vt.Click("More"); err == nil {
		vt.Frame()
		if slices.Contains(menuTexts(vt), "Add an agent…") {
			t.Errorf("a view-only device has it in the menu: %q", menuTexts(vt))
		}
	}

	// On a phone too.
	pa, _ := newApp(t, "/session/a-lead", true)
	pt := window(t, pa.PhoneView("/session/a-lead"), 402, 874)
	pt.Frame()
	if err := pt.Click("More"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !slices.Contains(menuTexts(pt), "Add an agent…") {
		t.Errorf("a phone's ⋯ menu: %q", menuTexts(pt))
	}
}

// "Add an agent…" opens the "＋ New" menu's form under the conversation's
// agent, over the conversation (no page of its own).
func TestAddAgentOpensStartPage(t *testing.T) {
	for _, tc := range []struct{ from, parent string }{{"a-flaky", "a-flaky"}, {"a-backend", "a-backend"}} {
		a, _ := newApp(t, "/session/"+tc.from, false)
		tt := window(t, a.View, 1440, 900)
		tt.Frame()
		addAgentFromMenu(t, tt)
		tt.Frame()
		if p := a.Router.Path(); p != "/session/"+tc.from {
			t.Errorf("from %s: went to %q", tc.from, p)
		}
		var name string
		for _, ag := range a.Workspace().Agents {
			if ag.ID == tc.parent {
				name = nui.RoleName(ag)
			}
		}
		if !tt.HasText("It works under " + name + " and reports to it") {
			t.Errorf("from %s: the menu does not say whom it works under: %q", tc.from, tt.Texts())
		}
	}
}

// The sidebar's row menu "Add an agent under it…" and the "＋" shown on
// hover open the "＋ New" menu under the row's agent. A sub-agent its
// program runs offers neither.
func TestAddAgentFromSidebar(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	r := navRowAt(t, tt, "Sign-in page")
	id := ""
	for _, ag := range a.Workspace().Agents {
		if nui.RoleName(ag) == "Sign-in page" {
			id = ag.ID
		}
	}
	tt.RightClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if err := tt.Click("Add an agent under it…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	if p := a.Router.Path(); id == "" || p != "/session/a-lead" {
		t.Fatalf("the menu went to %q (row %q)", p, id)
	}
	if !tt.HasText("It works under Sign-in page and reports to it") {
		t.Errorf("not under the row's agent: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.Go("/session/a-lead")
	tt.Frame()
	r = navRowAt(t, tt, "Security review")
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Add an agent under it…"); err != nil {
		t.Fatalf("no ＋ on the hovered row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if p := a.Router.Path(); p != "/session/a-lead" || !tt.HasText("It works under Security review and reports to it") {
		t.Fatalf("the ＋ went to %q: %q", p, tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.Go("/session/a-lead")
	tt.Frame()
	r = navRowAt(t, tt, "Explore")
	tt.RightClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if slices.Contains(menuTexts(tt), "Add an agent under it…") {
		t.Errorf("a sub-agent offers it: %q", tt.Texts())
	}
}
