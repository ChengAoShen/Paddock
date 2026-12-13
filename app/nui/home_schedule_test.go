package nui_test

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type domainFiveSource struct {
	*client.Mock
	deadline time.Time
}

func (s domainFiveSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	w.Projects = []client.Project{{ID: "test-project", Name: "Domain Five project"}}
	w.Tasks = []client.Task{{ID: "test-task", ProjectID: "test-project"}}
	w.Agents = []client.Agent{{ID: "test-agent", TaskID: "test-task", Name: "Running helper", Status: client.StatusRunning}}
	w.Attention = []client.AttentionItem{{ID: "test-attention", Title: "Review this request", Kind: client.AttentionApproval, TaskID: "test-task"}}
	w.Deliverables = []client.Deliverable{{ID: "test-file", Title: "Presented report", Presented: true, TaskID: "test-task", EventID: "test-event"}}
	w.Workflows = []client.WorkflowInfo{{ID: "test-workflow", Title: "Weekly briefing", NextRun: s.deadline}}
	w.Accounts = []client.Account{{Windows: []client.QuotaWindow{{Kind: "5h", UsedPercent: 20}, {Kind: "week", UsedPercent: 40}}}}
	w.Devices = []client.Device{{ID: "test-device", Online: true}}
	return w, nil
}

func domainFive(t *testing.T, route string, phone bool) (*nui.App, *nui.SourceBackend, *ui.Tester, domainFiveSource) {
	t.Helper()
	now := time.Now()
	src := domainFiveSource{client.NewMock(false), time.Date(now.Year(), now.Month(), now.Day(), 14, 0, 0, 0, now.Location())}
	ctx := context.Background()
	fixtures, err := src.Events(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if err := src.DeleteEvent(ctx, fixture.ID); err != nil {
			t.Fatal(err)
		}
	}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, SystemLanguage: "en"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: route, Sync: true})
	t.Cleanup(a.Close)
	view, width, height := a.View, 1440, 900
	if phone {
		view, width, height = a.PhoneView(route), 393, 852
	}
	return a, b, ui.NewTester(view, width, height), src
}

func domainClick(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		settle(tt)
	}
}

func domainTexts(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		if !tt.HasText(label) {
			t.Errorf("missing %q in %q", label, tt.Texts())
		}
	}
}

func TestDomainFiveOverview(t *testing.T) {
	for _, phone := range []bool{false, true} {
		name := "desktop"
		if phone {
			name = "phone"
		}
		t.Run(name, func(t *testing.T) {
			_, _, tt, src := domainFive(t, "/home", phone)
			ctx := context.Background()
			if _, err := src.CreateEvent(ctx, client.Event{ID: "test-event", ProjectID: "test-project", Title: "Due today", DeadlineAt: src.deadline}); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			// The default grid: the Secretary Bot, what needs you, what runs,
			// quota; on a computer also what is planned and the agents'
			// organization. No status line under it (it repeated Quota).
			domainTexts(t, tt, "Secretary Bot", "Needs you", "Review this request", "Running", "Running helper", "Quota", "80% left", "60% left", "Open full page", "Edit overview")
			for _, gone := range []string{"Bots online", "Machines · "} {
				if tt.HasText(gone) {
					t.Errorf("the status line is still there: %q", gone)
				}
			}
			if phone {
				domainTexts(t, tt, "Quota · 5h 80% · Week 60%")
			} else {
				domainTexts(t, tt, "Agent organization", "Planned tasks", "Due today · "+nui.RunTime(src.deadline, true), "Weekly briefing · "+nui.RunTime(src.deadline, true))
			}
		})
	}
}

func TestDomainFiveCustomizeAndMemory(t *testing.T) {
	a, b, tt, src := domainFive(t, "/home", false)
	ctx := context.Background()
	if _, err := src.SaveProjectMemory(ctx, "test-project", "# Existing"); err != nil {
		t.Fatal(err)
	}
	// An Overview arranged before the grid keeps its widgets.
	a.SaveSettings(func(s *nui.Settings) { s.HomeWidgets = "projects:medium,deliverables:small" })
	settle(tt)
	domainTexts(t, tt, "Project overview", "Domain Five project", "New deliverables", "Presented report")
	// Edit mode: its bar; Done leaves it; nothing was stored yet.
	domainClick(t, tt, "Edit overview")
	domainTexts(t, tt, "Add widget", "Reset to default", "Done", "Drop here")
	if tt.HasText("Open full page") {
		t.Error("edit mode shows the cards' page links")
	}
	domainClick(t, tt, "Done")
	if tt.HasText("Add widget") || b.Settings().HomeGrid != "" {
		t.Fatalf("after Done: edit bar shown %v, grid %q", tt.HasText("Add widget"), b.Settings().HomeGrid)
	}
	// A preset asks first; cancelled, nothing is stored; confirmed, it
	// replaces the computer's grid only.
	domainClick(t, tt, "Edit overview")
	domainClick(t, tt, "Presets")
	if err := tt.ChooseMenuItem("Team first"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	settle(tt)
	domainClick(t, tt, "Cancel")
	if b.Settings().HomeGrid != "" {
		t.Fatalf("a cancelled preset stored %q", b.Settings().HomeGrid)
	}
	domainClick(t, tt, "Presets")
	if err := tt.ChooseMenuItem("Team first"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	domainClick(t, tt, "Use this layout")
	if g := nui.ParseGrid(b.Settings().HomeGrid, nui.GridLayout{}); len(g.Desktop[0]) == 0 || g.Desktop[0][0].Kind != "orgchart" || g.Phone != nil && len(g.Phone) > 0 {
		t.Fatalf("after Team first: %q", b.Settings().HomeGrid)
	}
	domainClick(t, tt, "Done")
	a.SaveSettings(func(s *nui.Settings) { s.HomeGrid = "" })
	settle(tt)
	domainClick(t, tt, "Memory", ".paddock/MEMORY.md")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("# Updated")
	domainClick(t, tt, "Save")
	memory, err := src.ProjectMemory(ctx, "test-project")
	if err != nil || memory.Content != "# Updated" {
		t.Fatalf("memory after save = %+v, %v", memory, err)
	}
	domainClick(t, tt, "Memory")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if tt.HasText("Project memory") {
		t.Fatal("Escape left project memory open")
	}
}

// The old /schedule?new=1 opens the plan's drawer on a new plan; a
// deadline made there shows on the calendar, opens in the drawer, and is
// edited, marked done and deleted there.
func TestDomainFiveSchedule(t *testing.T) {
	a, _, tt, src := domainFive(t, "/schedule?new=1", false)
	settle(tt)
	if a.Router.Path() != "/plan" {
		t.Fatalf("/schedule?new=1 led to %s", a.Router.Path())
	}
	domainTexts(t, tt, "New plan", "What should it do? Say it in a sentence")
	domainClick(t, tt, "One deadline", "Save")
	domainTexts(t, tt, "Enter an event title.")
	domainClick(t, tt, "For example: finish the sign-in page by Friday, with the tests passing")
	tt.Type("Example deadline")
	due := src.deadline.AddDate(0, 0, 1)
	domainClick(t, tt, "YYYY-MM-DD HH:MM")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(due.Format("2006-01-02 15:04"))
	domainClick(t, tt, "Save")
	ctx := context.Background()
	events, err := src.Events(ctx, "")
	if err != nil || len(events) != 1 || events[0].AutoApprove || !events[0].DeadlineAt.Equal(due) || events[0].Title != "Example deadline" {
		t.Fatalf("events after create = %+v, %v", events, err)
	}
	domainClick(t, tt, "14:00 Due: Example deadline")
	domainTexts(t, tt, "Example deadline", "Deadline", "Pending", "Mark done", "Delete")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.Router.Path() != "/plan" || tt.HasText("Mark done") {
		t.Fatalf("Escape left the event open at %s", a.Router.Path())
	}
	domainClick(t, tt, "14:00 Due: Example deadline", "Title")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Revised deadline")
	domainClick(t, tt, "Save", "14:00 Due: Revised deadline", "Mark done")
	events, err = src.Events(ctx, "")
	if err != nil || len(events) != 1 || events[0].Title != "Revised deadline" || events[0].Status != "done" {
		t.Fatalf("events after edit and completion = %+v, %v", events, err)
	}
	domainClick(t, tt, "14:00 Due: Revised deadline", "Delete", "Yes, delete")
	events, err = src.Events(ctx, "")
	if err != nil || len(events) != 0 || a.Router.Path() != "/plan" {
		t.Fatalf("events after delete = %+v, %v, path %s", events, err, a.Router.Path())
	}
}

func TestDomainFiveStartAndSidebar(t *testing.T) {
	_, b, tt, _ := domainFive(t, "/settings", false)
	settle(tt)
	if b.Settings().HomeAsStart {
		t.Fatal("Overview opt-in defaults on")
	}
	for _, label := range []string{"Overview", "Plan", "Conversations", "Team board", "Deliverables", "Quotas", "Routing", "Extensions", "Devices", "Agent programs", "Projects"} {
		domainTexts(t, tt, label)
	}
	switchNode, ok := tt.AccessByRole(ui.RoleSwitch, "Use Overview as home page")
	if !ok {
		t.Fatal("missing Overview opt-in")
	}
	tt.ClickAt(switchNode.Bounds.X+switchNode.Bounds.W/2, switchNode.Bounds.Y+switchNode.Bounds.H/2)
	settle(tt)
	if !b.Settings().HomeAsStart {
		t.Fatal("Overview opt-in did not save")
	}
	for _, pair := range [][2]string{{"", "/home"}, {"/board", "/board"}} {
		a := nui.New(b, nui.Options{Start: pair[0], Sync: true})
		if got := a.Router.Path(); got != pair[1] {
			t.Errorf("start %q opened %q, want %q", pair[0], got, pair[1])
		}
		a.Close()
	}
}
