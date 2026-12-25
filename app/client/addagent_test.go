package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// AddAgent against a fake Hub: the delegate request under the session, the
// new session back, the workspace told; an older Hub says so.
func TestLiveAddAgent(t *testing.T) {
	var mu sync.Mutex
	var got map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/s%201/delegate", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"started":"Reviewer","session":"s9","agent":"codex","model":"gpt-5","branch":"paddock/x"}`))
	})
	mux.HandleFunc("POST /v1/sessions/bad/delegate", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"unknown agent \"zz\""}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	var ad TeamAPI = l
	ch := l.Changes(ctx)
	id, err := ad.AddAgent(ctx, "s 1", AddAgentInput{Program: "codex", Model: "gpt-5", Mode: "plan", Effort: "high", Name: " Reviewer ", Task: " Review it\n"})
	if err != nil || id != "s9" {
		t.Fatalf("add: %q %v", id, err)
	}
	mu.Lock()
	want := map[string]any{"agent": "codex", "model": "gpt-5", "mode": "plan", "effort": "high", "name": "Reviewer", "task": "Review it"}
	if len(got) != len(want) {
		t.Fatalf("body %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("body %v, want %v", got, want)
		}
	}
	mu.Unlock()
	select {
	case c := <-ch:
		if c.Kind != "workspace" {
			t.Fatalf("change %+v", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the workspace was not told")
	}
	if _, err := ad.AddAgent(ctx, "s 1", AddAgentInput{Task: ""}); err == nil {
		t.Fatal("an empty task was sent")
	}
	if _, err := ad.AddAgent(ctx, "bad", AddAgentInput{Task: "x"}); err == nil || err.Error() != `agentd: unknown agent "zz"` {
		t.Fatalf("refused: %v", err)
	}
	old := httptest.NewServer(http.NewServeMux())
	defer old.Close()
	o := NewHub(HubOptions{Name: "Old", Transport: http.DefaultTransport, Gateway: old.URL, Agentd: old.URL})
	defer o.Close()
	if _, err := o.AddAgent(ctx, "s1", AddAgentInput{Task: "x"}); !errors.Is(err, ErrOldHub) {
		t.Fatalf("an older hub: %v", err)
	}
}

// A single agent's team is created with no description; two are not.
func TestLiveCreateTaskWithoutPrompt(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		w.Write([]byte(`{"id":"tm1","lead":"s1","template":"single","members":[]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	task, err := l.CreateTask(ctx, NewTask{ProjectPath: "/p/web", Template: "solo", Members: []Member{{Role: RoleLead, Program: "claude", Effort: "high", Name: "Boss"}}})
	if err != nil || task.Lead != "s1" {
		t.Fatalf("solo: %+v %v", task, err)
	}
	mu.Lock()
	if len(bodies) != 1 || bodies[0]["description"] != "" || bodies[0]["template"] != "single" {
		t.Fatalf("body %v", bodies)
	}
	if lead, _ := bodies[0]["lead"].(map[string]any); lead["effort"] != "high" || lead["name"] != "Boss" {
		t.Errorf("the lead's effort or name is not sent: %v", lead)
	}
	mu.Unlock()
	if _, err := l.CreateTask(ctx, NewTask{ProjectPath: "/p/web", Template: "lead-workers", Members: []Member{{Program: "claude"}, {Program: "codex"}}}); err == nil {
		t.Fatal("two agents started with no prompt")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("a team with no prompt reached the Hub: %v", bodies)
	}
}
