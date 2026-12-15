package client

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A sub-agent's own conversation, as the Hub serves it (recorded from
// agentd's TestSubagentEventsFromClaudeFile: a Claude Code sub-agent's
// transcript file), folds as any conversation does: its task as the
// message to it, its thinking, its words, its tool calls with their
// results, and its last message; its turn over, nothing runs.
func TestSubagentConversationFolds(t *testing.T) {
	raw, err := os.ReadFile("testdata/subagent-events.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var evs []AgentdEvent
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		var e AgentdEvent
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		evs = append(evs, e)
	}
	mux := http.NewServeMux()
	var asked string
	mux.HandleFunc("GET /v1/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		asked = r.PathValue("id")
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		w.Header().Set("X-Paddock-Backlog", strconv.FormatInt(evs[len(evs)-1].Seq, 10))
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		for _, e := range evs {
			if e.Seq > since {
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b)
			}
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	c := l.conv("p:toolu_task1")
	l.mu.Lock()
	items, busy := c.Window(), c.Busy()
	l.mu.Unlock()
	if asked != "p:toolu_task1" {
		t.Fatalf("asked the Hub for %q", asked)
	}
	var got []string
	for _, it := range items {
		switch it.Kind {
		case "tool":
			got = append(got, "tool: "+it.Tool.Title+" ("+it.Tool.Status+")")
		default:
			got = append(got, it.Kind+": "+it.Text)
		}
	}
	want := []string{
		"user: Map the sign-in flow: routes, handlers and tests.",
		"thought: Start with the routes.",
		"agent: I'll look at the routes first.",
		"tool: Read internal/auth/handlers.go (completed)",
		`tool: Search "sessions.Create" in internal (completed)`,
		"agent: Sign-in goes POST /auth/login → login() → sessions.Create.",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("folded:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if busy {
		t.Error("an ended sub-agent's conversation is busy")
	}
}

// SubAgentID names the sub-agent of a card as the Hub does, the sample's
// its own; a card of a session of its own has none.
func TestSubAgentID(t *testing.T) {
	w := &Workspace{Agents: []Agent{{ID: "a-explore", ParentID: "a-lead", Role: RoleSubagent}}}
	for _, tc := range []struct {
		sub  SubAgentRef
		want string
	}{
		{SubAgentRef{ToolCall: "toolu_1"}, "a-lead:toolu_1"},
		{SubAgentRef{ToolCall: "a-explore"}, "a-explore"},
		{SubAgentRef{ToolCall: "x", SessionID: "a-backend"}, ""},
		{SubAgentRef{}, ""},
	} {
		if got := SubAgentID(w, "a-lead", &tc.sub); got != tc.want {
			t.Errorf("SubAgentID(%+v) = %q, want %q", tc.sub, got, tc.want)
		}
	}
	if a, ok := subAgentOf(&Workspace{Agents: []Agent{{ID: "a-lead", TaskID: "t", Program: "claude"}}}, "a-lead:toolu_9"); !ok || a.ParentID != "a-lead" || a.Role != RoleSubagent || a.TaskID != "t" {
		t.Errorf("a card's sub-agent not in the list: %+v %v", a, ok)
	}
	if _, ok := subAgentOf(&Workspace{}, "nosuch:toolu_9"); ok {
		t.Error("a sub-agent of no parent found")
	}
}

// A background sub-agent is drawn once: by its row in the Hub's store
// (the sub-agent "<parent>:<call>"), not again by the task it runs as; a
// command in the background is still a task.
func TestBackgroundSubagentOneRecord(t *testing.T) {
	now := time.Now()
	w := &Workspace{
		Agents: []Agent{{ID: "p", TaskID: "t"}, {ID: "p:toolu_1", ParentID: "p", TaskID: "t", Role: RoleSubagent, Status: StatusRunning}},
		BgTasks: map[string][]BackgroundTask{"p": {
			{ID: "t1", ToolCall: "toolu_1", Type: "agent", Status: TaskRunning, Started: now},
			{ID: "t2", ToolCall: "toolu_2", Command: "npm run dev", Type: "shell", Status: TaskRunning, Started: now},
		}},
	}
	got := BackgroundAgents(w, now)
	if len(got) != 1 || got[0].BgTask != "t2" {
		t.Fatalf("background placeholders %+v, want the shell task alone", got)
	}
}
