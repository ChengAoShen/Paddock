package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A goal's check goes with its set request (only there), comes back in the
// goal event, and the sample keeps it.
func TestGoalCheck(t *testing.T) {
	var bodies []map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/{id}/goal", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL, Name: "hubbox"})
	defer l.Close()
	ctx := context.Background()
	if err := l.ControlGoal(ctx, "s1", GoalSet, "tests pass", " go test ./... "); err != nil {
		t.Fatal(err)
	}
	if err := l.ControlGoal(ctx, "s1", GoalPause, "", "ignored"); err != nil {
		t.Fatal(err)
	}
	if err := l.ControlGoal(ctx, "s1", GoalSet, "no check"); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 3 || bodies[0]["check"] != "go test ./..." || bodies[0]["objective"] != "tests pass" || bodies[1]["check"] != "" || bodies[2]["check"] != "" {
		t.Errorf("bodies %v", bodies)
	}

	f := newFolder()
	f.event("goal", map[string]any{"objective": "tests pass", "by": "paddock", "state": "paused", "reason": "check", "note": "exited 1: FAIL",
		"check": "go test ./...", "checks": 2})
	if g := f.c.goal; g == nil || g.Check != "go test ./..." || g.Checks != 2 || g.Reason != GoalReasonCheck || !g.Active() {
		t.Errorf("goal %+v", g)
	}
	f.event("goal", map[string]any{"objective": "tests pass", "by": "paddock", "state": "running", "check": "go test ./...", "checking": true})
	if g := f.c.goal; !g.Checking {
		t.Errorf("checking %+v", g)
	}

	m := NewMock(false)
	if err := m.ControlGoal(ctx, "a-flaky", GoalSet, "fix it", "make test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Session(ctx, "a-flaky"); d.Goal == nil || d.Goal.Check != "make test" {
		t.Errorf("sample goal %+v", d.Goal)
	}
}
