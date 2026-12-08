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

// With full permission the tree's foot and the header's ⋯ offer "Add an
// agent…"; a device that may only view is offered neither.
func TestAddAgentEntryPoints(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Add an agent…") {
		t.Errorf("no button at the foot of the tree: %q", tt.Texts())
	}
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

	// On a phone the ⋯ menu only: the tree is not there.
	pa, _ := newApp(t, "/session/a-lead", true)
	pt := ui.NewTester(pa.PhoneView("/session/a-lead"), 402, 874)
	pt.Frame()
	if pt.HasText("Add an agent…") {
		t.Errorf("a phone has the button: %q", pt.Texts())
	}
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
	if err := tt.Click("Add an agent…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	if err := tt.Click("Describe the task: what to change, where, and how to know it is done."); err != nil {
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
	// The tree lists both, the lead and its teammate.
	w, _ := m.Workspace(t.Context())
	d := detail(t, m, "a-flaky")
	rows := treeRows(d, w)
	if len(rows) != 2 || rows[0].a.ID != "a-flaky" || rows[1].a.ID != added.ID || rows[1].depth != 1 {
		t.Fatalf("tree rows %+v", rows)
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

// From a teammate the sheet says it joins the lead's team.
func TestAddAgentFromTeammate(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Add an agent…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "It joins") {
		t.Fatalf("no \"It joins\": %q", tt.Texts())
	}
	if err := tt.Click("Describe the task: what to change, where, and how to know it is done."); err != nil {
		t.Fatal(err)
	}
	tt.Type("Check the redirect")
	tt.Frame()
	n := len(taskAgents(t, m, "t-passkey"))
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	got := taskAgents(t, m, "t-passkey")
	if len(got) != n+1 || got[len(got)-1].ParentID != "a-lead" {
		t.Fatalf("not added under the lead: %+v", got[len(got)-1])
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

// The column's Project view lists the agents of the other teams of the
// session's project, and a click on one opens it.
func TestTreeProjectView(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	treeView = "team"
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	w, _ := m.Workspace(t.Context())
	d := detail(t, m, "a-lead")
	var other client.Agent
	for _, g := range projectGroups(d, w, d.Task.ProjectID) {
		if g.task.ID != d.Agent.TaskID {
			other = g.rows[0].a
			break
		}
	}
	if other.ID == "" || d.Task.ProjectID == "" {
		t.Fatalf("the sample has no other team in the project %q", d.Task.ProjectID)
	}
	label := nui.RoleName(other) + " · " + other.ProgramName
	if !tt.HasText("Team") || !tt.HasText("Project") {
		t.Fatalf("no switch: %q", tt.Texts())
	}
	if tt.HasText("Agents in this project") {
		t.Fatal("the Project view is on first")
	}
	if err := tt.Click("Project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Agents in this project") || !tt.HasText(label) || !tt.HasText("Current session") {
		t.Fatalf("the project's agents: want %q in %q", label, tt.Texts())
	}
	// The choice is the app's, not the session's.
	if treeView != "project" {
		t.Fatal("the choice is not kept")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := a.Router.Path(); p != "/session/"+other.ID {
		t.Fatalf("a click went to %q, want /session/%s", p, other.ID)
	}
	treeView = "team"
}
