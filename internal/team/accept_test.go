package team

import (
	"net/http"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// There is no acceptance since 0.0.23, but a 0.0.22 phone App still sends
// POST /v1/tasks/{id}/accept, /accept/undo and /v1/reports/{id}/accept:
// each answers OK and changes nothing (the accepted column 0.0.22 left
// stays as it is, a running deadline is not finished).
func TestOldAcceptDoesNothing(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Accept", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)
	ev, err := e.h.db.CreateDeadline(store.Deadline{Title: "due", StartPolicy: "now", DeadlineAt: time.Now().Add(4 * time.Hour),
		Status: store.DeadlineRunning, TeamID: ts.ID, TaskID: ts.ID, SessionID: ts.Lead})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Truncate(time.Second).Add(-time.Hour) // as 0.0.22 left it
	if _, err := e.h.db.UpdateTeam(ts.ID, func(x *store.Team) { x.Accepted = old }); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/tasks/" + ts.ID + "/accept", "/v1/tasks/" + ts.ID + "/accept/undo", "/v1/tasks/nope/accept", "/v1/reports/t1/accept", "/v1/reports/nope/accept"} {
		if code, body := e.postStatus(t, path, struct{}{}); code != http.StatusOK {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if tm, err := e.h.db.Team(ts.ID); err != nil || !tm.Accepted.Equal(old) {
		t.Errorf("accepted column changed: %v %v", tm.Accepted, err)
	}
	if got, err := e.h.db.Deadline(ev.ID); err != nil || got.Status != store.DeadlineRunning {
		t.Errorf("deadline %+v %v", got.Status, err)
	}
	// New work does not clear it either (it is not read).
	if _, err := e.h.HumanSend(ts.ID, ts.Lead, "one more thing", nil); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 2)
	if tm, _ := e.h.db.Team(ts.ID); !tm.Accepted.Equal(old) {
		t.Errorf("new work cleared the accepted column: %v", tm.Accepted)
	}

	// Its session's status history (agentd history.go) has its working
	// and idle stretches.
	meta, err := e.m.Session(ts.Lead)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, h := range meta.History {
		seen[h.S] = true
	}
	if !seen[agentd.StatusRunning] || !seen[agentd.StatusIdle] {
		t.Fatalf("history %+v", meta.History)
	}
}
