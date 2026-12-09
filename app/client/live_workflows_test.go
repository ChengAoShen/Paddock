package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The form's permission choice reaches the engine as the run's mode (or
// auto_approve), for a run and for what a rule (a schedule, a trigger)
// starts.
func TestStartWorkflowSendsTheMode(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	keep := func(w http.ResponseWriter, r *http.Request, reply string) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		got = append(got, body)
		mu.Unlock()
		w.Write([]byte(reply))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/workflows/start", func(w http.ResponseWriter, r *http.Request) {
		keep(w, r, `{"id":"run_1","kind":"loop","name":"x","status":"running","team":"t1"}`)
	})
	mux.HandleFunc("POST /v1/workflows/rules", func(w http.ResponseWriter, r *http.Request) {
		keep(w, r, `{"id":"rul_1","name":"x","when":{"kind":"schedule","cron":"0 9 * * *"},"what":{"do":"task","text":"fix it"}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	codex := []Member{{Program: "codex", Model: "codex/gpt-6-luna", Role: "lead"}}
	for _, c := range []struct {
		spec       WorkflowSpec
		mode       string
		autoApprov bool
	}{
		{WorkflowSpec{Kind: WorkflowLoop, Permission: "auto-edit", Loop: &LoopSpec{Until: "tests"}}, "edit", false},
		{WorkflowSpec{Kind: WorkflowLoop, Permission: "ask", Loop: &LoopSpec{Until: "tests"}}, "ask", false},
		{WorkflowSpec{Kind: WorkflowLoop, Permission: "full-auto", Loop: &LoopSpec{Until: "tests"}}, "", true},
		{WorkflowSpec{Kind: WorkflowSchedule, Permission: "auto-edit", Cron: "0 9 * * *"}, "edit", false},
		{WorkflowSpec{Kind: WorkflowTrigger, Permission: "ask", Trigger: &TriggerSpec{Source: "file_change"}}, "ask", false},
	} {
		c.spec.ProjectPath, c.spec.Prompt, c.spec.Members = "/tmp/p", "fix it", codex
		if _, err := l.StartWorkflow(ctx, c.spec); err != nil {
			t.Fatalf("%s: %v", c.spec.Kind, err)
		}
		mu.Lock()
		body := got[len(got)-1]
		if where, ok := body["where"].(map[string]any); ok {
			body = where // a rule's: the team each run starts
		}
		def, _ := body["definition"].(map[string]any)
		mu.Unlock()
		mode, _ := def["mode"].(string)
		auto, _ := def["auto_approve"].(bool)
		if mode != c.mode || auto != c.autoApprov {
			t.Fatalf("%s %s: definition %v, want mode %q auto_approve %v", c.spec.Kind, c.spec.Permission, def, c.mode, c.autoApprov)
		}
	}
}

// A team (single, lead + workers, versions) started under auto-edit puts
// every member in edit mode, whatever its program; a mode picked for a
// member stays.
func TestCreateTaskAutoEditForEveryProgram(t *testing.T) {
	var got TeamCreate
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"t1","lead":"s1"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	_, err := l.CreateTask(context.Background(), NewTask{Title: "haiku", Prompt: "write a haiku", ProjectPath: "/tmp/p", Template: WorkflowVersions, Permission: "auto-edit",
		Members: []Member{{Program: "codex", Role: "lead"}, {Program: "claude", Role: "worker"}, {Program: "codex", Role: "worker", Mode: "read-only"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Lead.Mode != "edit" || len(got.Workers) != 2 || got.Workers[0].Mode != "edit" || got.Workers[1].Mode != "read-only" {
		t.Fatalf("modes: lead %q, workers %+v", got.Lead.Mode, got.Workers)
	}
}

// A run whose agents wait on a person shows as waiting, with what they
// ask, on its card, its newest step, and a schedule's or trigger's card.
func TestWorkflowsShowARunWaitingOnApproval(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	runs := `[
	 {"id":"run_a","kind":"loop","name":"fix","status":"running","team":"t1","iteration":1,"started":"` + now + `",
	  "steps":[{"session":"s1","status":"running","started":"` + now + `"}],
	  "asking":[{"id":"ap1","session":"s1","type":"permission","kind":"edit","title":"Edit files"}]},
	 {"id":"run_b","kind":"single","name":"nightly","status":"running","team":"t2","rule":"sch_1","started":"` + now + `",
	  "steps":[{"session":"s2","status":"running","started":"` + now + `"}],
	  "asking":[{"id":"ap2","session":"s2","type":"permission","kind":"execute","title":"go test ./..."},{"id":"ap3","session":"s9","type":"question","title":"Which file?"}]},
	 {"id":"run_d","kind":"single","name":"nightly","status":"done","reason":"done","team":"t4","rule":"sch_1","started":"2026-01-01T00:00:00Z",
	  "steps":[{"session":"s4","status":"done","summary":"Updated 3 dependencies.","started":"2026-01-01T00:00:00Z"}]},
	 {"id":"run_c","kind":"loop","name":"other","status":"running","team":"t3","started":"` + now + `",
	  "steps":[{"session":"s3","status":"running","started":"` + now + `"}]}
	]`
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/workflows/board", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"rules":[{"id":"sch_1","name":"nightly","when":{"kind":"schedule","cron":"0 2 * * *"},"where":{"dir":"/p"},"what":{"do":"task","text":"x"},"created":"` + now + `"}],"approvals":[]}`))
	})
	mux.HandleFunc("GET /v1/workflows/runs", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(runs)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	wfs, err := l.Workflows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]WorkflowInfo{}
	for _, w := range wfs {
		by[w.ID] = w
	}
	a := by["r:run_a"]
	if a.Status != StatusWaiting || len(a.Runs) != 1 || a.Runs[0].Status != StatusWaiting || a.Runs[0].Summary != "Waiting for approval: Edit files" {
		t.Fatalf("loop card %+v", a)
	}
	s := by["u:sch_1"]
	if len(s.Runs) == 2 && (s.Runs[1].Status != StatusDone || s.Runs[1].Summary != "Updated 3 dependencies.") {
		t.Fatalf("a finished run says %q", s.Runs[1].Summary)
	}
	if s.Kind != WorkflowSchedule || s.Status != StatusWaiting || s.TaskID != "t2" || len(s.Runs) != 2 || s.Runs[0].Status != StatusWaiting ||
		!strings.Contains(s.Runs[0].Summary, "2 approvals: go test ./...; Which file?") {
		t.Fatalf("schedule card %+v", s)
	}
	if c := by["r:run_c"]; c.Status != StatusRunning || c.Runs[0].Status != StatusRunning {
		t.Fatalf("a run that asks nothing %+v", c)
	}
}
