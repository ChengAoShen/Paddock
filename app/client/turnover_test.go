package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// hubIdleAt serves one session whose events tell a prompt and a reply and
// no turn's end, and whose status agentd says is idle, last changed at
// updated.
func hubIdleAt(t *testing.T, prompted time.Time, updated string) *httptest.Server {
	events := []AgentdEvent{
		{Seq: 1, Kind: "session", Data: json.RawMessage(`{"id":"s1","status":"starting"}`)},
		{Seq: 2, Time: prompted, Kind: "prompt", Data: json.RawMessage(`{"text":"update the tracker"}`)},
		{Seq: 3, Time: prompted.Add(time.Minute), Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Shall I update tracker.csv?"}}}`)},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"id":"s1","agent":"claude","agent_name":"Claude Code","dir":"/src/career","repo":"/src/career","status":"idle","turns":1,"created":"2026-12-20T10:00:00Z","updated":%q}]`, updated)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// A turn whose end never reached the conversation (its events still say
// it runs) is over once agentd said idle after it began: the conversation
// then said "replying" with a Stop and a Queue button, while the sidebar's
// dot, from agentd's status, said idle.
func TestIdleAfterPromptEndsTheTurn(t *testing.T) {
	prompted := time.Date(2026, 12, 20, 10, 1, 0, 0, time.UTC)
	srv := hubIdleAt(t, prompted, "2026-12-20T10:03:04Z")
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	d, err := l.Session(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Agent.Status != StatusIdle || d.Busy {
		t.Fatalf("status %s busy %v, want idle and not busy", d.Agent.Status, d.Busy)
	}
}

// An idle status from before the prompt (the workspace read before the
// turn began) leaves the turn running.
func TestIdleBeforePromptKeepsTheTurn(t *testing.T) {
	prompted := time.Date(2026, 12, 20, 10, 1, 0, 0, time.UTC)
	srv := hubIdleAt(t, prompted, "2026-12-20T10:00:30Z")
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	d, err := l.Session(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Busy {
		t.Fatal("a turn begun after the idle status was read is shown not running")
	}
}
