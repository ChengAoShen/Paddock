package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
)

// paddock goal set|pause|show talks to the running agentd: the set carries
// the objective, the check and the rounds; show prints the goal.
func TestGoalCommand(t *testing.T) {
	var got []agentd.GoalRequest
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/s1/goal", func(w http.ResponseWriter, r *http.Request) {
		var req agentd.GoalRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req)
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("GET /v1/sessions/s1", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"s1","agent":"codex","goal":{"objective":"tests pass","by":"paddock","state":"paused","round":3,"max_rounds":3,
			"reason":"check","note":"FAIL: TestX","check":"go test ./...","checks":3,"started":"2026-12-09T10:00:00Z"}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(mcpbus.EnvURL, srv.URL)
	var out strings.Builder
	runGoal(&out, []string{"set", "s1", "--check", "go test ./...", "--rounds", "3", "tests", "pass"})
	runGoal(&out, []string{"pause", "s1"})
	runGoal(&out, []string{"show", "s1"})
	want := []agentd.GoalRequest{{Action: "set", Objective: "tests pass", MaxRounds: 3, Check: "go test ./..."}, {Action: "pause"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("requests %+v", got)
	}
	for _, s := range []string{"goal set on s1", "goal pause: s1", "goal:   tests pass", "state:  paused (check)", "round:  3 of 3",
		"check:  go test ./... (failed 3 times)", "note:   FAIL: TestX"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("missing %q in\n%s", s, out.String())
		}
	}
}
