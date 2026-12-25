//go:build !js

package pagetest

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
)

type domainFiveSource struct {
	*sample.Mock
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
	// as a Hub gives them: states, and which items need the person
	client.DeriveStates(w)
	client.MarkNeedsYou(w.Attention)
	return w, nil
}

func domainFive(t *testing.T, route string, phone bool) (*nui.App, *nui.SourceBackend, *ui.Tester, domainFiveSource) {
	t.Helper()
	now := time.Now()
	src := domainFiveSource{sample.New(false), time.Date(now.Year(), now.Month(), now.Day(), 14, 0, 0, 0, now.Location())}
	ctx := context.Background()
	fixtures, err := src.Deadlines(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if err := src.DeleteDeadline(ctx, fixture.ID); err != nil {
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
	return a, b, ui.NewTester(view, float32(width), float32(height)), src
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
			if _, err := src.CreateDeadline(ctx, client.Deadline{ID: "test-event", ProjectID: "test-project", Title: "Due today", DeadlineAt: src.deadline}); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			// The default grid (SPEC §2): the Secretary Bot, what needs you,
			// what runs, quota, the plan; no "Open full page" anywhere (a
			// click on a widget goes to its page). The phone's quota is 1×1:
			// only the tightest window (the week's 60% left); the computer's
			// shows the 5 hours' 80% too.
			domainTexts(t, tt, "Needs you", "Review this request", "Running", "Running helper", "Quota", "60%", "Plan", "Edit")
			if !phone {
				domainTexts(t, tt, "Secretary Bot") // not in a phone's default since 0.0.23
			}
			if phone {
				// The computer's Plan is one row high: its next item only.
				domainTexts(t, tt, "Due today")
			}
			for _, gone := range []string{"Open full page", "Bots online", "Machines · "} {
				if tt.HasText(gone) {
					t.Errorf("%q is still there", gone)
				}
			}
			if !phone {
				domainTexts(t, tt, "Organization", "Where requests go", "80%")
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
	// Edit mode: its bar; Done leaves it; nothing was stored.
	domainClick(t, tt, "Edit")
	domainTexts(t, tt, "Add widget", "Reset to default", "Done")
	domainClick(t, tt, "Done")
	if tt.HasText("Add widget") || b.Settings().Overview != nil {
		t.Fatalf("after Done: edit bar shown %v, layout %+v", tt.HasText("Add widget"), b.Settings().Overview)
	}
	// Removing a widget stores the computer's side only.
	domainClick(t, tt, "Edit", "Remove")
	o := b.Settings().Overview
	if o == nil || len(o.Desk) != 7 || o.Phone != nil {
		t.Fatalf("after Remove: %+v", o)
	}
	// Reset puts the default back.
	domainClick(t, tt, "Reset to default")
	if o := b.Settings().Overview; o == nil || len(o.Desk) != 8 {
		t.Fatalf("after Reset: %+v", o)
	}
	// The gallery adds a widget at the first free place.
	domainClick(t, tt, "Add widget", "Board columns", "Add to Overview")
	if o := b.Settings().Overview; o == nil || len(o.Desk) != 9 || o.Desk[len(o.Desk)-1].Kind != "boardcols" && !hasKind(o.Desk, "boardcols") {
		t.Fatalf("after Add: %+v", o)
	}
	domainClick(t, tt, "Done")
	// The project's memory opens from the project's menu, whatever the
	// Overview shows.
	var proj client.Project
	for _, p := range a.Workspace().Projects {
		if p.ID == "test-project" {
			proj = p
		}
	}
	a.OpenProjectMemory(proj)
	settle(tt)
	domainTexts(t, tt, "Project memory", ".paddock/MEMORY.md")
	domainClick(t, tt, ".paddock/MEMORY.md")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("# Updated")
	domainClick(t, tt, "Save")
	memory, err := src.ProjectMemory(ctx, "test-project")
	if err != nil || memory.Content != "# Updated" {
		t.Fatalf("memory after save = %+v, %v", memory, err)
	}
	a.OpenProjectMemory(proj)
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if tt.HasText("Project memory") {
		t.Fatal("Escape left project memory open")
	}
}

func hasKind(l []grid.Placement, kind string) bool {
	for _, p := range l {
		if p.Kind == kind {
			return true
		}
	}
	return false
}

// /plan?new=1 opens the plan's drawer on a new plan; a deadline made
// there shows on the calendar, opens in the drawer, and is edited, marked
// done and deleted there.
func TestDomainFiveSchedule(t *testing.T) {
	a, _, tt, src := domainFive(t, "/plan?new=1", false)
	settle(tt)
	if a.Router.Path() != "/plan" {
		t.Fatalf("/plan?new=1 led to %s", a.Router.Path())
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
	events, err := src.Deadlines(ctx, "")
	if err != nil || len(events) != 1 || events[0].AutoApprove || !events[0].DeadlineAt.Equal(due) || events[0].Title != "Example deadline" {
		t.Fatalf("events after create = %+v, %v", events, err)
	}
	domainClick(t, tt, "14:00 Due: Example deadline")
	domainTexts(t, tt, "Example deadline", "Deadline", "Pending", "Mark done", "Delete…")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.Router.Path() != "/plan" || tt.HasText("Mark done") {
		t.Fatalf("Escape left the event open at %s", a.Router.Path())
	}
	domainClick(t, tt, "14:00 Due: Example deadline", "Title")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Revised deadline")
	domainClick(t, tt, "Save", "14:00 Due: Revised deadline", "Mark done")
	events, err = src.Deadlines(ctx, "")
	if err != nil || len(events) != 1 || events[0].Title != "Revised deadline" || events[0].Status != "done" {
		t.Fatalf("events after edit and completion = %+v, %v", events, err)
	}
	domainClick(t, tt, "14:00 Due: Revised deadline", "Delete…", "Delete")
	events, err = src.Deadlines(ctx, "")
	if err != nil || len(events) != 0 || a.Router.Path() != "/plan" {
		t.Fatalf("events after delete = %+v, %v, path %s", events, err, a.Router.Path())
	}
}

func TestDomainFiveStartAndSidebar(t *testing.T) {
	_, b, tt, _ := domainFive(t, "/settings", false)
	settle(tt)
	for _, label := range []string{"Overview", "Plan", "Team board", "Deliverables", "Quotas", "Extensions", "Devices", "Agent programs", "Projects"} {
		domainTexts(t, tt, label)
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "Use Overview as home page"); ok {
		t.Fatal("Settings still offers the start page choice: the Overview is always the start page")
	}
	for _, pair := range [][2]string{{"", "/home"}, {"/board", "/board"}} {
		a := nui.New(b, nui.Options{Start: pair[0], Sync: true})
		if got := a.Router.Path(); got != pair[1] {
			t.Errorf("start %q opened %q, want %q", pair[0], got, pair[1])
		}
		a.Close()
	}
}
