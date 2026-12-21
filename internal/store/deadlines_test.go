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

	ev1, err := s.CreateDeadline(Deadline{
		ProjectID:       proj.ID,
		Title:           "Weekly slides",
		DeliverableSpec: "slides.pdf",
		Materials:       []string{"notes.md"},
		DeadlineAt:      now.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev1.ID == "" || ev1.BufferMinutes != 60 || ev1.StartPolicy != StartBeforeDeadline {
		t.Fatalf("unexpected defaults: %+v", ev1)
	}

	ev2, err := s.CreateDeadline(Deadline{
		ProjectID:  proj.ID,
		Title:      "Urgent report",
		DeadlineAt: now.Add(6 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	list, err := s.Deadlines(DeadlineFilter{ProjectID: proj.ID})
	if err != nil || len(list) != 2 || list[0].ID != ev2.ID || list[1].ID != ev1.ID {
		t.Fatalf("ordered list: %+v %v", list, err)
	}

	// Propagate event_id onto task, team, and deliverable.
	if _, err := s.CreateTeam(Team{ID: "tm1", Project: proj.ID, Title: "Slides", Name: "Slides"}); err != nil {
		t.Fatal(err)
	}
	dlv, _, err := s.AddDeliverable(Deliverable{Team: "tm1", Session: "s1", Path: "/tmp/slides.pdf", Title: "Slides"}, Version{Hash: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BindDeadline(ev1.ID, "tm1", "tm1"); err != nil {
		t.Fatal(err)
	}
	if got := s.DeadlineIDOfTeam("tm1"); got != ev1.ID {
		t.Fatalf("team event_id = %q, want %q", got, ev1.ID)
	}
	if got, err := s.DeadlineIDOfDeliverable(dlv.ID); err != nil || got != ev1.ID {
		t.Fatalf("deliverable event_id = %q %v, want %q", got, err, ev1.ID)
	}

	// Reassign deliverable manually to ev2.
	if err := s.SetDeliverableDeadline(dlv.ID, ev2.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.DeadlineIDOfDeliverable(dlv.ID); got != ev2.ID {
		t.Fatalf("reassigned deliverable event_id = %q, want %q", got, ev2.ID)
	}

	// Update and delete.
	upd, err := s.UpdateDeadline(ev1.ID, func(e *Deadline) {
		e.Status = DeadlineRunning
		e.TeamID = "tm1"
	})
	if err != nil || upd.Status != DeadlineRunning || upd.TeamID != "tm1" {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if err := s.DeleteDeadline(ev2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deadline(ev2.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

// A store from before 0.0.21 (migration 9) keeps its events: they read
// with no target agent (a new agent, as before).
func TestEventsMigrationFromV9(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := s.CreateDeadline(Deadline{Title: "Old plan", DeadlineAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"session_id", "run_id", "fired_at", "error"} {
		if _, err := s.db.Exec(`ALTER TABLE events DROP COLUMN ` + c); err != nil {
			t.Fatal(err)
		}
	}
	// Migration 10 (usage cache writes) came in the same release; undo it
	// too, so the store really is a v9 one.
	if _, err := s.db.Exec(`ALTER TABLE usage DROP COLUMN cache_write_tokens`); err != nil {
		t.Fatal(err)
	}
	// and 12 (tasks and reports), of 0.0.22
	if _, err := s.db.Exec(`DROP TABLE delegations`); err != nil {
		t.Fatal(err)
	}
	// and 15 (seats), 16 (a task and its team one record), 17 (packed
	// messages) and 18 (a bus message's sender's team)
	if _, err := s.db.Exec(`DROP TABLE seats; DROP INDEX sessions_seat; ALTER TABLE sessions DROP COLUMN seat_id;
		DROP INDEX teams_task; ALTER TABLE teams DROP COLUMN project_id; ALTER TABLE teams DROP COLUMN title;
		ALTER TABLE teams DROP COLUMN description; ALTER TABLE teams DROP COLUMN branch; ALTER TABLE teams DROP COLUMN accepted;
		ALTER TABLE messages DROP COLUMN body; DROP INDEX bus_from_team; ALTER TABLE bus_messages DROP COLUMN from_team`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`PRAGMA user_version = 9`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Version() != len(migrations) {
		t.Fatalf("version %d", s.Version())
	}
	got, err := s.Deadline(ev.ID)
	if err != nil || got.Title != "Old plan" || got.SessionID != "" || got.Status != DeadlinePending {
		t.Fatalf("old event: %+v %v", got, err)
	}
}

// Only one of several claims of a due event wins.
func TestClaimEventOneWinner(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ev, _ := s.CreateDeadline(Deadline{Title: "Due", SessionID: "s1"})
	wins := make(chan bool, 8)
	for range 8 {
		go func() {
			_, ok, _ := s.ClaimDeadline(ev.ID, time.Now())
			wins <- ok
		}()
	}
	n := 0
	for range 8 {
		if <-wins {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d claims won, want 1", n)
	}
	got, _ := s.Deadline(ev.ID)
	if got.Status != DeadlineRunning || got.FiredAt.IsZero() || got.SessionID != "s1" {
		t.Fatalf("claimed: %+v", got)
	}
	got, _ = s.FinishDeadline(ev.ID, DeadlineFailed, "", ErrTargetGone.Error())
	if got.Failures != 1 || got.Error != "目标 Agent 已不存在" {
		t.Fatalf("finished: %+v", got)
	}
}
