package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/addagent"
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
	states = map[string]*state{}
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

// The sheet asks what the agent should do; Start adds it to the tree, the
// page reads as a team (a solo conversation: two agents now), and a toast
// says so with a way to open it.
func TestAddAgentSheet(t *testing.T) {
	a, m := newApp(t, "/session/a-flaky", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	before := len(taskAgents(t, m, "t-flaky"))
	if before != 1 {
		t.Fatalf("the sample's solo task has %d agents", before)
	}
	addAgentFromMenu(t, tt)
	for _, s := range []string{"Add an agent", "Agent program", "What should it do?", "Works under", "Start", "Cancel"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the sheet: %q", s, tt.Texts())
		}
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "reports to") {
		t.Errorf("the sheet does not say what happens: %q", tt.Texts())
	}
	// Nothing to do: it says so and adds nothing.
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Say what it should do.") || len(taskAgents(t, m, "t-flaky")) != before {
		t.Fatalf("an empty task was accepted: %q", tt.Texts())
	}
	if err := tt.Click("What to change, where, and how to know it is done"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Review the polling change")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	got := taskAgents(t, m, "t-flaky")
	if len(got) != before+1 {
		t.Fatalf("%d agents after Start, want %d", len(got), before+1)
	}
	if addagent.Shown() {
		t.Error("the sheet stays open")
	}
	var added client.Agent
	for _, g := range got {
		if g.ID != "a-flaky" {
			added = g
		}
	}
	if added.ParentID != "a-flaky" || added.Role != client.RoleWorker {
		t.Fatalf("added %+v", added)
	}
	// The sidebar's tree lists the teammate under the lead, opened.
	tt.Frame()
	if !tt.HasText(nui.RoleName(added)) {
		t.Fatalf("no %q row in the sidebar: %q", nui.RoleName(added), tt.Texts())
	}
	if !tt.HasText("Added "+nui.RoleName(added)) || !tt.HasText("Open") {
		t.Errorf("no toast: %q", tt.Texts())
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := a.Router.Path(); p != "/session/"+added.ID {
		t.Errorf("Open went to %q", p)
	}
}

// From a teammate the new agent works under that teammate, reporting to
// it; the "Works under" choice can put it under the lead instead.
func TestAddAgentFromTeammate(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	addAgentFromMenu(t, tt)
	if !tt.HasText("It works on its own and reports to Backend when done.") {
		t.Fatalf("not under the teammate: %q", tt.Texts())
	}
	add := func(task string) client.Agent {
		t.Helper()
		if err := tt.Click("What to change, where, and how to know it is done"); err != nil {
			t.Fatal(err)
		}
		tt.Type(task)
		tt.Frame()
		n := len(taskAgents(t, m, "t-passkey"))
		if err := tt.Click("Start"); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			tt.Frame()
		}
		got := taskAgents(t, m, "t-passkey")
		if len(got) != n+1 {
			t.Fatalf("not added: %d agents", len(got))
		}
		return got[len(got)-1]
	}
	if x := add("Check the redirect"); x.ParentID != "a-backend" {
		t.Fatalf("not added under the teammate: %+v", x)
	}
	// Again, choosing the lead.
	addAgentFromMenu(t, tt)
	wu, ok := tt.Find("Works under")
	if !ok {
		t.Fatal("no Works under")
	}
	tt.ClickAt(wu.X+30, wu.Y+wu.H+20) // its choice, under the label
	tt.Frame()
	picked := false
	for _, x := range tt.AccessAll() { // the option, in the list under the field
		if x.Name == "Coordinator" && x.Bounds.Y > wu.Y+wu.H+30 && x.Bounds.X > nui.NavW {
			tt.ClickAt(x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
			picked = true
			break
		}
	}
	if !picked {
		t.Fatalf("no Coordinator option: %q", tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("It works on its own and reports to Coordinator when done.") {
		t.Fatalf("the choice did not take: %q", tt.Texts())
	}
	if x := add("Check the docs"); x.ParentID != "a-lead" {
		t.Fatalf("not added under the lead: %+v", x)
	}
}

// The sidebar adds an agent under a row's agent: its menu's "Add an agent
// under it…" and the "＋" shown on hover. A sub-agent its program runs
// offers neither.
func TestAddAgentFromSidebar(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	r := navRowAt(t, tt, "Sign-in page")
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("Add an agent under it…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if !addagent.Shown() || !tt.HasText("It works on its own and reports to Sign-in page when done.") {
		t.Fatalf("the sheet is not under the row's agent: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if addagent.Shown() {
		t.Fatal("Cancel left the sheet open")
	}
	r = navRowAt(t, tt, "Security review")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Add an agent under it…"); err != nil {
		t.Fatalf("no ＋ on the hovered row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !addagent.Shown() || !tt.HasText("It works on its own and reports to Security review when done.") {
		t.Fatalf("the ＋ did not open the sheet under it: %q", tt.Texts())
	}
	if p := a.Router.Path(); p != "/session/a-lead" {
		t.Errorf("the ＋ left the conversation for %q", p)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	r = navRowAt(t, tt, "Explore")
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if slices.Contains(tt.Menu(), "Add an agent under it…") {
		t.Errorf("a sub-agent offers it: %q", tt.Menu())
	}
}

// On a phone the sheet is as wide as the screen and its rows are 44 high.
func TestAddAgentPhoneSheet(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := ui.NewTester(a.PhoneView("/session/a-lead"), 402, 874)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Add an agent…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if !addagent.Shown() || !tt.HasText("What should it do?") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	for _, s := range []string{"Start", "Cancel"} {
		r, ok := tt.Find(s)
		if !ok || r.H < 44 {
			t.Errorf("%s: %+v %v, want 44 high", s, r, ok)
		}
	}
	if r, ok := tt.Find("Add an agent"); !ok || r.W > 402 {
		t.Errorf("title %+v", r)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if addagent.Shown() {
		t.Error("Cancel leaves it open")
	}
}
