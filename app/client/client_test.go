package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMockIsConsistent(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	ctx := context.Background()
	w, err := m.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tasks := map[string]bool{}
	for _, task := range w.Tasks {
		tasks[task.ID] = true
	}
	agents := map[string]Agent{}
	for _, a := range w.Agents {
		agents[a.ID] = a
	}
	for _, a := range w.Agents {
		if !tasks[a.TaskID] {
			t.Errorf("agent %s has unknown task %s", a.ID, a.TaskID)
		}
		if a.ParentID != "" {
			if _, ok := agents[a.ParentID]; !ok {
				t.Errorf("agent %s has unknown parent %s", a.ID, a.ParentID)
			}
		}
		if a.Icon == "" || a.Status == "" {
			t.Errorf("agent %s lacks icon or status", a.ID)
		}
		d, err := m.Session(ctx, a.ID)
		if err != nil {
			t.Fatalf("session %s: %v", a.ID, err)
		}
		if len(d.Items) == 0 || len(d.Team) == 0 {
			t.Errorf("session %s is empty", a.ID)
		}
	}
	for _, ap := range w.Approvals {
		if _, ok := agents[ap.SessionID]; !ok {
			t.Errorf("approval %s for unknown session", ap.ID)
		}
		if len(ap.Options) == 0 {
			t.Errorf("approval %s has no options", ap.ID)
		}
	}
	// The sample covers what the screens and the brief ask for.
	want := map[string]bool{"openai": false, "claude": false, "githubcopilot": false, "zhipu": false, "minimax": false, "hunyuan": false, "kimi": false, "deepseek": false}
	for _, a := range w.Accounts {
		if _, ok := want[a.Icon]; ok {
			want[a.Icon] = true
		}
	}
	for icon, ok := range want {
		if !ok {
			t.Errorf("no %s account in the sample", icon)
		}
	}
	programs := map[string]bool{}
	for _, a := range w.Agents {
		programs[a.Program] = true
	}
	for _, p := range []string{"claude", "codex", "antigravity"} {
		if !programs[p] {
			t.Errorf("no %s agent in the sample", p)
		}
	}
	for _, d := range w.Deliverables {
		mime, b, err := m.File(ctx, "dlv:"+d.ID)
		if err != nil || len(b) == 0 {
			t.Fatalf("deliverable %s: %v", d.ID, err)
		}
		switch d.Kind {
		case "image":
			if _, err := png.Decode(bytes.NewReader(b)); err != nil {
				t.Errorf("%s is not a PNG: %v", d.ID, err)
			}
		case "pdf":
			if !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b, []byte("startxref")) {
				t.Errorf("%s is not a PDF", d.ID)
			}
		}
		if mime == "" {
			t.Errorf("%s has no type", d.ID)
		}
	}
}

func TestMockActions(t *testing.T) {
	m := NewMock(false)
	m.delay = 10 * time.Millisecond
	defer m.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := m.Changes(ctx)

	// Backend has three requests waiting; it goes on after the last.
	for _, id := range []string{"ap-5", "ap-6", "ap-2"} {
		if err := m.Answer(ctx, id, "allow"); err != nil {
			t.Fatal(err)
		}
	}
	w, _ := m.Workspace(ctx)
	for _, ap := range w.Approvals {
		if ap.ID == "ap-2" {
			t.Fatal("answered approval still pending")
		}
	}
	for _, a := range w.Agents {
		if a.ID == "a-backend" && a.Status != StatusRunning {
			t.Fatalf("backend after approval: %s", a.Status)
		}
	}
	if err := m.Answer(ctx, "ap-2", "allow"); err == nil {
		t.Fatal("answered twice")
	}
	select {
	case <-changes:
	case <-time.After(time.Second):
		t.Fatal("no change after an answer")
	}

	if err := m.Prompt(ctx, "a-lead", PromptInput{Text: "also add a test", Images: []ImageInput{{Data: "iVBORw0KGgo=", Mime: "image/png"}}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	d, _ := m.Session(ctx, "a-lead")
	last := d.Items[len(d.Items)-1]
	if last.Kind != "agent" || !strings.Contains(last.Text, "screenshot") {
		t.Fatalf("no reply to the prompt: %+v", last)
	}

	task, err := m.CreateTask(ctx, NewTask{Prompt: "Add dark mode to settings", Template: "lead-workers",
		Members: []Member{{Program: "claude", Model: "claude-sonnet-5-5"}, {Program: "codex", Model: "gpt-6.2-sol"}}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	w, _ = m.Workspace(ctx)
	if w.Tasks[0].ID != task.ID || w.Tasks[0].Status != StatusRunning {
		t.Fatalf("new task: %+v", w.Tasks[0])
	}
	n := 0
	for _, a := range w.Agents {
		if a.TaskID == task.ID {
			n++
		}
	}
	// As the daemon does: the lead only; the worker is planned until the
	// lead starts it.
	if n != 1 || len(w.Tasks[0].Planned) != 1 {
		t.Fatalf("new task has %d agents, %d planned", n, len(w.Tasks[0].Planned))
	}
	if pa := PlannedAgents(w); len(pa) != 1 || !pa[0].Planned || pa[0].ParentID != w.Tasks[0].Lead || pa[0].Program != "codex" {
		t.Fatalf("planned agents: %+v", pa)
	}
	// A worker the lead starts takes the placeholder's place.
	w.Agents = append(w.Agents, Agent{ID: "w1", TaskID: task.ID, ParentID: w.Tasks[0].Lead, Name: "Reviewer of the tests", Role: RoleWorker, Program: "codex"})
	if left := StillPlanned(w, w.Tasks[0]); len(left) != 0 || len(PlannedAgents(w)) != 0 {
		t.Fatalf("still planned after the lead started a codex worker: %+v", left)
	}
	if _, err := m.CreateTask(ctx, NewTask{Prompt: "x"}); err == nil {
		t.Fatal("task without agents accepted")
	}
}

// fakeHub serves a gateway status and an agentd API like the real ones.
func fakeHub(t *testing.T) (*httptest.Server, *[]string) {
	var answered []string
	events := []AgentdEvent{
		{Seq: 1, Kind: "session", Data: json.RawMessage(`{"id":"s1","status":"starting"}`)},
		{Seq: 2, Kind: "ready", Data: json.RawMessage(`{"models":[{"value":"gpt-6.2-sol","name":"GPT-6.2 Codex"}]}`)},
		{Seq: 3, Kind: "prompt", Data: json.RawMessage(`{"text":"fix the bug","images":[{"hash":"abc","mime":"image/png","size":3}]}`)},
		{Seq: 4, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Look at "}}}`)},
		{Seq: 5, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"poll.go"}}}`)},
		{Seq: 6, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Edit poll.go","kind":"edit","status":"pending","content":[{"type":"diff","path":"poll.go","oldText":"a\nb\n","newText":"a\nc\n"}]}}`)},
		{Seq: 7, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}}`)},
		{Seq: 8, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"plan","entries":[{"content":"Fix","status":"in_progress"}]}}`)},
		{Seq: 9, Kind: "permission", Data: json.RawMessage(`{"id":"p1","session":"s1","tool_call":{"toolCallId":"t2","title":"Run go test","kind":"execute","rawInput":{"command":["go","test","./..."]}},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"}]}`)},
		{Seq: 10, Kind: "resolved", Data: json.RawMessage(`{"id":"p1","outcome":"selected","option_id":"allow","kind":"allow_once"}`)},
		{Seq: 11, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: "}}}`)},
		{Seq: 12, Kind: "update", Data: json.RawMessage(`{"sessionId":"x","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"fixed."}}}`)},
		{Seq: 13, Kind: "turn_end", Data: json.RawMessage(`{"stop_reason":"end_turn"}`)},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /paddock/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"providers":[{"id":"codex","kind":"codex","accounts":[{"id":"me","label":"ChatGPT","plan":"pro","own":true,"requests":3,"tokens_in":10,"tokens_out":5,
			"windows":{"primary":{"kind":"5h","used_percent":42,"window_minutes":300},"secondary":{"kind":"week","used_percent":7}}}]},
			{"id":"deepseek","kind":"openai","accounts":[{"id":"key1","label":"DeepSeek","requests":0,"tokens_in":0,"tokens_out":0,"windows":{"balance":{"kind":"balance","used_percent":0,"balance":12.5,"currency":"CNY"}}}]}],
			"groups":[{"id":"coding","models":["codex/gpt-6.2-sol"],"strategy":"smart"}],"cost_usd":1.5,"cost_cny":10.8,"cny_per_usd":7.2}`)
	})
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"codex","name":"Codex","icon":"codex","command":"codex-acp","installed":true},{"id":"qwen","name":"Qwen Code","icon":"qwen","command":"qwen","installed":false}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"codex","agent_name":"Codex","icon":"codex","dir":"/src/paddock","repo":"/src/paddock","branch":"paddock/s1","gateway":true,"only":"codex","status":"waiting","turns":1,"created":"2026-12-06T10:00:00Z","updated":"2026-12-06T10:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/usage", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"session":"s1","used":27733,"size":1000000,"cost":{"amount":0.0657,"currency":"USD"},"input_tokens":110726,"output_tokens":121,"cached_tokens":97020}`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"p2","session":"s1","tool_call":{"toolCallId":"t3","title":"Run npm test","kind":"execute","rawInput":{"command":"npm test"}},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"reject","name":"Reject","kind":"reject_once"}],"created":"2026-12-06T10:05:00Z"}]`)
	})
	mux.HandleFunc("POST /v1/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Decision string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		answered = append(answered, r.PathValue("id")+"="+body.Decision)
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/checkpoints", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"session":"s1","n":1,"commit":"abc","time":"2026-12-06T10:01:00Z","message":"before turn 1"}]`)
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
	mux.HandleFunc("POST /v1/sessions/{id}/prompt", func(w http.ResponseWriter, r *http.Request) {
		var p AgentdPrompt
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil || p.Text == "" {
			http.Error(w, `{"error":"bad prompt"}`, 400)
			return
		}
		fmt.Fprint(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &answered
}

func TestLive(t *testing.T) {
	srv, answered := fakeHub(t)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	w, err := l.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !w.Hub.Gateway || !w.Hub.Agentd {
		t.Fatalf("hub %+v", w.Hub)
	}
	if len(w.Accounts) != 2 || w.Accounts[0].Icon != "openai" || len(w.Accounts[0].Windows) != 2 || w.Accounts[0].Windows[0].Kind != "5h" {
		t.Fatalf("accounts %+v", w.Accounts)
	}
	if !w.Accounts[0].Own || w.Accounts[1].Own {
		t.Fatalf("own sign-in: %+v", w.Accounts)
	}
	if w.Accounts[1].Icon != "deepseek" || w.Accounts[1].Category != "payg" || w.Accounts[1].Windows[0].Balance != 12.5 {
		t.Fatalf("deepseek %+v", w.Accounts[1])
	}
	if len(w.Tasks) != 1 || w.Agents[0].Status != StatusWaiting || w.Agents[0].Icon != "codex" {
		t.Fatalf("tasks %+v agents %+v", w.Tasks, w.Agents)
	}
	// agentd says "gateway" (and "only"), never "direct": a session
	// through the gateway on Codex's accounts is not direct.
	if a := w.Agents[0]; a.Direct || a.Only != "codex" {
		t.Fatalf("route %+v", a)
	}
	if len(w.Approvals) != 1 || w.Approvals[0].Command != "npm test" || len(w.Approvals[0].Options) != 2 {
		t.Fatalf("approvals %+v", w.Approvals)
	}
	if len(w.Programs) != 2 || w.Programs[1].Installed {
		t.Fatalf("programs %+v", w.Programs)
	}

	d, err := l.Session(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	// A session of no team has its stored usage: tokens, cost, context.
	if a := d.Agent; a.TokensIn != 110726 || a.TokensOut != 121 || a.TokensCached != 97020 || a.CostUSD != 0.0657 || a.ContextUsed != 27733 || a.ContextSize != 1000000 {
		t.Fatalf("usage %+v", a)
	}
	kinds := []string{}
	for _, it := range d.Items {
		kinds = append(kinds, it.Kind)
	}
	if got := strings.Join(kinds, ","); got != "user,thought,tool,permission,agent" {
		t.Fatalf("items %s", got)
	}
	if d.Items[0].Images[0].URL != "att:abc" {
		t.Fatalf("image url %q", d.Items[0].Images[0].URL)
	}
	if d.Items[1].Text != "Look at poll.go" || d.Items[4].Text != "Done: fixed." {
		t.Fatalf("chunks not merged: %q %q", d.Items[1].Text, d.Items[4].Text)
	}
	tool := d.Items[2].Tool
	if tool.Status != "completed" || !strings.Contains(tool.Diff, "-b\n+c") {
		t.Fatalf("tool %+v", tool)
	}
	if !strings.Contains(d.Items[3].Text, "allow once") || d.Items[3].Approval != "" || d.Items[3].Tool.Input != "go test ./..." {
		t.Fatalf("permission %+v", d.Items[3])
	}
	if len(d.Files) != 1 || d.Files[0].Added != 1 || d.Files[0].Removed != 1 {
		t.Fatalf("files %+v", d.Files)
	}
	if len(d.Plan) != 1 || len(d.Checkpoints) != 1 || len(d.Models) != 1 {
		t.Fatalf("plan %v checkpoints %v models %v", d.Plan, d.Checkpoints, d.Models)
	}

	if err := l.Answer(ctx, "p2", "allow_once"); err != nil {
		t.Fatal(err)
	}
	if len(*answered) != 1 || (*answered)[0] != "p2=allow_once" {
		t.Fatalf("answered %v", *answered)
	}
	if err := l.Prompt(ctx, "s1", PromptInput{Text: "thanks"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Prompt(ctx, "s1", PromptInput{}); err == nil || !strings.Contains(err.Error(), "bad prompt") {
		t.Fatalf("empty prompt: %v", err)
	}
}

func TestLiveDown(t *testing.T) {
	l := NewLive(LiveOptions{Gateway: "http://127.0.0.1:1", Agentd: "http://127.0.0.1:1"})
	defer l.Close()
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w.Hub.Online || len(w.Notices) < 2 {
		t.Fatalf("down: %+v", w)
	}
}

func TestReadSSE(t *testing.T) {
	in := "id: 1\ndata: {\"a\":1}\n\n: comment\ndata: line1\ndata: line2\n\ndata: tail"
	var got []string
	_ = ReadSSE(strings.NewReader(in), func(b []byte) bool { got = append(got, string(b)); return true })
	if strings.Join(got, "|") != `{"a":1}|line1`+"\n"+`line2|tail` {
		t.Fatalf("%q", got)
	}
}

func TestUnifiedDiff(t *testing.T) {
	d := UnifiedDiff("x.go", "a\nb\nc\nd\n", "a\nb\nC\nd\n")
	if !strings.Contains(d, "-c\n+C\n") || !strings.Contains(d, "@@ -1,4 +1,4 @@") {
		t.Fatal(d)
	}
	if d := UnifiedDiff("new.go", "", "x\n"); !strings.Contains(d, "--- /dev/null") || !strings.Contains(d, "+x") {
		t.Fatal(d)
	}
}

func TestIconFor(t *testing.T) {
	for in, want := range map[string]string{"codex": "openai", "zhipu-coding": "zhipu", "kimi-code": "kimi", "glm-5.3": "zhipu", "claude-sonnet-5-5": "claude", "deepseek-v4-pro": "deepseek"} {
		if got := IconFor(in); got != want {
			t.Errorf("IconFor(%q) = %q, want %q", in, got, want)
		}
	}
}
