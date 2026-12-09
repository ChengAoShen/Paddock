package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A message to a conversation that is not running resumes it first and
// then goes; a resume that fails is the error; the Stopped filter asks
// for every state of a conversation that is not running.
func TestLivePromptResumesAStoppedConversation(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	running := false
	resumeErr := ""
	var state string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/{id}/prompt", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, "prompt")
		if !running {
			http.Error(w, fmt.Sprintf(`{"error":"session %s is not running; resume it first"}`, r.PathValue("id")), http.StatusConflict)
			return
		}
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, "resume")
		if resumeErr != "" {
			http.Error(w, `{"error":"`+resumeErr+`"}`, http.StatusInternalServerError)
			return
		}
		running = true
		fmt.Fprint(w, `{"id":"s1","status":"idle"}`)
	})
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		state = r.URL.Query().Get("state")
		mu.Unlock()
		fmt.Fprint(w, `{"conversations":[{"id":"s1","agent":"codex","status":"exited"},{"id":"s2","agent":"codex","status":"stopped"},{"id":"s3","agent":"codex","status":"idle"}]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()

	resumeErr = "no agent binary"
	err := l.Prompt(ctx, "s1", PromptInput{Text: "hi"})
	if err == nil || !strings.Contains(err.Error(), "no agent binary") {
		t.Fatalf("a failed resume: %v", err)
	}
	if got := strings.Join(calls, ","); got != "prompt,resume" {
		t.Fatalf("calls %s: the message must not be sent after a failed resume", got)
	}

	calls, resumeErr = nil, ""
	if err := l.Prompt(ctx, "s1", PromptInput{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(calls, ","); got != "prompt,resume,prompt" {
		t.Fatalf("calls %s", got)
	}
	calls = nil
	if err := l.Prompt(ctx, "s1", PromptInput{Text: "again"}); err != nil || strings.Join(calls, ",") != "prompt" {
		t.Fatalf("a running one is not resumed: %v %v", err, calls)
	}

	rows, err := l.List(ctx, ConvFilter{Status: string(StatusStopped)}, "")
	if err != nil || len(rows) != 3 {
		t.Fatalf("list: %v %+v", err, rows)
	}
	if state != "stopped,exited" { // not handed off: that work goes on elsewhere
		t.Errorf("the Stopped filter asks for state %q", state)
	}
	if !rows[0].Resumable || !rows[1].Resumable || rows[2].Resumable || rows[0].Status != StatusStopped {
		t.Errorf("rows %+v", rows)
	}
}
