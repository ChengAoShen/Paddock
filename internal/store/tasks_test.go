package store

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// pre16 makes a store as it was before migration 16 (and 17, 18): a task
// record per team (tasks), the acceptance in kv.
func pre16(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`DROP INDEX teams_task; ALTER TABLE teams DROP COLUMN project_id; ALTER TABLE teams DROP COLUMN title;
		ALTER TABLE teams DROP COLUMN description; ALTER TABLE teams DROP COLUMN branch; ALTER TABLE teams DROP COLUMN accepted;
		ALTER TABLE messages DROP COLUMN body; DROP INDEX bus_from_team; ALTER TABLE bus_messages DROP COLUMN from_team;
		PRAGMA user_version = 15`); err != nil {
		t.Fatal(err)
	}
}

// Migration 16 moves a task's fields and the acceptance onto its team:
// the task reads the same, by its old id or the team's, and the state's
// inputs (the lead's outcome, the acceptance) are the record's.
func TestTaskTeamOneRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.ProjectFor("/repo/a")
	pre16(t, s)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, q := range []string{
		`INSERT INTO tasks(id, project_id, title, description, status, branch, created, updated, event_id) VALUES('k_1', '` + p.ID + `', 'Fix it', 'the bug', 'done', 'paddock/x', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'ev1')`,
		`INSERT INTO teams(id, task_id, name, template, lead_session, status, settings, created, updated) VALUES('t_1', 'k_1', 'Fix', 'single', 'l', 'done', '{}', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO teams(id, task_id, name, template, lead_session, status, settings, created, updated) VALUES('t_2', NULL, 'Bare', 'single', '', 'active', '{}', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO kv(key, value) VALUES('accepted/t_1', '` + at.Format(time.RFC3339) + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, id := range []string{"k_1", "t_1"} {
		task, err := s.Task(id)
		if err != nil || task.ID != "k_1" || task.Title != "Fix it" || task.Project != p.ID || task.Description != "the bug" ||
			task.Branch != "paddock/x" || task.Status != "done" {
			t.Errorf("Task(%s) = %+v %v", id, task, err)
		}
	}
	tm, _ := s.Team("t_1")
	if !tm.Accepted.Equal(at) || s.DeadlineIDOfTeam("t_1") != "ev1" {
		t.Errorf("team %+v event %q", tm, s.DeadlineIDOfTeam("t_1"))
	}
	if _, err := s.GetKV("accepted/t_1"); err == nil {
		t.Error("kv accepted/ kept")
	}
	bare, err := s.Task("t_2")
	if err != nil || bare.ID != "t_2" || bare.Title != "Bare" || bare.Status != "running" {
		t.Errorf("a team with no task record: %+v %v", bare, err)
	}
	if ts, _ := s.Tasks(p.ID); len(ts) != 1 || ts[0].ID != "k_1" {
		t.Errorf("tasks of the project %+v", ts)
	}
	// a team made now is its own task
	n, _ := s.CreateTeam(Team{Title: "New", Project: p.ID})
	if task, err := s.Task(n.ID); err != nil || task.ID != n.ID || task.Title != "New" {
		t.Errorf("new %+v %v", task, err)
	}
}

// PADDOCK_SEATS_DB=<a copy of a real paddock.db>: every team's task reads
// the same after migration 16, by its old id; the acceptance moves.
func TestTaskTeamRealDB(t *testing.T) {
	src := os.Getenv("PADDOCK_SEATS_DB")
	if src == "" {
		t.Skip("PADDOCK_SEATS_DB not set")
	}
	path := filepath.Join(t.TempDir(), "p.db")
	in, _ := os.Open(src)
	out, _ := os.Create(path)
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	in.Close()
	out.Close()
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	type was struct{ task, title, project, branch, accepted string }
	old := map[string]was{}
	rows, err := raw.Query(`SELECT t.id, COALESCE(t.task_id, ''), COALESCE(k.title, ''), COALESCE(k.project_id, ''), COALESCE(k.branch, ''),
		COALESCE((SELECT value FROM kv WHERE key = 'accepted/' || t.id), '') FROM teams t LEFT JOIN tasks k ON k.id = t.task_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		var w was
		_ = rows.Scan(&id, &w.task, &w.title, &w.project, &w.branch, &w.accepted)
		old[id] = w
	}
	rows.Close()
	raw.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, w := range old {
		tm, err := s.Team(id)
		if err != nil {
			t.Fatal(err)
		}
		task := TaskOf(tm)
		if w.task != "" && task.ID != w.task || w.title != "" && task.Title != w.title || task.Project != w.project || task.Branch != w.branch {
			t.Errorf("%s: %+v, was %+v", id, task, w)
		}
		if (w.accepted != "") != !tm.Accepted.IsZero() {
			t.Errorf("%s accepted %v, was %q", id, tm.Accepted, w.accepted)
		}
		if w.task != "" {
			if byOld, err := s.TeamOfTask(w.task); err != nil || byOld.ID != id {
				t.Errorf("old id %s finds %+v %v", w.task, byOld, err)
			}
		}
	}
	t.Logf("%d teams", len(old))
}
