package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// Each agent's own mode goes to the Hub as Paddock's id; the page-wide
// Permission of an old page still gives edit to an agent with none, and
// full auto still asks for auto_approve.
func TestCreateTaskSendsEachAgentsMode(t *testing.T) {
	var got TeamCreate
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		got = TeamCreate{}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"t1","lead":"s1"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	modes := func() []string {
		out := []string{got.Lead.Mode}
		for _, w := range got.Workers {
			out = append(out, w.Mode)
		}
		return out
	}
	nt := NewTask{Title: "x", Prompt: "do it", ProjectPath: "/tmp/p", Template: WorkflowVersions,
		Members: []Member{{Program: "claude", Role: "lead", Mode: "plan"}, {Program: "codex", Role: "worker", Mode: "edits"},
			{Program: "opencode", Role: "worker", Mode: "bypass"}, {Program: "kimi", Role: "worker", Mode: "ask"}}}
	if _, err := l.CreateTask(context.Background(), nt); err != nil {
		t.Fatal(err)
	}
	if m := modes(); !slices.Equal(m, []string{"plan", "edit", "bypass", "ask"}) || got.AutoApprove {
		t.Fatalf("modes %q, auto_approve %v", m, got.AutoApprove)
	}
	old := NewTask{Title: "x", Prompt: "do it", ProjectPath: "/tmp/p", Template: WorkflowVersions, Permission: "full-auto",
		Members: []Member{{Program: "claude", Role: "lead"}, {Program: "codex", Role: "worker", Mode: "full-access"}}}
	if _, err := l.CreateTask(context.Background(), old); err != nil {
		t.Fatal(err)
	}
	if m := modes(); !slices.Equal(m, []string{"", "full-access"}) || !got.AutoApprove {
		t.Fatalf("old page: modes %q, auto_approve %v", m, got.AutoApprove)
	}
}

func TestPermMode(t *testing.T) {
	for in, want := range map[string]string{"": "", "ask": "ask", "default": "ask", "read-only": "ask", "acceptEdits": "edits", "edit": "edits",
		"auto": "auto", "自动": "auto", "plan": "plan", "bypassPermissions": "bypass", "full-access": "bypass", "agent-full-access": "bypass", "weird": ""} {
		if got := PermMode(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	// Codex's own older "auto" is its workspace-write, not Paddock's auto.
	if got := PermModeFor("codex", "auto"); got != "edits" {
		t.Errorf("codex auto: %q", got)
	}
	if got := PermModeFor("claude", "auto"); got != "auto" {
		t.Errorf("claude auto: %q", got)
	}
}
