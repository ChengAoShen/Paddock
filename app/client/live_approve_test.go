package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeApprovals stands in for agentd's approvals API and records every
// request that changes something (method, path, JSON body).
type fakeApprovals struct {
	mu       sync.Mutex
	got      []string // "METHOD path body"
	noGrant  bool     // /mode/revoke answers "no temporary mode to revoke"
	batchBad bool     // the batch fails one id
}

func (f *fakeApprovals) record(r *http.Request) map[string]any {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	f.mu.Lock()
	f.got = append(f.got, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(b))))
	f.mu.Unlock()
	return m
}

func (f *fakeApprovals) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.got
	f.got = nil
	return out
}

const fakeApprovalList = `[
 {"id":"a1","session":"s1","type":"permission","tool_call":{"toolCallId":"t1","title":"Run go test","kind":"execute","rawInput":{"command":"go test ./..."}},
  "options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"always","name":"Always","kind":"allow_always"},{"optionId":"reject","name":"Reject","kind":"reject_once"}],
  "created":"2026-12-08T10:00:00Z","agent":"claude","project":"/src/app","tool":"Bash","kind":"execute","command":"go test ./internal/auth/...","commands":["go test ./internal/auth/..."],"cwd":"/src/app","read_only":false},
 {"id":"a2","session":"s1","type":"permission","tool_call":{"toolCallId":"t2","title":"rm -rf /tmp/x","kind":"execute"},"options":[],"created":"2026-12-08T10:00:01Z",
  "tool":"Bash","kind":"execute","command":"rm -rf /tmp/x","danger":[{"check":"rm-outside-workspace","message":"deletes outside the workspace"}]},
 {"id":"a3","session":"s2","type":"mode","tool_call":{"toolCallId":"t3","title":"Switch mode"},"options":[],"created":"2026-12-08T10:00:02Z",
  "mode_request":{"mode":"edit","from":"ask","reason":"many edits","duration":"30m","source":"tool"}},
 {"id":"a4","session":"s2","type":"question","tool_call":{"toolCallId":"t4","title":"Question"},"options":[],"created":"2026-12-08T10:00:03Z",
  "question":{"message":"A few questions","source":"elicitation","fields":[
   {"key":"db","title":"Database","question":"Which database?","type":"single","options":[{"value":"pg","label":"Postgres"},{"value":"lite","label":"SQLite"}],"other":"db_other"},
   {"key":"tags","title":"Tags","type":"multi","options":[{"value":"a","label":"Alpha"},{"value":"b","label":"Beta"}]},
   {"key":"ok","title":"Proceed?","type":"boolean"},
   {"key":"note","title":"Notes","type":"text"}]}},
 {"id":"a5","session":"s2","type":"question","tool_call":{"toolCallId":"t5","title":"Pick a plan"},
  "options":[{"optionId":"p1","name":"Plan A","kind":"allow_once"},{"optionId":"p2","name":"Plan B","kind":"allow_once"},{"optionId":"no","name":"Neither","kind":"reject_once"}],
  "created":"2026-12-08T10:00:04Z","question":{"message":"Which plan?","choices":true,"source":"permission"}}
]`

func newFakeApprovals(t *testing.T) (*fakeApprovals, *Live) {
	f := &fakeApprovals{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"claude","name":"Claude Code","icon":"claude","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"claude","status":"idle","permission_mode":"edit","created":"2026-12-08T09:00:00Z","updated":"2026-12-08T09:05:00Z"},
			{"id":"s2","agent":"claude","status":"running","permission_mode":"bypass","mode_grant":{"mode":"bypass","previous":"ask","until":"2026-12-08T11:00:00Z","granted":"2026-12-08T10:30:00Z"},"created":"2026-12-08T09:00:00Z","updated":"2026-12-08T09:06:00Z"},
			{"id":"s3","agent":"claude","status":"idle","created":"2026-12-08T09:00:00Z","updated":"2026-12-08T09:04:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"agent":"claude","status":"idle","dir":"/src/app/wt","checkout":"/src/app"}`, r.PathValue("id"))
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, fakeApprovalList) })
	mux.HandleFunc("POST /v1/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("POST /v1/approvals/answer", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.batchBad {
			fmt.Fprint(w, `{"answered":["a1"],"failed":[{"id":"zz","reason":"no pending approval"}]}`)
			return
		}
		fmt.Fprint(w, `{"answered":["a1","a2"]}`)
	})
	mux.HandleFunc("GET /v1/rules", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"r1","decision":"reject","agent":"claude","device":"local","tool":"Bash","command":"rm *","kind":"execute","url":"","team":"t9","source":"manual","hits":3,"created":"2026-12-01T00:00:00Z","updated":"2026-12-02T00:00:00Z"},
			{"id":"r2","decision":"allow","device":"mini","kind":"fetch","url":"go.dev","source":"always","approval":"a0","hits":0,"created":"2026-12-03T00:00:00Z","updated":"2026-12-03T00:00:00Z"}]`)
	})
	mux.HandleFunc("POST /v1/rules", func(w http.ResponseWriter, r *http.Request) {
		m := f.record(r)
		m["id"] = "r9"
		json.NewEncoder(w).Encode(m)
	})
	mux.HandleFunc("PUT /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		m := f.record(r)
		m["id"] = r.PathValue("id")
		json.NewEncoder(w).Encode(m)
	})
	mux.HandleFunc("DELETE /v1/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		fmt.Fprintf(w, `{"id":%q}`, r.PathValue("id"))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode/revoke", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.noGrant {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"no temporary mode to revoke"}`)
			return
		}
		fmt.Fprintf(w, `{"id":%q}`, r.PathValue("id"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL, Name: "hubbox"})
	t.Cleanup(func() { l.Close() })
	return f, l
}

func wantReqs(t *testing.T, f *fakeApprovals, want ...string) {
	t.Helper()
	got := f.take()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("requests\n got %q\nwant %q", got, want)
	}
}

// TestLiveWorkspaceModesAndItems: the sessions' permission modes (edit is
// "edits", a grant's end is ModeUntil) and agentd's items as the pages
// show them (tool, dir, danger, mode requests, questions).
func TestLiveWorkspaceModesAndItems(t *testing.T) {
	_, l := newFakeApprovals(t)
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mode := map[string]Agent{}
	for _, a := range w.Agents {
		mode[a.ID] = a
	}
	if a := mode["s1"]; a.Mode != "edits" || !a.ModeUntil.IsZero() {
		t.Fatalf("s1 %q %v", a.Mode, a.ModeUntil)
	}
	if a := mode["s2"]; a.Mode != "bypass" || !a.ModeUntil.Equal(time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("s2 %q %v", a.Mode, a.ModeUntil)
	}
	if a := mode["s3"]; a.Mode != "" {
		t.Fatalf("s3 %q", a.Mode)
	}
	ap := map[string]Approval{}
	for _, a := range w.Approvals {
		ap[a.ID] = a
	}
	if a := ap["a1"]; a.Kind != "execute" || a.Tool != "Bash" || a.Command != "go test ./internal/auth/..." || a.Dir != "/src/app" || a.Danger || len(a.Options) != 3 {
		t.Fatalf("a1 %+v", a)
	}
	if a := ap["a2"]; !a.Danger {
		t.Fatalf("a2 not dangerous: %+v", a)
	}
	if a := ap["a3"]; a.Kind != "mode" || a.Mode != "edits" || a.Minutes != 30 || a.Reason != "many edits" {
		t.Fatalf("a3 %+v", a)
	}
	a4 := ap["a4"]
	if a4.Kind != "question" || a4.Title != "A few questions" || len(a4.Questions) != 4 {
		t.Fatalf("a4 %+v", a4)
	}
	q := a4.Questions
	if q[0].ID != "db" || q[0].Text != "Which database?" || q[0].Header != "Database" || len(q[0].Options) != 2 || q[0].Options[0].Label != "Postgres" || !q[0].Free || q[0].Multi {
		t.Fatalf("db %+v", q[0])
	}
	if !q[1].Multi || q[1].Free || q[2].Options[0].Label != "Yes" || !q[3].Free {
		t.Fatalf("questions %+v", q)
	}
	a5 := ap["a5"]
	if a5.Kind != "question" || len(a5.Questions) != 1 || a5.Questions[0].ID != "choice" || len(a5.Questions[0].Options) != 2 || a5.Questions[0].Options[1].Label != "Plan B" {
		t.Fatalf("a5 %+v", a5)
	}
}

// TestLiveSetMode: the pill's modes and minutes as agentd takes them;
// Revoke ends a grant, or (no grant) returns to ask.
func TestLiveSetMode(t *testing.T) {
	f, l := newFakeApprovals(t)
	ctx := context.Background()
	if err := l.SetMode(ctx, "s1", "bypass", 30); err != nil {
		t.Fatal(err)
	}
	if err := l.SetMode(ctx, "s1", "edits", 0); err != nil {
		t.Fatal(err)
	}
	if err := l.SetMode(ctx, "s1", "plan", 0); err != nil {
		t.Fatal(err)
	}
	if err := l.SetMode(ctx, "s1", PlanOff+"bypass", 0); err != nil {
		t.Fatal(err)
	}
	if err := l.SetMode(ctx, "s1", "yolo", 0); err == nil {
		t.Fatal("unknown mode taken")
	}
	// Plan is a switch: on over the mode it is in; off back to the mode
	// beneath (named, for a Hub before the switch).
	wantReqs(t, f,
		`POST /v1/sessions/s1/mode {"duration":"30m","mode":"bypass"}`,
		`POST /v1/sessions/s1/mode {"mode":"edit"}`,
		`POST /v1/sessions/s1/mode {"mode":"plan","plan":true}`,
		`POST /v1/sessions/s1/mode {"mode":"bypass","plan":false}`)
	if err := l.RevokeMode(ctx, "s2"); err != nil {
		t.Fatal(err)
	}
	wantReqs(t, f, `POST /v1/sessions/s2/mode/revoke {}`)
	f.noGrant = true
	if err := l.RevokeMode(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	wantReqs(t, f, `POST /v1/sessions/s1/mode/revoke {}`, `POST /v1/sessions/s1/mode {"mode":"ask"}`)
}

// TestLiveRules: agentd's rules both ways; what the form has no field for
// is kept.
func TestLiveRules(t *testing.T) {
	f, l := newFakeApprovals(t)
	ctx := context.Background()
	rs, err := l.ApprovalRules(ctx)
	if err != nil || len(rs) != 2 {
		t.Fatalf("%v %+v", err, rs)
	}
	r1 := rs[0]
	if r1.Decision != "deny" || r1.Pattern != "rm *" || r1.Uses != 3 || r1.Device != "hubbox" || r1.Kind != "execute" || r1.Team != "t9" || r1.Source != "manual" ||
		r1.Updated.IsZero() || r1.Created.IsZero() {
		t.Fatalf("r1 %+v", r1)
	}
	if r2 := rs[1]; r2.Decision != "allow" || r2.Device != "mini" || r2.URL != "go.dev" || r2.Approval != "a0" {
		t.Fatalf("r2 %+v", r2)
	}
	saved, err := l.SaveApprovalRule(ctx, ApprovalRule{Decision: "deny", Tool: "Bash", Pattern: "git push *", Device: "hubbox", Note: "no pushes"})
	if err != nil || saved.ID != "r9" || saved.Decision != "deny" || saved.Pattern != "git push *" || saved.Device != "hubbox" {
		t.Fatalf("%v %+v", err, saved)
	}
	r1.Note = "edited"
	if _, err := l.SaveApprovalRule(ctx, r1); err != nil {
		t.Fatal(err)
	}
	if err := l.DeleteApprovalRule(ctx, "r2"); err != nil {
		t.Fatal(err)
	}
	wantReqs(t, f,
		`POST /v1/rules {"decision":"reject","device":"local","tool":"Bash","command":"git push *","note":"no pushes"}`,
		`PUT /v1/rules/r1 {"id":"r1","decision":"reject","agent":"claude","device":"local","team":"t9","tool":"Bash","kind":"execute","command":"rm *","note":"edited","source":"manual"}`,
		`DELETE /v1/rules/r2`)
}

// TestLiveAnswerWith: scopes, a custom pattern, a reason, a question's
// answers and a choice, a batch.
func TestLiveAnswerWith(t *testing.T) {
	f, l := newFakeApprovals(t)
	ctx := context.Background()
	for _, in := range []AnswerInput{
		{ID: "a1", Decision: "allow_always", Scope: "tool"},
		{ID: "a1", Decision: "allow_always", Scope: "command"},
		{ID: "a1", Decision: "allow_always", Scope: "pattern", Pattern: "go test *"},
		{ID: "a1", Decision: "allow_always", Scope: "pattern"},
		{ID: "a1", Decision: "allow_always", Scope: "session"},
		{ID: "a1", Decision: "reject_once", Reason: "  use make test  "},
		{ID: "a3", Decision: "allow_once"},
		{ID: "a4", Decision: "allow_once", Answers: map[string][]string{"db": {"SQLite", "DuckDB please"}, "tags": {"Alpha", "Beta"}, "ok": {"Yes"}, "note": {"none"}}},
		{ID: "a4", Decision: "reject_once"},
		{ID: "a5", Decision: "allow_once", Answers: map[string][]string{"choice": {"Plan B"}}},
	} {
		if err := l.AnswerWith(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	wantReqs(t, f,
		`POST /v1/approvals/a1 {"decision":"allow_always","scope":"tool"}`,
		`POST /v1/approvals/a1 {"decision":"allow_always","scope":"command"}`,
		`POST /v1/approvals/a1 {"decision":"allow_always","rule":{"agent":"claude","project":"/src/app","command":"go test *"}}`,
		`POST /v1/approvals/a1 {"decision":"allow_always","scope":"prefix"}`,
		`POST /v1/approvals/a1 {"decision":"allow_always","scope":"session"}`,
		`POST /v1/approvals/a1 {"decision":"reject_once","reason":"use make test"}`,
		`POST /v1/approvals/a3 {"decision":"allow_once"}`,
		`POST /v1/approvals/a4 {"decision":"accept","answers":{"db":"lite","db_other":"DuckDB please","note":"none","ok":true,"tags":["a","b"]}}`,
		`POST /v1/approvals/a4 {"decision":"reject_once"}`,
		`POST /v1/approvals/a5 {"decision":"accept","choice":"Plan B"}`)

	if err := l.AnswerBatch(ctx, []string{"a1", "a2"}, "allow_once"); err != nil {
		t.Fatal(err)
	}
	f.batchBad = true
	if err := l.AnswerBatch(ctx, []string{"a1", "zz"}, "reject_once"); err == nil || !strings.Contains(err.Error(), "zz: no pending approval") {
		t.Fatalf("batch error %v", err)
	}
	wantReqs(t, f,
		`POST /v1/approvals/answer {"decision":"allow_once","ids":["a1","a2"]}`,
		`POST /v1/approvals/answer {"decision":"reject_once","ids":["a1","zz"]}`)
}
