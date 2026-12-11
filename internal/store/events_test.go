package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestEventsCRUDAndEventIDPropagation(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	proj, err := s.ProjectFor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)

	ev1, err := s.CreateEvent(Event{
		ProjectID:       proj.ID,
		Title:           "Weekly slides",
		DeliverableSpec: "slides.pdf",
		Materials:       []string{"notes.md"},
		DeadlineAt:      now.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev1.ID == "" || ev1.BufferMinutes != 60 || ev1.StartPolicy != EventStartBeforeDeadline {
		t.Fatalf("unexpected defaults: %+v", ev1)
	}

	ev2, err := s.CreateEvent(Event{
		ProjectID:  proj.ID,
		Title:      "Urgent report",
		DeadlineAt: now.Add(6 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	list, err := s.ListEvents(EventFilter{ProjectID: proj.ID})
	if err != nil || len(list) != 2 || list[0].ID != ev2.ID || list[1].ID != ev1.ID {
		t.Fatalf("ordered list: %+v %v", list, err)
	}

	// Propagate event_id onto task, team, and deliverable.
	task, err := s.CreateTask(Task{ID: "t1", Project: proj.ID, Title: "Slides"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTeam(Team{ID: "tm1", Task: task.ID, Name: "Slides"}); err != nil {
		t.Fatal(err)
	}
	dlv, _, err := s.AddDeliverable(Deliverable{Team: "tm1", Session: "s1", Path: "/tmp/slides.pdf", Title: "Slides"}, Version{Hash: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BindEvent(ev1.ID, task.ID, "tm1"); err != nil {
		t.Fatal(err)
	}
	if got := s.EventIDOfTeam("tm1"); got != ev1.ID {
		t.Fatalf("team event_id = %q, want %q", got, ev1.ID)
	}
	if got, err := s.EventIDOfDeliverable(dlv.ID); err != nil || got != ev1.ID {
		t.Fatalf("deliverable event_id = %q %v, want %q", got, err, ev1.ID)
	}

	// Reassign deliverable manually to ev2.
	if err := s.SetDeliverableEvent(dlv.ID, ev2.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.EventIDOfDeliverable(dlv.ID); got != ev2.ID {
		t.Fatalf("reassigned deliverable event_id = %q, want %q", got, ev2.ID)
	}

	// Update and delete.
	upd, err := s.UpdateEvent(ev1.ID, func(e *Event) {
		e.Status = EventRunning
		e.TeamID = "tm1"
	})
	if err != nil || upd.Status != EventRunning || upd.TeamID != "tm1" {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if err := s.DeleteEvent(ev2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Event(ev2.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
