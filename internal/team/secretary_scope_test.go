package team

import (
	"strings"
	"testing"
)

// The secretary sees everything: a registered project with no sessions is
// in overview; a deleted session is in neither overview nor target lookup.
func TestSecretaryScope(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session

	empty, err := e.h.db.ProjectFor("/tmp/paddock-empty-project")
	if err != nil {
		t.Fatal(err)
	}
	ov := e.call(t, sec, "overview", nil)
	if !strings.Contains(ov.Content[0].Text, empty.Repo) || !strings.Contains(ov.Content[0].Text, w.ID) {
		t.Fatalf("overview misses the empty project or the worker: %s", ov.Content[0].Text)
	}

	if err := e.h.db.SoftDelete([]string{w.ID}); err != nil {
		t.Fatal(err)
	}
	ov = e.call(t, sec, "overview", nil)
	if strings.Contains(ov.Content[0].Text, w.ID) {
		t.Fatalf("a deleted session is in overview: %s", ov.Content[0].Text)
	}
	if r := e.call(t, sec, "session_summary", map[string]string{"session": w.ID}); !r.IsError {
		t.Fatal("a deleted session is a target")
	}
}

// Archived: off the overview, still addressable. Deleted (above): neither.
func TestSecretaryScopeArchived(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	if err := e.h.db.SetArchived([]string{w.ID}, true); err != nil {
		t.Fatal(err)
	}
	if ov := e.call(t, sec, "overview", nil); strings.Contains(ov.Content[0].Text, w.ID) {
		t.Fatalf("an archived session is in overview: %s", ov.Content[0].Text)
	}
	if r := e.call(t, sec, "session_summary", map[string]string{"session": w.ID}); r.IsError {
		t.Fatalf("an archived session does not resolve: %s", r.Content[0].Text)
	}
}
