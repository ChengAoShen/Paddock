package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// TestLiveSplit runs suggest → preview → split → splits → rejoin against a
// fake agentd with its wire shapes (internal/team/split.go).
func TestLiveSplit(t *testing.T) {
	var mu sync.Mutex
	got := map[string]map[string]any{}
	keep := func(name string, r *http.Request) map[string]any {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		got[name] = m
		mu.Unlock()
		return m
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/s1/split/suggest", func(w http.ResponseWriter, r *http.Request) {
		keep("suggest", r)
		w.Write([]byte(`{"session":"s1","proposals":[{"name":"后端","goal":"handlers","messages":["m1"],"files":["a.go"],"agent":"codex","why":"backend"},
			{"name":"前端","goal":"form","messages":["m2"],"files":[],"agent":"antigravity"}]}`))
	})
	mux.HandleFunc("POST /v1/sessions/s1/split/preview", func(w http.ResponseWriter, r *http.Request) {
		keep("preview", r)
		w.Write([]byte(`{"session":"s1","packs":[{"name":"后端","goal":"handlers","excerpts":[{"message":"m1","role":"assistant","text":"use sessions.Create"}],"diff":"--- a.go","masked":{"token":1},"agent":"codex"},
			{"name":"前端","goal":"form","agent":"antigravity"}]}`))
	})
	mux.HandleFunc("POST /v1/sessions/s1/split", func(w http.ResponseWriter, r *http.Request) {
		keep("split", r)
		w.Write([]byte(`{"ok":true,"split":"sp1","lines":[{"session":"s2","name":"后端","status":"working"},{"session":"s3","name":"前端","status":"working"}]}`))
	})
	mux.HandleFunc("GET /v1/sessions/s1/splits", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"session":"s2","name":"后端","agent":"codex","parent_mode":"lead","card":"c1","status":"done","summary":"handlers in","result":"r1"},
			{"session":"s3","name":"前端","agent":"antigravity","parent_mode":"lead","from":"m2","status":"working","live":"running","turns":3}]`))
	})
	mux.HandleFunc("POST /v1/sessions/s1/rejoin", func(w http.ResponseWriter, r *http.Request) {
		keep("rejoin", r)
		w.Write([]byte(`{"lines":["s2"],"merge":{"ok":true,"session":"s9"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()

	lines, err := l.SuggestSplit(ctx, "s1", SplitSelection{Items: []string{"m1", "m2"}})
	if err != nil || len(lines) != 2 || lines[0].Name != "后端" || lines[0].Agent != "codex" || lines[0].Items[0] != "m1" {
		t.Fatalf("suggest: %v %+v", err, lines)
	}
	lines, err = l.PreviewSplit(ctx, "s1", lines)
	if err != nil || lines[0].Pack == nil || lines[0].Pack.Excerpts[0].Role != "agent" || lines[0].Pack.Excerpts[0].Item != "m1" {
		t.Fatalf("preview: %v %+v", err, lines)
	}
	// The person edits the goal; what agentd made (diff, masking) goes back.
	lines[0].Pack.Goal = "handlers, with expiry"
	ids, err := l.SplitLines(ctx, "s1", SplitRequest{Lines: lines, Parent: "plain", From: "m2"})
	if err != nil || len(ids) != 2 || ids[0] != "s2" {
		t.Fatalf("split: %v %v", err, ids)
	}
	sp := got["split"]
	packs := sp["packs"].([]any)
	p0 := packs[0].(map[string]any)
	if p0["goal"] != "handlers, with expiry" || p0["diff"] != "--- a.go" || p0["masked"] == nil || sp["parent_mode"] != "plain" || sp["from"] != "m2" {
		t.Fatalf("split body %v", sp)
	}
	if ex := p0["excerpts"].([]any)[0].(map[string]any); ex["role"] != "assistant" {
		t.Fatalf("excerpt role back to agentd's: %v", ex)
	}

	st, err := l.SplitState(ctx, "s1")
	if err != nil || st.Mode != "lead" || len(st.Outs) != 2 {
		t.Fatalf("state: %v %+v", err, st)
	}
	if o := st.Outs[0]; o.Status != StatusDone || o.Progress != 1 || o.Result == nil || o.Anchor != "c1" {
		t.Fatalf("done line %+v", o)
	}
	if o := st.Outs[1]; o.Status != StatusRunning || o.Result != nil || o.Anchor != "m2" || o.Progress <= 0 || o.Progress >= 1 {
		t.Fatalf("working line %+v", o)
	}

	merge, err := l.Rejoin(ctx, "s1", RejoinInput{Lines: []string{"s2"}, Code: true})
	if err != nil || merge != "s9" {
		t.Fatalf("rejoin: %v %q", err, merge)
	}
	if rj := got["rejoin"]; rj["code"] != "merge" || rj["conversation"] != "none" {
		t.Fatalf("rejoin body %v", rj)
	}
}
