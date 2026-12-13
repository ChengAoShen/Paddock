package team

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/browser"
	"paddock/internal/config/hometest"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

const busEnv = "PADDOCK_TEST_BUS"

func TestMain(m *testing.M) {
	// The browser's server, started by the MCP server (browser_test.go).
	if os.Getenv(browser.EnvHome) != "" {
		fakeBrowserMain()
		return
	}
	// The MCP server is started by the fake agent, whose environment marks
	// it as the agent: check for the server first.
	if os.Getenv(busEnv) == "1" {
		if err := mcpbus.Main(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if acptest.IsAgent() {
		acptest.Main()
		return
	}
	os.Exit(hometest.Run(m))
}

// fakeGateway answers like Paddock's gateway: a model list, Messages
// completions (summaries, ask, vision) and Responses image generation.
// noSubscription makes fakeGateway's pool have no subscription account
// (/paddock/pool/summary lists only a pay-as-you-go key); by default it
// has one, so the Secretary Bot may be turned on.
var noSubscription atomic.Bool

func fakeGateway(t testing.TB) *httptest.Server {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake-image"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"codex/gpt-6-sol","owned_by":"codex"},{"id":"codex/gpt-6-luna","owned_by":"codex"}]}`)
		case "/paddock/pool/summary":
			if noSubscription.Load() {
				io.WriteString(w, `{"providers":[{"id":"openai","kind":"openai","billing_kind":"payg","healthy_accounts":1}]}`)
			} else {
				io.WriteString(w, `{"providers":[{"id":"codex","kind":"codex","billing_kind":"plan","healthy_accounts":1}]}`)
			}
		case "/v1/messages":
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Content []map[string]any `json:"content"`
				} `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			text := "SUMMARY-OK model=" + req.Model
			for _, c := range req.Messages[0].Content {
				if c["type"] == "image" {
					text += " saw-image"
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}})
		case "/v1/responses":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			tools, _ := req["tools"].([]any)
			if len(tools) == 0 {
				http.Error(w, "no tools", 400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: response.created\ndata: {\"type\":\"response.created\"}\n\n")
			fmt.Fprintf(w, "event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"image_generation_call\",\"result\":%q,\"revised_prompt\":\"a cat\"}}\n\n", png)
			fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\"}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type env struct {
	m   *agentd.Manager
	h   *Hub
	gw  *httptest.Server
	api *httptest.Server
}

func newEnv(t testing.TB) *env {
	t.Helper()
	home := t.TempDir()
	reg, err := agentd.LoadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	fakeEnv := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		fakeEnv[k] = v
	}
	// Two "vendors" of the same fake.
	reg.Add(agentd.Agent{ID: "fake", Name: "Fake", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	reg.Add(agentd.Agent{ID: "fake2", Name: "Fake Two", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	m, err := agentd.New(agentd.Options{Home: home, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	gw := fakeGateway(t)
	h, err := Attach(m, Options{Home: home, MCPCommand: os.Args[0], MCPArgs: []string{"-test.run=^$"}, MCPEnv: []string{busEnv + "=1"},
		Gateway: gw.URL})
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(m.Handler())
	t.Cleanup(func() {
		api.Close()
		m.Close()
		h.Close()
	})
	return &env{m: m, h: h, gw: gw, api: api}
}

func gitRepo(t *testing.T) string {
	t.Helper()
	// Avoid t.TempDir's single-shot RemoveAll racing a background git
	// worktree/checkpoint child still exiting after m.Close on macOS.
	dir, err := os.MkdirTemp("", "paddock-team-repo-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(3 * time.Second)
		for {
			if err := os.RemoveAll(dir); err == nil || time.Now().After(deadline) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (e *env) idle(t *testing.T, id string, turns int) {
	t.Helper()
	waitFor(t, "session "+id+" idle", 30*time.Second, func() bool {
		meta, err := e.m.Session(id)
		if err != nil || meta.Status != agentd.StatusIdle {
			return false
		}
		ends := 0
		for _, ev := range e.h.readLog(id) {
			if ev.Kind == agentd.EventTurnEnd {
				ends++
			}
		}
		return ends >= turns
	})
	e.h.Flush()
}

func (e *env) get(t *testing.T, path string, v any) {
	t.Helper()
	res, err := http.Get(e.api.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d %s", path, res.StatusCode, b)
	}
	if v != nil {
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("GET %s: %v: %s", path, err, b)
		}
	}
}

func (e *env) post(t *testing.T, path string, body, v any) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(e.api.URL+path, "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("POST %s: %d %s", path, res.StatusCode, rb)
	}
	if v != nil {
		if err := json.Unmarshal(rb, v); err != nil {
			t.Fatalf("POST %s: %v: %s", path, err, rb)
		}
	}
}

func args(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

// A lead delegates to two workers of different "vendors" who message each
// other through the bus, share, present, run a sub-agent and report back.
func TestTeamFlow(t *testing.T) {
	repo := gitRepo(t) // before newEnv: cleanups run last-first, sessions must stop before the repo goes
	e := newEnv(t)
	ctx := context.Background()

	alice := acptest.Script(
		acptest.Step{Tool: "send_message", Args: args(map[string]string{"to": "bob", "text": "hi bob, the API is /x"})},
		acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"from": "bob", "timeout_seconds": 30})},
		acptest.Step{Write: "notes.md", Content: "# Notes\n"},
		acptest.Step{Subagent: "Explore the code", Result: "found the handler"},
		acptest.Step{Tool: "present", Args: args(map[string]string{"path": "notes.md", "title": "Alice's notes"})},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "alice finished"})},
	)
	bob := acptest.Script(
		acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"from": "alice", "timeout_seconds": 30})},
		acptest.Step{Tool: "send_message", Args: args(map[string]string{"to": "alice", "text": "thanks alice"})},
		acptest.Step{Tool: "list_teammates"},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "bob finished"})},
	)
	lead := acptest.Script(
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": bob, "agent": "fake2", "name": "bob", "role": "backend"})},
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": alice, "agent": "fake", "name": "alice", "role": "frontend"})},
		acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"from": "alice", "timeout_seconds": 30})},
		acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"from": "bob", "timeout_seconds": 30})},
		acptest.Step{Tool: "send_message", Args: args(map[string]string{"to": "you", "text": "all done"})},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "team finished"})},
	)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Build it", Description: lead, Dir: repo, Template: TemplateLead,
		Lead: MemberSpec{Agent: "fake"}, Workers: []MemberSpec{{Agent: "fake2", Role: "backend"}}, AutoApprove: true}, &ts)
	if ts.Lead == "" || ts.Template != TemplateLead || ts.TaskInfo == nil || ts.TaskInfo.Title != "Build it" {
		t.Fatalf("team %+v", ts)
	}
	waitFor(t, "lead's done report", 60*time.Second, func() bool {
		x, _ := e.h.db.Session(ts.Lead)
		return x.ReportStatus == "done"
	})
	e.idle(t, ts.Lead, 1)

	ms, _ := e.h.members(ts.ID)
	byName := map[string]store.Session{}
	for _, x := range ms {
		byName[x.Name] = x
	}
	a, b := byName["alice"], byName["bob"]
	if len(ms) != 3 || a.Parent != ts.Lead || b.Parent != ts.Lead || a.Agent != "fake" || b.Agent != "fake2" {
		t.Fatalf("members %+v", ms)
	}
	realRepo, _ := filepath.EvalSymlinks(repo)
	if a.Branch == "" || a.Worktree == "" || a.Worktree == b.Worktree || filepath.Dir(a.Worktree) != filepath.Join(realRepo, ".paddock", "worktrees") {
		t.Errorf("worktrees %q %q", a.Worktree, b.Worktree)
	}
	if _, err := os.Stat(filepath.Join(a.Worktree, "notes.md")); err != nil {
		t.Error("alice's file not in her worktree")
	}

	// The messages went through the bus.
	var msgs []store.BusMessage
	e.get(t, "/v1/teams/"+ts.ID+"/messages", &msgs)
	want := map[string]bool{"hi bob, the API is /x": false, "thanks alice": false, "all done": false}
	reports := 0
	for _, m := range msgs {
		if _, ok := want[m.Text]; ok {
			want[m.Text] = true
		}
		if m.Kind == "report" {
			reports++
		}
		if m.Text == "hi bob, the API is /x" && (m.From != a.ID || m.To != b.ID) {
			t.Errorf("alice->bob %+v", m)
		}
	}
	for k, ok := range want {
		if !ok {
			t.Errorf("no message %q in %+v", k, msgs)
		}
	}
	if reports < 3 {
		t.Errorf("reports %d", reports)
	}
	var inbox []store.BusMessage
	e.get(t, "/v1/inbox?unread=1", &inbox)
	if len(inbox) == 0 {
		t.Error("human inbox empty")
	}

	// The lead's conversation is in the store as a tree with the tool calls.
	var conv struct {
		Head     string          `json:"head"`
		Messages []store.Message `json:"messages"`
	}
	e.get(t, "/v1/sessions/"+ts.Lead+"/messages", &conv)
	if len(conv.Messages) < 2 || conv.Messages[0].Role != "user" || conv.Head != conv.Messages[len(conv.Messages)-1].ID {
		t.Fatalf("lead conversation %+v", conv)
	}
	tools := 0
	for _, blk := range conv.Messages[1].Content {
		if blk.Type == "tool_use" && strings.HasPrefix(blk.Name, "paddock.") {
			tools++
		}
	}
	if tools != 6 {
		t.Errorf("lead tool calls %d: %+v", tools, conv.Messages[1].Content)
	}

	// Tree: lead → alice (→ sub-agent), bob.
	var tree []*Node
	e.get(t, "/v1/teams/"+ts.ID+"/tree", &tree)
	if len(tree) != 1 || tree[0].Session != ts.Lead || len(tree[0].Children) != 2 {
		t.Fatalf("tree %+v", tree)
	}
	var sub *Node
	for _, c := range tree[0].Children {
		if c.Name == "alice" && len(c.Children) == 1 {
			sub = c.Children[0]
		}
	}
	if sub == nil || sub.Kind != store.KindSubagent || sub.Status != "done" || sub.Title != "Explore the code" || sub.Summary != "found the handler" {
		t.Errorf("sub-agent %+v", sub)
	}

	// Both delegates used the default one-shot policy. Their work and
	// conversations remain available after their processes close.
	for _, member := range []store.Session{a, b} {
		waitFor(t, member.Name+" asleep after reporting done", 30*time.Second, func() bool {
			meta, err := e.m.Session(member.ID)
			return err == nil && meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle
		})
	}
	// Alice's notes are the team's only deliverable.
	checkpoints, err := e.m.Checkpoints(a.ID)
	if err != nil || len(checkpoints) == 0 {
		t.Fatalf("alice's checkpoints: %v, %v", checkpoints, err)
	}
	diff, err := e.m.Diff(a.ID, checkpoints[0].N)
	if err != nil || !strings.Contains(diff, "notes.md") {
		t.Fatalf("alice's review diff: %q, %v", diff, err)
	}
	var ds []store.Deliverable
	e.get(t, "/v1/deliverables?team="+ts.ID, &ds)
	var notes store.Deliverable
	for _, d := range ds {
		if strings.HasSuffix(d.Path, "notes.md") {
			notes = d
		}
	}
	if notes.ID == "" || notes.Title != "Alice's notes" || notes.Kind != "markdown" || notes.Latest != 1 {
		t.Fatalf("notes deliverable %+v (all %+v)", notes, ds)
	}
	if len(ds) != 1 {
		t.Errorf("expected only notes, got %+v", ds)
	}
	res, err := http.Get(e.api.URL + "/v1/deliverables/" + notes.ID + "/content")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "# Notes\n" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/markdown") {
		t.Errorf("content %q %s", body, res.Header.Get("Content-Type"))
	}

	// Simulate a saved turn diff from an earlier release.
	if _, _, err := e.h.db.AddDeliverable(store.Deliverable{Team: ts.ID, Session: a.ID, Kind: "diff", URL: "diff://" + a.ID}, store.Version{Hash: "legacy-diff", Source: "auto"}); err != nil {
		t.Fatal(err)
	}
	// Board status and the event streams.
	e.get(t, "/v1/teams/"+ts.ID, &ts)
	if ts.State != "done" || len(ts.Members) != 3 || ts.Messages < 5 || ts.Deliverables != 1 {
		t.Errorf("status %+v", ts)
	}
	evs, _ := e.h.db.TeamEvents(ts.ID, 0)
	kinds := map[string]int{}
	for _, ev := range evs {
		kinds[ev.Kind]++
		if ev.Kind == "deliverable" && strings.Contains(string(ev.Data), "diff://") {
			t.Errorf("turn emitted a diff deliverable: %s", ev.Data)
		}
	}
	for _, k := range []string{"member", "message", "report", "deliverable", "subagent", "status", "waiting"} {
		if kinds[k] == 0 {
			t.Errorf("no %s team event (%v)", k, kinds)
		}
	}
	sctx, cancel := context.WithCancel(ctx)
	ch, _ := e.m.Events(sctx, b.ID, 0)
	sawBus := false
	for ev := range ch {
		if ev.Kind == agentd.EventBus {
			sawBus = true
			cancel()
		}
		if ev.Kind == agentd.EventTurnEnd {
			cancel()
		}
	}
	cancel()
	if !sawBus {
		t.Error("bob's event log has no bus event")
	}

	// The human talks to a sleeping worker, which wakes to handle the message.
	var sent store.BusMessage
	e.post(t, "/v1/teams/"+ts.ID+"/messages", map[string]string{"to": "bob", "text": "ping from the board"}, &sent)
	waitFor(t, "bob answering the board", 20*time.Second, func() bool {
		e.h.Flush()
		hist, _ := e.h.db.History(b.ID)
		return len(hist) > 0 && strings.Contains(hist[len(hist)-1].Text(), "ping from the board")
	})

	// Merge: the lead is asked to merge both workers' snapshots.
	var mr OpResult
	e.post(t, "/v1/teams/"+ts.ID+"/merge", MergeRequest{Sessions: []string{a.ID, b.ID}}, &mr)
	if mr.Session != ts.Lead {
		t.Errorf("merge into %+v", mr)
	}
	waitFor(t, "merge prompt", 20*time.Second, func() bool {
		e.h.Flush()
		hist, _ := e.h.db.History(ts.Lead)
		for _, m := range hist {
			if m.Role == "user" && strings.Contains(m.Text(), "[Paddock team] Merge the work") && strings.Contains(m.Text(), "commit ") {
				return true
			}
		}
		return false
	})
}

func turnScript(steps ...acptest.Step) agentd.PromptRequest {
	return agentd.PromptRequest{Text: acptest.Script(steps...)}
}

func TestForkRewindHandoff(t *testing.T) {
	repo := gitRepo(t) // before newEnv: cleanups run last-first, sessions must stop before the repo goes
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	id := meta.ID
	e.m.Prompt(ctx, id, turnScript(acptest.Step{Write: "a.txt", Content: "one"}))
	e.idle(t, id, 1)
	e.m.Prompt(ctx, id, turnScript(acptest.Step{Write: "b.txt", Content: "two"}))
	e.idle(t, id, 2)
	hist, _ := e.h.db.History(id)
	if len(hist) != 4 || hist[2].Role != "user" || hist[2].Checkpoint == 0 || hist[0].Checkpoint == 0 {
		t.Fatalf("history %+v", hist)
	}
	u2, a1 := hist[2], hist[1]
	// By time: nothing before the first message; the last at or before t.
	if got := e.h.messageAt(id, hist[0].Created.Add(-time.Hour)); got != "" {
		t.Errorf("messageAt before the start = %q", got)
	}
	if got := e.h.messageAt(id, hist[3].Created); got != hist[3].ID {
		t.Errorf("messageAt the end = %q", got)
	}
	if got, _ := e.h.db.Message(e.h.messageAt(id, a1.Created)); got.Created.After(a1.Created.Add(500 * time.Millisecond)) {
		t.Errorf("messageAt %v picked %+v", a1.Created, got)
	}

	// Fork at the first answer, into the other "vendor": files as after
	// turn 1, history copied, the earlier conversation handed over.
	var fr OpResult
	e.post(t, "/v1/sessions/"+id+"/fork", ForkRequest{Message: a1.ID, Agent: "fake2", Prompt: acptest.Script(acptest.Step{Say: "forked ok"})}, &fr)
	e.idle(t, fr.Session, 1)
	if b, _ := os.ReadFile(filepath.Join(fr.Worktree, "a.txt")); string(b) != "one" {
		t.Errorf("fork a.txt = %q", b)
	}
	if _, err := os.Stat(filepath.Join(fr.Worktree, "b.txt")); err == nil {
		t.Error("fork has b.txt from after the fork point")
	}
	fh, _ := e.h.db.History(fr.Session)
	if len(fh) != 4 || fh[1].Origin != a1.ID || fh[2].Content[0].Type != "context" || !strings.Contains(fh[2].Content[0].Text, "[Paddock handoff] This conversation is a branch") ||
		!strings.Contains(fh[3].Text(), "forked ok") {
		t.Fatalf("fork history %+v", fh)
	}
	fx, _ := e.h.db.Session(fr.Session)
	if fx.Parent != id || fx.ForkedFrom != a1.ID || fx.Origin != "fork" || fx.Agent != "fake2" {
		t.Errorf("fork row %+v", fx)
	}

	// Rewind to before turn 2: b.txt goes, the tree pointer moves back,
	// the undone turn stays in the tree, the agent is told.
	var rr OpResult
	e.post(t, "/v1/sessions/"+id+"/rewind", RewindRequest{Message: u2.ID}, &rr)
	if rr.Head != a1.ID || rr.Restored != u2.Checkpoint {
		t.Errorf("rewind %+v", rr)
	}
	if _, err := os.Stat(filepath.Join(meta.Dir, "b.txt")); err == nil {
		t.Error("rewind kept b.txt")
	}
	if b, _ := os.ReadFile(filepath.Join(meta.Dir, "a.txt")); string(b) != "one" {
		t.Error("rewind lost a.txt")
	}
	e.m.Prompt(ctx, id, turnScript(acptest.Step{Say: "after rewind"}))
	e.idle(t, id, 3)
	hist, _ = e.h.db.History(id)
	all, _ := e.h.db.Messages(id)
	if len(hist) != 4 || hist[2].Parent != a1.ID || len(all) != 6 {
		t.Fatalf("after rewind: history %d all %d", len(hist), len(all))
	}
	if hist[2].Content[0].Type != "context" || !strings.Contains(hist[2].Content[0].Text, "[Paddock handoff] The person rewound") {
		t.Errorf("rewind note %+v", hist[2].Content)
	}

	// Handoff to the same agent: it loads the agent's own session.
	var hr OpResult
	e.post(t, "/v1/sessions/"+id+"/handoff", HandoffRequest{Agent: "fake"}, &hr)
	if hr.Mode != "load" {
		t.Errorf("handoff mode %+v", hr)
	}
	waitFor(t, "handoff ready", 20*time.Second, func() bool {
		m, err := e.m.Session(hr.Session)
		return err == nil && m.Status == agentd.StatusIdle
	})
	old, _ := e.h.db.Session(id)
	nw, _ := e.h.db.Session(hr.Session)
	// The new one takes the old one's place; the old one is history below it.
	if old.Status != "handed_off" || old.Role != RoleHistory || old.Parent != hr.Session || nw.Parent != "" || nw.Dir != meta.Dir || nw.Origin != "handoff" {
		t.Errorf("handoff rows old=%+v new=%+v", old, nw)
	}
	if m, _ := e.m.Session(hr.Session); m.ACPSession != meta.ACPSession && meta.ACPSession != "" {
		t.Errorf("did not load the ACP session: %q vs %q", m.ACPSession, meta.ACPSession)
	}

	// Summary handoff to the other vendor: a cheap model (through the
	// gateway) writes the note.
	var sr OpResult
	e.post(t, "/v1/sessions/"+hr.Session+"/handoff", HandoffRequest{Agent: "fake2", How: "summary", Note: acptest.Script(acptest.Step{Say: "took over"})}, &sr)
	if sr.Mode != "summary" {
		t.Errorf("summary handoff %+v", sr)
	}
	e.idle(t, sr.Session, 1)
	sh, _ := e.h.db.History(sr.Session)
	last := sh[len(sh)-2]
	if last.Role != "user" || !strings.Contains(last.Content[0].Text, "SUMMARY-OK model=codex/gpt-6-luna") {
		t.Errorf("summary handoff context %+v", last)
	}

	// Full handoff across vendors: history as context.
	var xr OpResult
	e.post(t, "/v1/sessions/"+sr.Session+"/handoff", HandoffRequest{Agent: "fake"}, &xr)
	if xr.Mode != "history" {
		t.Errorf("cross-vendor handoff %+v", xr)
	}

	// Split: two forks own one item each; the session leads a team.
	var sp OpResult
	e.post(t, "/v1/sessions/"+fr.Session+"/split", SplitRequest{Items: []string{"the UI", "the tests"}, Agent: "fake"}, &sp)
	if len(sp.Sessions) != 2 {
		t.Fatalf("split %+v", sp)
	}
	lead, _ := e.h.db.Session(fr.Session)
	part, _ := e.h.db.Session(sp.Sessions[0])
	if lead.Team == "" || part.Team != lead.Team || part.Role != "worker" || part.Origin != "split" || part.Parent != lead.ID {
		t.Errorf("split rows lead=%+v part=%+v", lead, part)
	}
	var tree Node
	e.get(t, "/v1/sessions/"+id+"/tree", &tree)
	if len(tree.Children) != 1 || tree.Children[0].Session != fr.Session { // its fork; its successor is above it, not below
		t.Errorf("session tree %+v", tree)
	}
	e.get(t, "/v1/sessions/"+xr.Session+"/tree", &tree)
	if len(tree.Children) != 1 || tree.Children[0].Session != sr.Session || tree.Children[0].Role != RoleHistory {
		t.Errorf("session tree %+v", tree)
	}
}

// A fork or handoff of a direct session is direct too, though the
// agent's default is the pool; a "history" handoff to the same agent
// starts a copy with the transcript rather than loading its session.
func TestDerivedKeepsRoute(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir(), Direct: true, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Prompt(ctx, meta.ID, turnScript(acptest.Step{Say: "hello"}))
	e.idle(t, meta.ID, 1)
	var fr OpResult
	e.post(t, "/v1/sessions/"+meta.ID+"/fork", ForkRequest{Prompt: acptest.Script(acptest.Step{Say: "forked"})}, &fr)
	if fm, err := e.m.Session(fr.Session); err != nil || fm.Gateway {
		t.Fatalf("fork of a direct session: %+v %v", fm, err)
	}
	var hr OpResult
	e.post(t, "/v1/sessions/"+meta.ID+"/handoff", HandoffRequest{Agent: "fake", How: "history"}, &hr)
	if hr.Mode != "history" {
		t.Fatalf("history handoff %+v", hr)
	}
	hm, err := e.m.Session(hr.Session)
	if err != nil || hm.Gateway || (hm.ACPSession != "" && hm.ACPSession == meta.ACPSession) {
		t.Fatalf("history handoff: %+v %v", hm, err)
	}
}

// A team made with a way to the models (Only, Pool) starts its lead that
// way and keeps it in the settings its teammates follow; Only wins over
// Direct and Pool given with it.
func TestCreateTeamKeepsRoute(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		req       CreateTeamRequest
		gateway   bool
		only      string
		pool, dir bool
	}{
		{CreateTeamRequest{Only: "claude", Direct: true, Pool: true}, true, "claude", false, false},
		{CreateTeamRequest{Pool: true}, true, "", true, false},
		{CreateTeamRequest{Direct: true, Pool: true}, false, "", false, true},
	} {
		req := c.req
		req.Title, req.Description, req.Dir, req.Template = "Route", acptest.Script(acptest.Step{Say: "ok"}), t.TempDir(), TemplateSingle
		req.Lead = MemberSpec{Agent: "fake"}
		var ts TeamStatus
		e.post(t, "/v1/teams", req, &ts)
		meta, err := e.m.Session(ts.Lead)
		if err != nil || meta.Gateway != c.gateway || meta.Only != c.only {
			t.Fatalf("%+v: lead %+v %v", c.req, meta, err)
		}
		if set := e.h.settings(ts.ID); set.Only != c.only || set.Pool != c.pool || set.Direct != c.dir {
			t.Fatalf("%+v: settings %+v", c.req, set)
		}
	}
}

func TestCapabilityTools(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t)
	meta, err := e.m.Create(context.Background(), agentd.CreateRequest{Agent: "fake", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	ctx := context.Background()
	call := func(tool string, a any) mcpbus.Result {
		t.Helper()
		r, err := e.h.Call(ctx, meta.ID, tool, args(a))
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return r
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/html/" {
			io.WriteString(w, `<html><body><div class="result results_links"><h2><a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2F&rut=x">The Go docs</a></h2>
				<a class="result__snippet">Documentation for <b>Go</b>.</a></div></body></html>`)
			return
		}
		io.WriteString(w, `<html><head><title>Hello page</title><script>var x=1</script></head><body><nav>Home | About</nav>
			<article><h1>Big news</h1><p>Paddock runs <b>agent</b> teams across vendors, with a shared bus and a store.</p>
			<p>See <a href="/more">more</a>.</p><pre>go test ./...</pre><p>`+strings.Repeat("Filler text. ", 20)+`</p></article><footer>(c) x</footer></body></html>`)
	}))
	defer page.Close()

	r := call("web_fetch", map[string]string{"url": page.URL + "/a"})
	got := r.Joined()
	for _, want := range []string{"# Hello page", "# Big news", "**agent**", "[more](" + page.URL + "/more)", "```\ngo test ./...\n```"} {
		if !strings.Contains(got, want) {
			t.Errorf("web_fetch lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "var x") || strings.Contains(got, "About") || strings.Contains(got, "(c) x") {
		t.Errorf("web_fetch kept chrome:\n%s", got)
	}

	e.h.opts.Search = &DuckDuckGo{HTTP: http.DefaultClient, Base: page.URL + "/html/"}
	r = call("web_search", map[string]string{"query": "go docs"})
	if !strings.Contains(r.Joined(), "The Go docs\n   https://go.dev/doc/\n   Documentation for Go.") {
		t.Errorf("web_search %q", r.Joined())
	}

	r = call("generate_image", map[string]string{"prompt": "a cat"})
	if r.IsError || len(r.Content) != 2 || r.Content[1].Type != "image" || !strings.Contains(r.Joined(), "Revised prompt: a cat") {
		t.Fatalf("generate_image %+v", r)
	}
	imgs, _ := filepath.Glob(filepath.Join(dir, ".paddock", "images", "*.png"))
	if len(imgs) != 1 {
		t.Errorf("image files %v", imgs)
	}
	e.h.Flush()
	ds, _ := e.h.db.Deliverables("", meta.ID)
	if len(ds) != 1 || ds[0].Kind != "image" || ds[0].Versions[0].Source != "image" {
		t.Errorf("image deliverable %+v", ds)
	}

	rel, _ := filepath.Rel(dir, imgs[0])
	r = call("vision", map[string]string{"image": rel, "question": "what is it?"})
	if !strings.Contains(r.Joined(), "saw-image") {
		t.Errorf("vision %q", r.Joined())
	}
	// ask and publish are gone; a call from an agent of before says what to use.
	for _, gone := range []string{"ask", "publish"} {
		if r := call(gone, map[string]string{"question": "which index?", "path": rel}); !r.IsError || !strings.Contains(r.Joined(), "consult") {
			t.Errorf("%s %q", gone, r.Joined())
		}
	}
	r = call("present", map[string]string{"path": "../outside.png"})
	if !r.IsError {
		t.Error("present outside the directory accepted")
	}
	// Bus calls need the session's token.
	req, _ := http.NewRequest("POST", e.api.URL+"/v1/bus/call", strings.NewReader(`{"tool":"list_teammates"}`))
	req.Header.Set("X-Paddock-Session", meta.ID)
	req.Header.Set("Authorization", "Bearer nope")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("bad token got %d", res.StatusCode)
	}
}

func TestImportAndTranscript(t *testing.T) {
	// Sessions logged before the store existed are imported from JSONL.
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "abc")
	os.MkdirAll(dir, 0o700)
	meta := agentd.Meta{ID: "abc", Agent: "codex", Dir: home, Status: "exited", Created: time.Now()}
	mb, _ := json.Marshal(meta)
	os.WriteFile(filepath.Join(dir, "meta.json"), mb, 0o600)
	idx, _ := json.Marshal([]agentd.Meta{meta})
	os.WriteFile(filepath.Join(home, "sessions", "index.json"), idx, 0o600)
	lines := []string{
		`{"seq":1,"session":"abc","kind":"session","data":` + string(mb) + `}`,
		`{"seq":2,"session":"abc","kind":"prompt","data":{"text":"fix the bug"}}`,
		`{"seq":3,"session":"abc","kind":"update","data":{"sessionId":"x","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hmm"}}}}`,
		`{"seq":4,"session":"abc","kind":"update","data":{"sessionId":"x","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Fixed "}}}}`,
		`{"seq":5,"session":"abc","kind":"update","data":{"sessionId":"x","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Edit main.go","kind":"edit","status":"completed","locations":[{"path":"/x/main.go"}],"content":[{"type":"content","content":{"type":"text","text":"ok"}}]}}}`,
		`{"seq":6,"session":"abc","kind":"update","data":{"sessionId":"x","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"it."}}}}`,
		`{"seq":7,"session":"abc","kind":"update","data":{"sessionId":"x","update":{"sessionUpdate":"usage_update","used":1200,"size":200000,"cost":{"amount":0.25,"currency":"USD"}}}}`,
		`{"seq":8,"session":"abc","kind":"turn_end","data":{"stop_reason":"end_turn","usage":{"totalTokens":1350,"inputTokens":100,"outputTokens":50,"cachedReadTokens":1000,"cachedWriteTokens":200}}}`,
	}
	os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	m, err := agentd.New(agentd.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	h, err := Attach(m, Options{Home: home, MCPCommand: "true"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	defer m.Close()
	var hist []store.Message
	waitFor(t, "import", 5*time.Second, func() bool {
		hist, _ = h.db.History("abc")
		return len(hist) == 2
	})
	a := hist[1]
	if hist[0].Text() != "fix the bug" || a.Text() != "Fixed it." || a.StopReason != "end_turn" || len(a.Content) != 5 {
		t.Fatalf("imported %+v", hist)
	}
	if a.Content[0].Type != "thinking" || a.Content[2].Type != "tool_use" || a.Content[2].Paths[0] != "/x/main.go" || a.Content[3].Type != "tool_result" {
		t.Errorf("blocks %+v", a.Content)
	}
	// The context and the cost as last told, the turn's tokens counted.
	if u := h.db.GetUsage("abc"); u.Used != 1200 || u.Size != 200000 || u.InputTokens != 1300 || u.OutputTokens != 50 || u.CachedTokens != 1000 ||
		!strings.Contains(string(u.Cost), "0.25") {
		t.Errorf("usage %+v (cost %s)", u, u.Cost)
	}
	x, _ := h.db.Session("abc")
	if x.ImportedSeq != 8 {
		t.Errorf("imported seq %d", x.ImportedSeq)
	}
	tr := Transcript(hist, 10000)
	for _, want := range []string{"### User\nfix the bug", "### Assistant (codex)\nFixed\n[tool: Edit main.go — completed — /x/main.go]\n[result: ok]\nit."} {
		if !strings.Contains(tr, want) {
			t.Errorf("transcript lacks %q:\n%s", want, tr)
		}
	}
	if strings.Contains(tr, "hmm") {
		t.Error("transcript kept thinking")
	}
	short := Transcript(append(hist, hist...), 120)
	if !strings.HasPrefix(short, "[…earlier turns omitted…]") && !strings.HasPrefix(short, "…") {
		t.Errorf("long transcript not trimmed: %q", short)
	}
}

func TestReadImageResultErrors(t *testing.T) {
	_, _, err := readImageResult(strings.NewReader("data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"no quota\"}}}\n\n"))
	if err == nil || err.Error() != "no quota" {
		t.Errorf("err %v", err)
	}
	img, _, err := readImageResult(strings.NewReader(`{"output":[{"type":"image_generation_call","result":"QUJD"}]}`))
	if err != nil || img != "QUJD" {
		t.Errorf("plain json: %q %v", img, err)
	}
}
