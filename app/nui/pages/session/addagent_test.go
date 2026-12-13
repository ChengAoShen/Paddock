package session

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
)

func taskAgents(t *testing.T, m *client.Mock, task string) []client.Agent {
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
	if err := tt.ChooseMenuItem("Add an agent…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
}

// With full permission the header's ⋯ offers "Add an agent…"; a device
// that may only view is not offered it.
func TestAddAgentEntryPoints(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Menu(), "Add an agent…") {
		t.Errorf("no item in the ⋯ menu: %q", tt.Menu())
	}

	b := nui.NewSourceBackend(viewHub{client.NewMock(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })

	v := nui.New(b, nui.Options{Start: "/session/a-lead", Sync: true})
	t.Cleanup(v.Close)
	vt := ui.NewTester(v.View, 1440, 900)
	vt.Frame()
	if vt.HasText("Add an agent…") {
		t.Errorf("a view-only device is offered it: %q", vt.Texts())
	}
	if err := vt.Click("More"); err == nil {
		vt.Frame()
		if slices.Contains(vt.Menu(), "Add an agent…") {
			t.Errorf("a view-only device has it in the menu: %q", vt.Menu())
		}
	}

	// On a phone too.
	pa, _ := newApp(t, "/session/a-lead", true)
	pt := ui.NewTester(pa.PhoneView("/session/a-lead"), 402, 874)
	pt.Frame()
	if err := pt.Click("More"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !slices.Contains(pt.Menu(), "Add an agent…") {
		t.Errorf("a phone's ⋯ menu: %q", pt.Menu())
	}
}

// "Add an agent…" opens the "＋ New" menu's form under the conversation's
// agent, over the conversation (no page of its own).
func TestAddAgentOpensStartPage(t *testing.T) {
	for _, tc := range []struct{ from, parent string }{{"a-flaky", "a-flaky"}, {"a-backend", "a-backend"}} {
		a, _ := newApp(t, "/session/"+tc.from, false)
		tt := ui.NewTester(a.View, 1440, 900)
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
		if !newmenu.IsOpen(a) || !tt.HasText("It works under "+name+" and reports to it") {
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
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("Add an agent under it…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if p := a.Router.Path(); id == "" || p != "/session/a-lead" {
		t.Fatalf("the menu went to %q (row %q)", p, id)
	}
	if !newmenu.IsOpen(a) || !tt.HasText("It works under Sign-in page and reports to it") {
		t.Errorf("not under the row's agent: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.Go("/session/a-lead")
	tt.Frame()
	r = navRowAt(t, tt, "Security review")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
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
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if slices.Contains(tt.Menu(), "Add an agent under it…") {
		t.Errorf("a sub-agent offers it: %q", tt.Menu())
	}
}
