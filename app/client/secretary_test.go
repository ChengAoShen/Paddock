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

// A Hub with its secretary on: the workspace carries it and its
// suggestions, its conversation opens though it is in no list, and the
// settings, open, reset, seen and proposals reach agentd.
func TestLiveSecretary(t *testing.T) {
	var mu sync.Mutex
	var got []string
	record := func(r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(b)))
		mu.Unlock()
	}
	state := `{"enabled":true,"agent":"claude","model":"claude-sonnet-4-6","act":"advise","brief":true,"hourly_cap":20,"session":"sec1","status":"idle",
		"notes":"/home/p/secretary/NOTES.md","last":"3 things need you","unread":2,"suggestions":[{"approval":"a1","decision":"allow","reason":"routine"}],
		"proposals":[{"id":"rp1","decision":"allow","pattern":"go test *","reason":"tests"}]}`
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"claude","name":"Claude Code","icon":"claude","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"claude","status":"idle","dir":"/src/app","created":"2026-12-08T09:00:00Z","updated":"2026-12-08T09:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		role := ""
		if r.PathValue("id") == "sec1" {
			role = "secretary"
		}
		fmt.Fprintf(w, `{"id":%q,"agent":"claude","status":"idle","dir":"/home/p/secretary","model":"claude-sonnet-4-6","role":%q,"gateway":true}`, r.PathValue("id"), role)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"a1","session":"s1","type":"permission","tool_call":{"toolCallId":"t1","title":"Run go test","kind":"execute"},
			"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"}],"created":"2026-12-08T10:00:00Z","tool":"Bash","kind":"execute","command":"go test ./..."}]`)
	})
	mux.HandleFunc("GET /v1/secretary", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, state) })
	for _, p := range []string{"PUT /v1/secretary/settings", "POST /v1/secretary/open", "POST /v1/secretary/reset", "POST /v1/secretary/seen", "POST /v1/secretary/proposals/{id}"} {
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			record(r)
			fmt.Fprint(w, state)
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Agentd: srv.URL, Gateway: srv.URL})
	defer l.Close()
	ctx := context.Background()

	w, err := l.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := w.Secretary
	if s == nil || !s.Enabled || s.Session != "sec1" || s.Unread != 2 || len(s.Proposals) != 1 || !s.Running() {
		t.Fatalf("secretary %+v", s)
	}
	if len(w.Approvals) != 1 || w.Approvals[0].Suggestion == nil || w.Approvals[0].Suggestion.Decision != "allow" || w.Approvals[0].Suggestion.Reason != "routine" {
		t.Fatalf("approval %+v", w.Approvals)
	}
	for _, a := range w.Agents {
		if a.ID == "sec1" {
			t.Fatal("the secretary is among the agents")
		}
	}
	d, err := l.Session(ctx, "sec1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Agent.Role != RoleSecretary || d.Agent.Model != "claude-sonnet-4-6" || d.Agent.Program != "claude" {
		t.Fatalf("its conversation: %+v", d.Agent)
	}

	var ops SecretaryOps = l
	if _, err := ops.SaveSecretary(ctx, SecretarySettings{Enabled: true, Agent: "codex", Act: SecretaryAnswer, Brief: true, HourlyCap: 5, Lang: "zh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.OpenSecretary(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.ResetSecretary(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ops.SecretarySeen(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ops.DecideProposal(ctx, "rp1", true); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 5 {
		t.Fatalf("requests %q", got)
	}
	var put SecretarySettings
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got[0], "PUT /v1/secretary/settings ")), &put); err != nil || !put.Enabled || put.Agent != "codex" || put.Act != "answer" || put.HourlyCap != 5 || put.Lang != "zh" {
		t.Fatalf("settings sent %q", got[0])
	}
	if got[4] != `POST /v1/secretary/proposals/rp1 {"accept":true}` {
		t.Fatalf("proposal %q", got[4])
	}
}

// The sample's secretary is off unless asked for; on, it has its canned
// exchange, a suggestion on an approval and a proposal, and it answers.
func TestMockSecretary(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	m.SetTurnTime(10 * time.Millisecond)
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	if w.Secretary == nil || w.Secretary.Enabled || w.Secretary.Session != "" {
		t.Fatalf("off by default: %+v", w.Secretary)
	}
	for _, a := range w.Approvals {
		if a.Suggestion != nil {
			t.Fatal("a suggestion while off")
		}
	}
	if _, err := m.OpenSecretary(ctx); err == nil {
		t.Fatal("opened while off")
	}
	if _, err := m.SaveSecretary(ctx, SecretarySettings{Enabled: true, Agent: "claude", Brief: true}); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	s := w.Secretary
	if !s.Enabled || s.Session != MockSecretaryID || s.Unread != 2 || !strings.Contains(s.Last, "Two agents are blocked") || !strings.Contains(s.NotesPreview, "admins") || len(s.Proposals) != 1 {
		t.Fatalf("on: %+v", s)
	}
	sugg := 0
	for _, a := range w.Approvals {
		if a.Suggestion != nil {
			sugg++
			if !(a.ID == "ap-1" && a.Suggestion.Decision == "allow" || a.ID == "ap-6" && a.Suggestion.Decision == "reject") {
				t.Fatalf("suggestion %+v", a)
			}
		}
	}
	if sugg != 2 {
		t.Fatalf("suggestions %d", sugg)
	}
	d, err := m.Session(ctx, MockSecretaryID)
	if err != nil || d.Agent.Role != RoleSecretary || len(d.Items) < 4 {
		t.Fatalf("its conversation %+v %v", d, err)
	}
	if err := m.SecretarySeen(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, MockSecretaryID, PromptInput{Text: "What's going on?"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		w, _ = m.Workspace(ctx)
		if w.Secretary.Unread == 1 && strings.Contains(w.Secretary.Last, "passkey team is halfway") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no answer: %+v", w.Secretary)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := m.DecideProposal(ctx, "rp-1", true); err != nil {
		t.Fatal(err)
	}
	rules, _ := m.Rules(ctx)
	if rules[len(rules)-1].Pattern != "go test ./..." {
		t.Fatalf("rules %+v", rules)
	}
	if _, err := m.SaveSecretary(ctx, SecretarySettings{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if w, _ = m.Workspace(ctx); w.Secretary.Enabled || w.Secretary.Running() {
		t.Fatalf("off: %+v", w.Secretary)
	}
}

// The sample Secretary Bot answers by what is asked: what is blocked, the
// approvals, or what it sees counted from the sample.
func TestMockSecretaryReplies(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	m.SetTurnTime(5 * time.Millisecond)
	m.SetSecretary(true)
	ctx := context.Background()
	for _, c := range []struct{ ask, want string }{
		{"anything blocked?", "Two agents are blocked"},
		{"which approvals?", "Approvals waiting: "},
		{"hello", "Here is what I see: "},
	} {
		if err := m.Prompt(ctx, MockSecretaryID, PromptInput{Text: c.ask}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			w, _ := m.Workspace(ctx)
			if strings.HasPrefix(w.Secretary.Last, c.want) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%q: %q", c.ask, w.Secretary.Last)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}
