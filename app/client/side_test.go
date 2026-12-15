package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Live asks the Hub's side routes and folds the side thread's events.
func TestLiveSide(t *testing.T) {
	var mu sync.Mutex
	var asked map[string]any
	ended, continued := false, false
	have := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/side1/events" { // the stream stays open: not under the lock
			mu.Lock()
			defer mu.Unlock()
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/sessions/s1/side":
			json.NewDecoder(r.Body).Decode(&asked)
			have = true
			io.WriteString(w, `{"session":"side1","parent":"s1","status":"starting","questions":1}`)
		case r.Method == "GET" && r.URL.Path == "/v1/sessions/s1/side":
			if !have {
				w.WriteHeader(404)
				io.WriteString(w, `{"error":"no side thread"}`)
				return
			}
			io.WriteString(w, `{"session":"side1","parent":"s1","status":"idle","questions":1,"truncated":true}`)
		case r.Method == "GET" && r.URL.Path == "/v1/sessions/side1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			ev := func(seq int, kind, data string) {
				fmt.Fprintf(w, "id: %d\ndata: {\"seq\":%d,\"session\":\"side1\",\"kind\":%q,\"time\":\"2026-12-08T10:00:00Z\",\"data\":%s}\n\n", seq, seq, kind, data)
			}
			ev(1, "prompt", `{"text":"what is it doing?","context":"[Paddock side question] ..."}`)
			ev(2, "update", `{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"It is writing tests."}}}`)
			ev(3, "turn_end", `{"stopReason":"end_turn"}`)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case r.Method == "DELETE" && r.URL.Path == "/v1/sessions/s1/side":
			ended, have = true, false
			io.WriteString(w, `{"ok":true}`)
		case r.Method == "POST" && r.URL.Path == "/v1/sessions/s1/side/continue":
			continued, have = true, false
			io.WriteString(w, `{"session":"fork1","worktree":"/w/fork1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l := NewLive(LiveOptions{Agentd: srv.URL, Gateway: srv.URL})
	defer l.Close()
	ctx := context.Background()
	if st, err := l.Side(ctx, "s1"); st != nil || err != nil {
		t.Fatalf("no side thread yet: %+v %v", st, err)
	}
	sid, err := l.AskSide(ctx, "s1", PromptInput{Text: "what is it doing?", Paths: []string{"a.go"}})
	if err != nil || sid != "side1" {
		t.Fatal(sid, err)
	}
	mu.Lock()
	if asked["text"] != "what is it doing?" || fmt.Sprint(asked["files"]) != "[a.go]" {
		t.Errorf("asked %v", asked)
	}
	mu.Unlock()
	var st *SideThread
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, err = l.Side(ctx, "s1")
		if err != nil {
			t.Fatal(err)
		}
		if st != nil && len(st.Items) >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st == nil || st.SessionID != "side1" || !st.Truncated || len(st.Items) < 2 {
		t.Fatalf("side %+v", st)
	}
	var user, agent string
	for _, it := range st.Items {
		switch it.Kind {
		case "user":
			user = it.Text
		case "agent":
			agent += it.Text
		}
	}
	if user != "what is it doing?" || !strings.Contains(agent, "writing tests") {
		t.Errorf("items %+v", st.Items)
	}
	if id, err := l.ContinueSide(ctx, "s1"); err != nil || id != "fork1" {
		t.Errorf("continue %q %v", id, err)
	}
	if err := l.EndSide(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !ended || !continued {
		t.Errorf("ended %v continued %v", ended, continued)
	}
}

// A reply that streams without a pause is shown as it comes: the pages
// are told of it while it is still being written, not only once the
// stream goes quiet (a side answer used to show only when it was done).
func TestFollowTellsWhileStreaming(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		hub := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/sessions/s1/events" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fl := w.(http.Flusher)
			ev := func(seq int, kind, data string) {
				fmt.Fprintf(w, "id: %d\ndata: {\"seq\":%d,\"session\":\"s1\",\"kind\":%q,\"time\":\"2026-12-08T10:00:00Z\",\"data\":%s}\n\n", seq, seq, kind, data)
				fl.Flush()
			}
			ev(1, "prompt", `{"text":"q"}`)
			select { // the backlog is in
			case <-r.Context().Done():
				return
			case <-time.After(400 * time.Millisecond):
			}
			// 3s of pieces 50ms apart: never quiet for 150ms.
			for i := 0; i < 60; i++ {
				ev(2+i, "update", `{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"tok "}}}`)
				select {
				case <-r.Context().Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
			<-r.Context().Done()
		})
		l := NewLive(LiveOptions{Agentd: "http://hub", Gateway: "http://hub", HTTP: streamClient(hub)})
		defer l.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		changes := l.Changes(ctx)
		l.conv("s1")
		start := time.Now()
		told := 0
		deadline := time.After(2 * time.Second) // well before the stream ends
		for {
			select {
			case ch := <-changes:
				if ch.Kind == "session" && ch.SessionID == "s1" {
					told++
				}
			case <-deadline:
				if told < 3 {
					t.Fatalf("told %d times in %v of a streaming reply", told, time.Since(start))
				}
				return
			}
		}
	})
}
