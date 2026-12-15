package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// TestLiveConversations: the list maps agentd's rows (trees, search
// snippets, archived), archiving posts the record operation, and the
// board leaves archived sessions out.
func TestLiveConversations(t *testing.T) {
	var mu sync.Mutex
	archived := map[string]bool{"s3": true}
	var queries []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"codex","name":"Codex","icon":"codex","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"codex","status":"idle","created":"2026-12-06T10:00:00Z","updated":"2026-12-06T10:05:00Z"},
			{"id":"s2","agent":"codex","parent":"s1","status":"idle","created":"2026-12-06T10:01:00Z","updated":"2026-12-06T10:05:00Z"},
			{"id":"s3","agent":"codex","status":"exited","created":"2026-12-06T09:00:00Z","updated":"2026-12-06T09:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		queries = append(queries, r.URL.RawQuery)
		rows := []map[string]any{
			{"id": "s1", "name": "Lead", "agent": "codex", "status": "idle", "messages": 4, "children": 1, "snippet": "the «challenge» store"},
			{"id": "s2", "name": "Backend", "agent": "codex", "parent": "s1", "status": "exited", "messages": 2},
			{"id": "s3", "name": "Old", "agent": "codex", "status": "exited", "archived": archived["s3"]},
		}
		var out []map[string]any
		for _, x := range rows {
			arch := archived[x["id"].(string)]
			switch r.URL.Query().Get("status") {
			case "archived":
				if !arch {
					continue
				}
			case "deleted":
				continue
			case "all":
			default:
				if arch {
					continue
				}
			}
			out = append(out, x)
		}
		json.NewEncoder(w).Encode(map[string]any{"conversations": out})
	})
	mux.HandleFunc("GET /v1/conversations/hidden", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		ids := []string{}
		for id, on := range archived {
			if on {
				ids = append(ids, id)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"ids": ids})
	})
	mux.HandleFunc("POST /v1/conversations/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Archived bool }
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		archived[r.PathValue("id")] = b.Archived
		mu.Unlock()
		fmt.Fprint(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()

	rows, err := l.List(ctx, ConvFilter{Program: "codex"}, "challenge")
	if err != nil || len(rows) != 2 {
		t.Fatalf("list: %v %+v", err, rows)
	}
	if rows[1].RootID != "s1" || rows[1].ParentID != "s1" || rows[1].Status != StatusStopped || rows[0].Snippet == "" {
		t.Fatalf("rows %+v", rows)
	}
	if q := queries[len(queries)-1]; !containsAll(q, "q=challenge", "agent=codex") {
		t.Fatalf("query %q", q)
	}
	if rows, _ := l.List(ctx, ConvFilter{Archived: "only"}, ""); len(rows) != 1 || rows[0].ID != "s3" || !rows[0].Archived {
		t.Fatalf("archived only: %+v", rows)
	}

	board := func() []string {
		w, err := l.Workspace(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, a := range w.Agents {
			ids = append(ids, a.ID)
		}
		return ids
	}
	if ids := board(); slices.Contains(ids, "s3") || !slices.Contains(ids, "s1") {
		t.Fatalf("archived s3 on the board: %v", ids)
	}
	if err := l.Archive(ctx, "s2", true); err != nil {
		t.Fatal(err)
	}
	if ids := board(); slices.Contains(ids, "s2") {
		t.Fatalf("s2 archived but on the board: %v", ids)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

// TestLiveDelete: Delete calls DELETE on the conversation, its error
// comes back, and the board (agentd's session index still lists a soft
// deleted session) leaves it out afterwards.
func TestLiveDelete(t *testing.T) {
	var mu sync.Mutex
	deleted := map[string]bool{}
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"codex","name":"Codex","icon":"codex","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"codex","status":"working","created":"2026-12-06T10:00:00Z","updated":"2026-12-06T10:05:00Z"},
			{"id":"s2","agent":"codex","status":"idle","created":"2026-12-06T10:00:00Z","updated":"2026-12-06T10:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		out := []map[string]any{}
		if r.URL.Query().Get("status") == "deleted" {
			for id := range deleted {
				out = append(out, map[string]any{"id": id})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"conversations": out})
	})
	mux.HandleFunc("GET /v1/conversations/hidden", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		ids := []string{}
		for id := range deleted {
			ids = append(ids, id)
		}
		json.NewEncoder(w).Encode(map[string]any{"ids": ids})
	})
	mux.HandleFunc("DELETE /v1/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.PathValue("id"))
		if r.PathValue("id") == "bad" {
			http.Error(w, `{"error":"no conversation bad"}`, http.StatusNotFound)
			return
		}
		deleted[r.PathValue("id")] = true
		fmt.Fprint(w, `{"deleted":["s1"]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()

	board := func() []string {
		w, err := l.Workspace(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, a := range w.Agents {
			ids = append(ids, a.ID)
		}
		return ids
	}
	if ids := board(); !slices.Contains(ids, "s1") || !slices.Contains(ids, "s2") {
		t.Fatalf("board before: %v", ids)
	}
	if err := l.Delete(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if ids := board(); slices.Contains(ids, "s1") || !slices.Contains(ids, "s2") {
		t.Fatalf("board after deleting s1: %v", ids)
	}
	if err := l.Delete(ctx, "bad"); err == nil {
		t.Fatal("a failed delete must come back as an error")
	}
	if !slices.Equal(calls, []string{"s1", "bad"}) {
		t.Fatalf("calls %v", calls)
	}
}

func TestWithoutHidden(t *testing.T) {
	teams := []TeamStatus{
		{ID: "t1", Members: []TeamMember{{ID: "a"}, {ID: "b"}}},
		{ID: "t2", Members: []TeamMember{{ID: "c"}}},
		{ID: "t3"},
	}
	// t2 lost its one member; t3 never had one (its launch failed): both
	// have nothing to show.
	got := withoutHidden(teams, map[string]bool{"a": true, "c": true})
	if len(got) != 1 || got[0].ID != "t1" || len(got[0].Members) != 1 || got[0].Members[0].ID != "b" {
		t.Fatalf("%+v", got)
	}
	if got := withoutHidden(teams, nil); len(got) != 2 || got[1].ID != "t2" {
		t.Fatalf("an empty team stays without anything hidden: %+v", got)
	}
}

// After two hand-offs (another program, then another model) the list has
// one conversation, as a real Hub's rows read: the earlier two are its
// history, not rows beside it, and not counted as under it. A search that
// finds only the history still lists it; the Stopped filter asks for no
// handed-off sessions.
func TestLiveConversationsFoldHandoffs(t *testing.T) {
	var queries []string
	only := false
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		rows := `[
			{"id":"b0","name":"lead","task_title":"handoff demo","role":"lead","agent":"fakeb","status":"idle","origin":"handoff","children":1,"messages":6},
			{"id":"36","name":"lead","task_title":"handoff demo","role":"history","agent":"fakeb","status":"handed_off","parent":"b0","origin":"handoff","children":1,"messages":4},
			{"id":"e0","name":"lead","task_title":"handoff demo","role":"history","agent":"fakea","status":"handed_off","parent":"36","origin":"team","messages":2}]`
		if only {
			rows = `[{"id":"e0","name":"lead","role":"history","agent":"fakea","status":"handed_off","parent":"36","origin":"team","messages":2}]`
		}
		fmt.Fprintf(w, `{"conversations":%s}`, rows)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	rows, err := l.List(ctx, ConvFilter{}, "")
	if err != nil || len(rows) != 1 || rows[0].ID != "b0" || rows[0].Children != 0 {
		t.Fatalf("list after two hand-offs: %v %+v", err, rows)
	}
	only = true
	if rows, _ := l.List(ctx, ConvFilter{}, "hello"); len(rows) != 1 || rows[0].ID != "e0" || rows[0].HandedTo == "" {
		t.Fatalf("a search finding only the history: %+v", rows)
	}
	if _, _ = l.List(ctx, ConvFilter{Status: string(StatusStopped)}, ""); strings.Contains(queries[len(queries)-1], "handed_off") {
		t.Fatalf("Stopped asks for handed-off sessions: %q", queries[len(queries)-1])
	}
}

// A row names its team as the workspace does (the team's id, not the Hub's
// task id): the clean-copies dialog asked for "no team k_…".
func TestLiveConversationsTeamID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"conversations":[{"id":"s1","name":"lead","team":"t_1","task_id":"k_1","role":"lead","agent":"claude","status":"idle"},
			{"id":"s2","name":"solo","task_id":"k_2","agent":"codex","status":"idle"}]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	rows, err := l.List(context.Background(), ConvFilter{}, "")
	if err != nil || len(rows) != 2 {
		t.Fatalf("list: %v %+v", err, rows)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.ID] = r.TaskID
	}
	if got["s1"] != "t_1" || got["s2"] != "k_2" {
		t.Fatalf("task ids %v, want s1 t_1 (its team), s2 k_2", got)
	}
}
