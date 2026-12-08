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

// Adding an agent to the sample's solo task makes a team of it: the new
// agent is under the lead, starts, and answers after the usual delay.
func TestMockAddAgent(t *testing.T) {
	m := NewMock(false)
	m.SetTurnTime(20 * time.Millisecond)
	defer m.Close()
	ctx := context.Background()
	var ad AgentAdder = m
	if _, err := ad.AddAgent(ctx, "a-flaky", AddAgentInput{Program: "codex", Task: "  "}); err == nil {
		t.Fatal("an empty task was accepted")
	}
	if _, err := ad.AddAgent(ctx, "nope", AddAgentInput{Task: "x"}); err == nil {
		t.Fatal("an unknown session was accepted")
	}
	count := func() (n int) {
		w, _ := m.Workspace(ctx)
		for _, a := range w.Agents {
			if a.TaskID == "t-flaky" {
				n++
			}
		}
		return n
	}
	before := count()
	id, err := ad.AddAgent(ctx, "a-flaky", AddAgentInput{Program: "codex", Model: "gpt-5", Name: "Reviewer", Task: "Review the polling change"})
	if err != nil || id == "" {
		t.Fatalf("add: %q %v", id, err)
	}
	if count() != before+1 {
		t.Fatalf("agents %d, want %d", count(), before+1)
	}
	w, _ := m.Workspace(ctx)
	var added Agent
	for _, a := range w.Agents {
		if a.ID == id {
			added = a
		}
	}
	if added.TaskID != "t-flaky" || added.ParentID != "a-flaky" || added.Name != "Reviewer" || added.Program != "codex" || added.Role != RoleWorker {
		t.Fatalf("added %+v", added)
	}
	for _, a := range w.Agents {
		if a.ID == "a-flaky" && a.Role != RoleLead {
			t.Fatalf("the solo agent is %q, not the lead", a.Role)
		}
	}
	d, err := m.Session(ctx, id)
	if err != nil || len(d.Items) == 0 || d.Items[0].Text != "Review the polling change" || len(d.Team) != before+1 {
		t.Fatalf("session %+v %v", d, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, _ = m.Session(ctx, id)
		if !d.Busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the new agent never answered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if last := d.Items[len(d.Items)-1]; last.Kind != "agent" {
		t.Fatalf("last item %+v", last)
	}
	// A second one from the teammate joins the same lead.
	id2, err := ad.AddAgent(ctx, id, AddAgentInput{Task: "Write the tests"})
	if err != nil || id2 == id {
		t.Fatalf("second: %q %v", id2, err)
	}
	w, _ = m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.ID == id2 && (a.ParentID != "a-flaky" || a.Program != "codex") {
			t.Fatalf("second %+v", a)
		}
	}
}

// A single agent starts with no prompt, idle with nothing said, called
// after the project; two agents need a prompt.
func TestMockCreateTaskWithoutPrompt(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	ctx := context.Background()
	one := Member{Role: RoleLead, Program: "claude"}
	task, err := m.CreateTask(ctx, NewTask{ProjectPath: "/p/web", Template: "solo", Members: []Member{one}})
	if err != nil || task.Title == "" || task.Status != StatusIdle {
		t.Fatalf("solo: %+v %v", task, err)
	}
	d, err := m.Session(ctx, task.Lead)
	if err != nil || len(d.Items) != 0 || d.Busy || d.Agent.Status != StatusIdle {
		t.Fatalf("session %+v %v", d, err)
	}
	if _, err := m.CreateTask(ctx, NewTask{ProjectPath: "/p/web", Template: "lead-workers", Members: []Member{one, {Role: RoleWorker, Program: "codex"}}}); err == nil {
		t.Fatal("a team with no prompt started")
	}
}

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
	var ad AgentAdder = l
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
	task, err := l.CreateTask(ctx, NewTask{ProjectPath: "/p/web", Template: "solo", Members: []Member{{Role: RoleLead, Program: "claude"}}})
	if err != nil || task.Lead != "s1" {
		t.Fatalf("solo: %+v %v", task, err)
	}
	mu.Lock()
	if len(bodies) != 1 || bodies[0]["description"] != "" || bodies[0]["template"] != "single" {
		t.Fatalf("body %v", bodies)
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
