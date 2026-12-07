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
