package secretary

import (
	"paddock/internal/team"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
)

// The secretary sees everything: a registered project with no sessions is
// in overview; a deleted session is in neither overview nor target lookup.
func TestSecretaryScope(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session

	empty, err := e.h.Store().ProjectFor("/tmp/paddock-empty-project")
	if err != nil {
		t.Fatal(err)
	}
	ov := e.call(t, sec, "overview", nil)
	if !strings.Contains(ov.Content[0].Text, empty.Repo) || !strings.Contains(ov.Content[0].Text, w.ID) {
		t.Fatalf("overview misses the empty project or the worker: %s", ov.Content[0].Text)
	}

	if err := e.h.Store().SoftDelete([]string{w.ID}); err != nil {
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
	if err := e.h.Store().SetArchived([]string{w.ID}, true); err != nil {
		t.Fatal(err)
	}
	if ov := e.call(t, sec, "overview", nil); strings.Contains(ov.Content[0].Text, w.ID) {
		t.Fatalf("an archived session is in overview: %s", ov.Content[0].Text)
	}
	if r := e.call(t, sec, "session_summary", map[string]string{"session": w.ID}); r.IsError {
		t.Fatalf("an archived session does not resolve: %s", r.Content[0].Text)
	}
}

// The read tools beyond overview: teams with their members, the Needs-You
// queue, the quota pool, deliverables and devices.
func TestSecretaryReadTools(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	lead := acptest.Script(
		acptest.Step{Write: "notes.md", Content: "# Notes\n"},
		acptest.Step{Tool: "present", Args: args(map[string]string{"path": "notes.md", "title": "Release notes"})},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "blocked", "summary": "need the signing key"})},
	)
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Ship the notes", Description: lead, Dir: repo, Template: team.TemplateLead,
		Lead: team.MemberSpec{Agent: "fake"}, AutoApprove: true}, &ts)
	waitFor(t, "the lead's report", 60*time.Second, func() bool {
		x, _ := e.h.Store().Session(ts.Lead)
		return x.ReportStatus == "blocked"
	})
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	text := func(tool string, a any) string {
		r := e.call(t, sec, tool, a)
		if r.IsError {
			t.Fatalf("%s: %s", tool, r.Content[0].Text)
		}
		return r.Content[0].Text
	}
	if s := text("list_teams", nil); !strings.Contains(s, "Ship the notes") || !strings.Contains(s, ts.Lead) || !strings.Contains(s, "need the signing key") {
		t.Fatalf("list_teams: %s", s)
	}
	if s := text("list_teams", map[string]string{"team": ts.ID}); !strings.Contains(s, ts.Lead) {
		t.Fatalf("list_teams of one: %s", s)
	}
	if s := text("attention", nil); !strings.Contains(s, "blocked:"+ts.Lead) {
		t.Fatalf("attention: %s", s)
	}
	if s := text("quotas", nil); !strings.Contains(s, "billing_kind") {
		t.Fatalf("quotas: %s", s)
	}
	if s := text("list_deliverables", map[string]string{"team": ts.ID}); !strings.Contains(s, "Release notes") {
		t.Fatalf("list_deliverables: %s", s)
	}
	if r := e.call(t, sec, "list_deliverables", map[string]string{"team": "no such team"}); !r.IsError {
		t.Fatal("an unknown team is not an error")
	}
	if s := text("devices", nil); !strings.Contains(s, ts.Lead) || strings.Contains(s, sec) {
		t.Fatalf("devices: %s", s)
	}
	if s := text("overview", nil); !strings.Contains(s, `"kind": "team lead"`) || !strings.Contains(s, `"teams": 1`) {
		t.Fatalf("overview: %s", s)
	}
}
