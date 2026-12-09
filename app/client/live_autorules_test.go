package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The rules on the Hub's API: read with their team's members, saved back
// with the Hub's definition as it was when nothing about the team
// changed, turned off and on, run now; runs name their conversation.
func TestLiveAutoRules(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var saved map[string]any
	rule := `{"id":"rul_1","name":"nightly","when":{"kind":"schedule","cron":"0 3 * * *"},
		"where":{"workflow":"review","dir":"/p","definition":{"kind":"review","lead":{"agent":"claude"},"review":{"author":{"agent":"claude"},"reviewer":{"agent":"codex"}}}},
		"what":{"do":"task","text":"tidy"},"next_run":"2026-12-10T03:00:00Z","last_run_id":"run_2","runs":2,"created":"2026-12-01T00:00:00Z"}`
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/workflows/rules", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "["+rule+"]") })
	mux.HandleFunc("PUT /v1/workflows/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		json.NewDecoder(r.Body).Decode(&saved)
		mu.Unlock()
		io.WriteString(w, rule)
	})
	mux.HandleFunc("POST /v1/workflows/rules/{id}/{act}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.PathValue("act"))
		mu.Unlock()
		io.WriteString(w, `{}`)
	})
	mux.HandleFunc("GET /v1/workflows/runs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"id":"run_2","kind":"review","name":"nightly","status":"failed","reason":"boom","rule":"rul_1","team":"t2","started":"2026-12-09T03:00:00Z",
			"steps":[{"session":"s_author","status":"done","started":"2026-12-09T03:00:00Z"},{"session":"s_rev","status":"failed","started":"2026-12-09T03:05:00Z"}]},
			{"id":"run_p","kind":"pipeline","name":"stages","status":"done","team":"t3","started":"2026-12-09T01:00:00Z","steps":[{"session":"s_p","status":"done","started":"2026-12-09T01:00:00Z"}]},
			{"id":"run_x","kind":"single","name":"by hand","status":"done","team":"t4","started":"2026-12-09T00:00:00Z"}]`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	list, err := l.AutoRules(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("rules %v %+v", err, list)
	}
	r := list[0]
	if r.Where.Shape != "review" || len(r.Where.Members) != 1 || r.Where.Members[0].Program != "claude" || r.NextRun.IsZero() || r.LastStatus != StatusError {
		t.Fatalf("rule %+v", r)
	}
	// Saved with its text changed: the review definition goes back as is.
	r.What.Text = "tidy up"
	if _, err := l.SaveAutoRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	where, _ := saved["where"].(map[string]any)
	def, _ := where["definition"].(map[string]any)
	if def["review"] == nil || saved["what"].(map[string]any)["text"] != "tidy up" {
		t.Fatalf("saved %v", saved)
	}
	// Its members changed: a new definition of them.
	r.Where.Shape, r.Where.Members = WorkflowSingle, []Member{{Role: RoleLead, Program: "codex"}}
	if _, err := l.SaveAutoRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	where, _ = saved["where"].(map[string]any)
	def, _ = where["definition"].(map[string]any)
	if def["review"] != nil || def["lead"].(map[string]any)["agent"] != "codex" || where["workflow"] != "single" {
		t.Fatalf("saved %v", saved)
	}
	if err := l.EnableAutoRule(ctx, "rul_1", false); err != nil {
		t.Fatal(err)
	}
	if err := l.RunAutoRule(ctx, "rul_1"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "disable,run" {
		t.Fatalf("calls %v", calls)
	}
	runs, err := l.AutoRuleRuns(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	// A rule's run and a pipeline's; not one started by hand.
	if len(runs) != 2 || runs[0].Session != "s_rev" || runs[0].RuleName != "nightly" || runs[0].Status != StatusError || runs[1].Kind != WorkflowPipeline {
		t.Fatalf("runs %+v", runs)
	}
}
