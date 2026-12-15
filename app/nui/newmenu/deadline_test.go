package newmenu

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// A deadline given in New conversation becomes a plan event bound to the
// task it started (its team, task and lead), running: the plan follows it
// and starts nothing for it. A bad deadline stops the start and says so.
func TestNewTaskDeadline(t *testing.T) {
	a, r := recApp(t)
	w := a.Workspace()
	dir, prog := DefaultProject(w), DefaultMember(w, "").Program
	if _, err := plan(a, w, dir, prog, "x", &more{due: "tomorrow"}); err == nil {
		t.Fatal("a deadline that does not read was taken")
	}
	zone := client.ZoneOr(w, "")
	at := time.Now().Add(26 * time.Hour).Truncate(time.Minute)
	x := &more{due: at.In(nui.ZoneLoc(zone)).Format(deadlineLayout)}
	l, err := plan(a, w, dir, prog, "Ship the pricing page\nwith tests", x)
	if err != nil || l.deadline == nil {
		t.Fatalf("plan %+v %v", l.deadline, err)
	}
	var lead string
	l.Start(a, func(id string, err error) {
		if err != nil {
			t.Fatal(err)
		}
		lead = id
	})
	evs, err := r.Mock.Deadlines(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	var ev client.Deadline
	for _, e := range evs {
		if e.Title == "Ship the pricing page" {
			ev = e
		}
	}
	if ev.ID == "" || ev.TaskID == "" || ev.TeamID != ev.TaskID || ev.SessionID != lead || ev.Status != "running" || !ev.DeadlineAt.Equal(at.UTC()) {
		t.Fatalf("event %+v (lead %s) among %d", ev, lead, len(evs))
	}
	a.Refresh()
	if got, ok := client.DeadlineOf(a.Workspace(), ev.TaskID); !ok || got.ID != ev.ID {
		t.Fatalf("DeadlineOf %+v %v", got, ok)
	}
}
