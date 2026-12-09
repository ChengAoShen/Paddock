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

// paddock review SESSION posts the review request: what, base, commit
// and who (self, advisor, a session, agent[:model]).
func TestReviewCommand(t *testing.T) {
	var got []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/s1/review", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req)
		if req["by"] == "self" {
			fmt.Fprint(w, `{"reviewer":"s1","command":"/review"}`)
			return
		}
		fmt.Fprint(w, `{"id":"rv1","reviewer":"s9"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(mcpbus.EnvURL, srv.URL+"/")
	if a := agentdAddr(); a != strings.TrimPrefix(srv.URL, "http://") {
		t.Fatalf("PADDOCK_AGENTD read as %q", a)
	}
	var out strings.Builder
	runReview(&out, []string{"s1"})
	runReview(&out, []string{"s1", "--base", "dev", "--by", "codex:gpt-5.5"})
	runReview(&out, []string{"s1", "--commit", "abc123", "--by", "s7"})
	runReview(&out, []string{"s1", "--by", "claude"})
	if len(got) != 4 || got[0]["by"] != "self" || got[1]["what"] != "branch" || got[1]["base"] != "dev" ||
		fmt.Sprint(got[1]["by"]) != "map[agent:codex model:gpt-5.5]" || got[2]["what"] != "commit" || got[2]["commit"] != "abc123" || got[2]["by"] != "s7" ||
		fmt.Sprint(got[3]["by"]) != "map[agent:claude model:]" {
		t.Errorf("requests %v", got)
	}
	for _, s := range []string{"sent /review to s1", "review rv1 started: s9 reviews s1"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("missing %q in\n%s", s, out.String())
		}
	}
}

// The old names schedule and trigger still answer, but the help list
// leaves them out.
func TestHelpHidesOldNames(t *testing.T) {
	for _, n := range []string{"schedule", "trigger"} {
		if c, ok := commands[n]; !ok || !c.hidden {
			t.Errorf("%s: registered %v, hidden %v", n, ok, c.hidden)
		}
		if strings.Contains(extraNames()+" ", " "+n+" ") {
			t.Errorf("%s in %q", n, extraNames())
		}
	}
	if !strings.Contains(extraNames(), "rule") {
		t.Errorf("no rule in %q", extraNames())
	}
}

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
