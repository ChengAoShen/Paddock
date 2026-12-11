package team

import (
	"context"
	"testing"
	"time"

	"paddock/internal/agentd"
)

// A member whose agent died stays in its team, disconnected, and its
// work is handed to another agent from there: the old session is the
// history, the new one the lead.
func TestHandoffFromDisconnected(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: t.TempDir(), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	old := ts.Lead
	e.idle(t, old, 0)
	if err := e.m.Prompt(ctx, old, agentd.PromptRequest{Text: "die connection reset by peer"}); err != nil {
		t.Fatal(err)
	}
	var meta agentd.Meta
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		meta, _ = e.m.Session(old)
		if meta.Status == agentd.StatusExited && meta.Outage != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %+v; want it exited with an outage", meta)
		}
	}
	if meta.Outage.Kind != agentd.OutageDisconnected || meta.Outage.Resume == "" {
		t.Fatalf("outage %+v", meta.Outage)
	}
	e.get(t, "/v1/teams/"+ts.ID, &ts)
	if ts.Lead != old {
		t.Fatalf("team lead %q; the disconnected %s left its place", ts.Lead, old)
	}

	var hr OpResult
	e.post(t, "/v1/sessions/"+old+"/handoff", HandoffRequest{Agent: "fake2", How: "history"}, &hr)
	e.idle(t, hr.Session, 0)
	e.get(t, "/v1/teams/"+ts.ID, &ts)
	if ts.Lead != hr.Session {
		t.Fatalf("team lead %q; want the successor %s", ts.Lead, hr.Session)
	}
	if o, _ := e.h.db.Session(old); o.Status != "handed_off" || o.Parent != hr.Session {
		t.Fatalf("old row %+v", o)
	}
}
