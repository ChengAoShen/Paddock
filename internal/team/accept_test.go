package team

import (
	"net/http"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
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
	// By its task's id too (the team's own since 0.0.22).
	if code, _ := e.postStatus(t, "/v1/tasks/"+ts.TaskInfo.ID+"/accept/undo", struct{}{}); code != http.StatusOK || status().Accepted != nil {
		t.Fatalf("undo: %d, %+v", code, status().Accepted)
	}
	if code, _ := e.postStatus(t, "/v1/tasks/nope/accept", struct{}{}); code == http.StatusOK {
		t.Fatal("accepted a task that does not exist")
	}

	// Accepted a moment ago (the flag's time is to the second: a new
	// event in the same second would not count as after it).
	if _, err := e.h.db.UpdateTeam(ts.ID, func(x *store.Team) { x.Accepted = time.Now().UTC().Truncate(time.Second).Add(-time.Second) }); err != nil {
		t.Fatal(err)
	}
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

// A deadline given with a new task is a running plan event bound to the
// task (newmenu's bindDeadline: team and task the board's task id): when
// the person accepts the task, the event is done. One already over is
// left alone; another team's is not touched.
func TestAcceptFinishesPlanEvent(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Due", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)
	due := time.Now().Add(4 * time.Hour)
	mk := func(title, team, status string) string {
		t.Helper()
		ev, err := e.h.db.CreateDeadline(store.Deadline{Title: title, StartPolicy: "now", DeadlineAt: due, Status: status, TeamID: team, TaskID: team, SessionID: ts.Lead})
		if err != nil {
			t.Fatal(err)
		}
		return ev.ID
	}
	mine, other, canceled := mk("mine", ts.ID, store.DeadlineRunning), mk("other", "tm-other", store.DeadlineRunning), mk("canceled", ts.ID, store.DeadlineCanceled)
	if code, body := e.postStatus(t, "/v1/tasks/"+ts.ID+"/accept", struct{}{}); code != http.StatusOK {
		t.Fatalf("accept: %d %s", code, body)
	}
	for id, want := range map[string]string{mine: store.DeadlineDone, other: store.DeadlineRunning, canceled: store.DeadlineCanceled} {
		ev, err := e.h.db.Deadline(id)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Status != want {
			t.Errorf("%s: %s, want %s", ev.Title, ev.Status, want)
		}
	}
}
