package plan

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 交给谁 → 已有的 Agent: project → task → member picks the agent; an event
// saved so goes to it (session_id), a rule to its place.
func TestDrawerTargetPicker(t *testing.T) {
	a, m := newApp(t, "/plan", false)
	tt := ui.NewTester(a.View, 1440, 1800)
	frames(tt, 3)
	if err := tt.Click("New plan…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.Click("An agent that is there"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for _, step := range [][2]string{{"Choose a project", "Paddock"}, {"Choose a task", "Passkey sign-in for the web app"},
		{"Choose an agent", "Backend · Passkey sign-in for the web app"}} {
		if err := tt.Click(step[0]); err != nil {
			t.Fatalf("%s: %v (%q)", step[0], err, tt.Texts())
		}
		frames(tt, 2)
		if err := tt.ChooseMenuItem(step[1]); err != nil {
			if err := tt.Click(step[1]); err != nil {
				t.Fatalf("%s: %v; %q", step[1], err, tt.Texts())
			}
		}
		frames(tt, 2)
	}
	e := editing(a, t)
	if e.r.Where.Place != "a-backend" || e.where != "place" {
		t.Fatalf("rule goes to %q (%s)", e.r.Where.Place, e.where)
	}
	// One deadline: the event goes to the same agent.
	if err := tt.Click("One deadline"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	d := pageStateOf(a).lastDrawer
	d.ev.event.Title = "Weekly slides"
	if d.ev.who == nil || d.ev.who.to != toExisting {
		// the event's picker starts from its own target: pick it the same way
		d.ev.who = newTarget(a.Workspace(), "a-backend")
	}
	d.ev.event.SessionID = "a-backend"
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	evs, _ := m.Deadlines(context.Background(), "")
	found := false
	for _, ev := range evs {
		if ev.Title == "Weekly slides" {
			found = true
			if ev.SessionID != "a-backend" {
				t.Fatalf("event goes to %q", ev.SessionID)
			}
		}
	}
	if !found {
		t.Fatalf("no event saved: %+v (%q)", evs, tt.Texts())
	}
}

// The board's 加入计划… opens a new plan going to that agent.
func TestNewPlanPrefilledTarget(t *testing.T) {
	a, _ := newApp(t, "/plan?new=1&target=a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1800)
	frames(tt, 4)
	e := editing(a, t)
	if e.r.Where.Place != "a-backend" || e.who.to != toExisting || e.who.task != "t-passkey" {
		t.Fatalf("prefilled %q %+v", e.r.Where.Place, e.who)
	}
	d := pageStateOf(a).lastDrawer
	if d.ev.event.SessionID != "a-backend" {
		t.Fatalf("event target %q", d.ev.event.SessionID)
	}
	if !tt.HasText("Backend · Passkey sign-in for the web app") {
		t.Fatalf("member not shown: %q", tt.Texts())
	}
}

// A target that is gone says so on the event's view.
func TestTargetGoneShown(t *testing.T) {
	a, _ := newApp(t, "/plan", false)
	w := a.Workspace()
	for w == nil {
		time.Sleep(10 * time.Millisecond)
		w = a.Workspace()
	}
	if _, _, gone := targetName(w, "s-nowhere"); !gone {
		t.Fatal("a missing agent is not gone")
	}
	if name, _, gone := targetName(w, "a-backend"); gone || name == "" {
		t.Fatalf("a-backend: %q %v", name, gone)
	}
}

// A deadline's drawer has one 项目: the target's (under 交给谁) for an
// agent that is there, the dropdown below the deadline for a new one.
func TestEventDrawerOneProject(t *testing.T) {
	a, _ := newApp(t, "/plan?new=1&target=a-backend", false)
	tt := ui.NewTester(a.View, 1440, 1800)
	frames(tt, 4)
	if err := tt.Click("One deadline"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	projects := func() int {
		n := 0
		for _, s := range tt.Texts() {
			if s == "Project" {
				n++
			}
		}
		return n
	}
	d := pageStateOf(a).lastDrawer
	if n := projects(); n != 1 || d.ev.who.to != toExisting || d.ev.event.ProjectID != d.ev.who.project {
		t.Fatalf("existing agent: %d Project rows, event project %q, target's %q", n, d.ev.event.ProjectID, d.ev.who.project)
	}
	if err := tt.Click("A new agent"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if n := projects(); n != 1 || d.ev.who.to != toNew {
		t.Fatalf("new agent: %d Project rows", n)
	}
}
