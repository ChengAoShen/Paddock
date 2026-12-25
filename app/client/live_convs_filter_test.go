package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The project and machine filters use the workspace's names for them; the
// Hub's records have ids of their own, and none for a plain folder. Every
// choice the page offers finds its conversations.
func TestLiveListByProjectAndMachine(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"codex","name":"Codex","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"codex","dir":"/src/web/.paddock/worktrees/s1","repo":"/src/web","status":"idle","created":"2026-12-06T10:00:00Z","updated":"2026-12-06T10:05:00Z"},
			{"id":"s2","agent":"codex","dir":"/src/notes","status":"idle","created":"2026-12-06T10:00:00Z","updated":"2026-12-06T10:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch { // the Hub knows neither name
		case q.Has("project") || q.Has("device"):
			fmt.Fprint(w, `{"conversations":[]}`)
		case q.Get("cursor") == "":
			fmt.Fprint(w, `{"next":"c2","conversations":[{"id":"s1","agent":"codex","project":"p_1","project_name":"web","device":"local","dir":"/src/web/.paddock/worktrees/s1"},
				{"id":"s2","agent":"codex","device":"local","dir":"/src/notes"}]}`)
		default:
			fmt.Fprint(w, `{"conversations":[{"id":"old","agent":"codex","project":"p_1","project_name":"web","device":"studio","dir":"/src/web/.paddock/worktrees/old","archived":true}]}`)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	w, err := l.Workspace(ctx)
	if err != nil || len(w.Projects) != 2 {
		t.Fatalf("%v %+v", err, w)
	}
	want := map[string]string{"web": "s1 old ", "notes": "s2 "}
	for _, p := range w.Projects {
		rows, err := l.List(ctx, ConvFilter{Project: p.ID, Archived: "all"}, "")
		got := ""
		for _, r := range rows {
			got += r.ID + " "
			if r.Project != p.ID || r.ProjectName != p.Name {
				t.Errorf("%s is in %q %q", r.ID, r.Project, r.ProjectName)
			}
			if r.ProgramName != "Codex" {
				t.Errorf("%s runs %q, not as the sidebar names it", r.ID, r.ProgramName)
			}
		}
		if err != nil || got != want[p.Name] {
			t.Errorf("%s: %q, want %q (%v)", p.Name, got, want[p.Name], err)
		}
	}
	for dev, n := range map[string]int{w.Agents[0].Device: 2, "studio": 1} {
		if rows, _ := l.List(ctx, ConvFilter{Device: dev, Archived: "all"}, ""); len(rows) != n {
			t.Errorf("machine %q: %d conversations, want %d", dev, len(rows), n)
		}
	}
}
