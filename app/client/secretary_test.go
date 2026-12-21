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

	var ops WorkspaceAPI = l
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
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 4 {
		t.Fatalf("requests %q", got)
	}
	var put SecretarySettings
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got[0], "PUT /v1/secretary/settings ")), &put); err != nil || !put.Enabled || put.Agent != "codex" || put.Act != "answer" || put.HourlyCap != 5 || put.Lang != "zh" {
		t.Fatalf("settings sent %q", got[0])
	}
}

func TestSecretaryParts(t *testing.T) {
	parts, ok := SecretaryParts("intro\n已处理\n- told A to start\n- read B's log\n**待你确认**\n- 无\n## Needs you\n- answer C")
	if !ok || len(parts) != 3 || parts[0].Kind != PartHandled || len(parts[0].Lines) != 2 || len(parts[1].Lines) != 0 ||
		parts[2].Kind != PartNeeds || parts[2].Lines[0] != "answer C" {
		t.Fatalf("%+v", parts)
	}
	if _, ok := SecretaryParts("just a line"); ok {
		t.Fatal("parts in a plain answer")
	}
}

// The standing grants go to the Hub as its list, and come back the same.
func TestGrantSetWire(t *testing.T) {
	g := GrantSet{}.With("start", 3).With("review", 5)
	b, err := json.Marshal(SecretarySettings{Grants: g})
	if err != nil || !strings.Contains(string(b), `"grants":[{"kind":"start","per_day":3},{"kind":"review","per_day":5}]`) {
		t.Fatalf("wire: %s %v", b, err)
	}
	var back SecretarySettings
	if err := json.Unmarshal(b, &back); err != nil || back.Grants != g || back.Grants.Of("retry") != 0 || !back.Grants.Any() {
		t.Fatalf("back: %+v %v", back.Grants, err)
	}
	// No cap (允许) goes out as -1 and comes back as it was; 0 is not sent.
	u := GrantSet{}.With("merge", GrantUnlimited).With("retry", 0)
	b, err = json.Marshal(u)
	if err != nil || string(b) != `[{"kind":"merge","per_day":-1}]` {
		t.Fatalf("unlimited wire: %s %v", b, err)
	}
	var ub GrantSet
	if err := json.Unmarshal(b, &ub); err != nil || ub != u || ub.Of("merge") != GrantUnlimited || !ub.Any() {
		t.Fatalf("unlimited back: %+v %v", ub, err)
	}
	if b, _ := json.Marshal(GrantSet{}); string(b) != "[]" {
		t.Fatalf("none: %s", b)
	}
	// A 0.0.22 Hub's grant to accept reports reads without error, left out.
	var old GrantSet
	if err := json.Unmarshal([]byte(`[{"kind":"accept","per_day":5,"scope":"reviewers"},{"kind":"goal","per_day":1}]`), &old); err != nil || old != (GrantSet{}).With("goal", 1) {
		t.Fatalf("an old accept grant: %+v %v", old, err)
	}
}

func TestScrubIDs(t *testing.T) {
	for in, want := range map[string]string{
		"主控（4e208b796522）仍在等你":                    "主控仍在等你",
		"agent (6094ee45618e) 请求审批（bce7e4b46b13）": "agent 请求审批",
		"session (session a1b2c3d4e5) ended":      "session ended",
		"消息 864 和（2025）年":                         "消息 864 和（2025）年",
	} {
		if got := ScrubIDs(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
