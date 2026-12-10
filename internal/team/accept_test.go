package team

import (
	"net/http"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
)

// The person accepts a finished task (POST /v1/tasks/{id}/accept): the
// team's status says when; undo takes it back; new work in the team (a
// message to its lead) reopens it by itself.
func TestAcceptTask(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Accept", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)
	status := func() TeamStatus {
		t.Helper()
		var out TeamStatus
		e.get(t, "/v1/teams/"+ts.ID, &out)
		return out
	}
	if status().Accepted != nil {
		t.Fatal("accepted before anyone accepted it")
	}
	if code, body := e.postStatus(t, "/v1/tasks/"+ts.ID+"/accept", struct{}{}); code != http.StatusOK {
		t.Fatalf("accept: %d %s", code, body)
	}
	if status().Accepted == nil {
		t.Fatal("not accepted after POST accept")
	}
	// By the store task's id too.
	if code, _ := e.postStatus(t, "/v1/tasks/"+ts.Task+"/accept/undo", struct{}{}); code != http.StatusOK || status().Accepted != nil {
		t.Fatalf("undo: %d, %+v", code, status().Accepted)
	}
	if code, _ := e.postStatus(t, "/v1/tasks/nope/accept", struct{}{}); code == http.StatusOK {
		t.Fatal("accepted a task that does not exist")
	}

	e.postStatus(t, "/v1/tasks/"+ts.ID+"/accept", struct{}{})
	time.Sleep(1100 * time.Millisecond) // the flag's time is to the second
	if _, err := e.h.HumanSend(ts.ID, ts.Lead, "one more thing", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reopened by new work", 10*time.Second, func() bool { return status().Accepted == nil })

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
