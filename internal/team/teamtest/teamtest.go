// Package teamtest is the test bench of the team layer and its parts: an
// agentd with two fake agents (acptest), a fake gateway, the `paddock`
// MCP server run from the test binary and helpers for the API. It does
// not import internal/team, so the core's own tests use it too.
package teamtest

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
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/config/hometest"
	"paddock/internal/mcpbus"
	"paddock/internal/proc"
	"paddock/internal/store"
)

// BusEnv marks the test binary started as the `paddock` MCP server.
const BusEnv = "PADDOCK_TEST_BUS"

// Main is a test package's TestMain: the test binary is also the
// `paddock` MCP server and the fake agent. before, if not nil, runs
// first and reports whether it served (the browser's fake server).
func Main(m *testing.M, before func() bool) {
	if before != nil && before() {
		return
	}
	// The MCP server is started by the fake agent, whose environment marks
	// it as the agent: check for the server first.
	if os.Getenv(BusEnv) == "1" {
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

// NoSubscription makes FakeGateway's pool have no account at all (an
// API key with no healthy account); KeyOnly only a pay-as-you-go key; by
// default it has a subscription, so the Secretary Bot may be turned on.
var NoSubscription, KeyOnly atomic.Bool

// FakeGateway answers like Paddock's gateway: a model list, Messages
// completions (summaries, ask, vision) and Responses image generation.
func FakeGateway(t testing.TB) *httptest.Server {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake-image"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"codex/gpt-6-sol","owned_by":"codex"},{"id":"codex/gpt-6-luna","owned_by":"codex"}]}`)
		case "/paddock/pool/summary":
			switch {
			case NoSubscription.Load():
				io.WriteString(w, `{"providers":[{"id":"openai","kind":"openai","billing_kind":"payg","healthy_accounts":0}]}`)
			case KeyOnly.Load():
				io.WriteString(w, `{"providers":[{"id":"openai","kind":"openai","billing_kind":"payg","healthy_accounts":1}]}`)
			default:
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

// Hub is what the bench needs of the team layer.
type Hub interface {
	Flush()
	ReadLog(id string) []agentd.Event
	Close() error
	Call(ctx context.Context, session, tool string, args json.RawMessage) (mcpbus.Result, error)
	EnsureRow(id string) store.Session
	Store() *store.Store
}

// Opts are what the bench gives the Hub it attaches: its home, the fake
// gateway and the `paddock` MCP server (this test binary).
type Opts struct {
	Home       string
	Gateway    string
	MCPCommand string
	MCPArgs    []string
	MCPEnv     []string
}

// Env is a running bench.
type Env struct {
	M   *agentd.Manager
	GW  *httptest.Server
	API *httptest.Server
	Hub Hub
}

// New starts an agentd with the agents "fake" and "fake2" (two "vendors"
// of the same fake), a fake gateway, and the Hub attach installs on it;
// the API serves agentd's handler.
func New(t testing.TB, attach func(m *agentd.Manager, o Opts) (Hub, error)) *Env {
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
	reg.Add(agentd.Agent{ID: "fake", Name: "Fake", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	reg.Add(agentd.Agent{ID: "fake2", Name: "Fake Two", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	m, err := agentd.New(agentd.Options{Home: home, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	gw := FakeGateway(t)
	h, err := attach(m, Opts{Home: home, Gateway: gw.URL, MCPCommand: os.Args[0], MCPArgs: []string{"-test.run=^$"}, MCPEnv: []string{BusEnv + "=1"}})
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(m.Handler())
	t.Cleanup(func() {
		api.Close()
		m.Close()
		h.Close()
	})
	return &Env{M: m, GW: gw, API: api, Hub: h}
}

// GitRepo is a new repository with one empty commit on main.
func GitRepo(t *testing.T) string {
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
		cmd := proc.Hide(exec.Command("git", append([]string{"-C", dir}, args...)...))
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

// WaitFor fails the test when cond is not true within d.
func WaitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	stacks := make([]byte, 1<<20)
	t.Logf("goroutines:\n%s", stacks[:runtime.Stack(stacks, true)]) // what it hangs on
	t.Fatalf("timed out waiting for %s", what)
}

// Args is v as a tool call's arguments.
func Args(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

// TurnScript is a prompt the fake agent plays.
func TurnScript(steps ...acptest.Step) agentd.PromptRequest {
	return agentd.PromptRequest{Text: acptest.Script(steps...)}
}

// Idle waits for session id to be idle after turns turns, and for the Hub
// to have imported them.
func (e *Env) Idle(t *testing.T, id string, turns int) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			meta, err := e.M.Session(id)
			t.Logf("session %s: %q %q %v", id, meta.Status, meta.Error, err)
			for _, ev := range e.Hub.ReadLog(id) {
				t.Logf("  %d %s %.200s", ev.Seq, ev.Kind, ev.Data)
			}
		}
	})
	WaitFor(t, "session "+id+" idle", 30*time.Second, func() bool {
		meta, err := e.M.Session(id)
		if err != nil || meta.Status != agentd.StatusIdle {
			return false
		}
		ends := 0
		for _, ev := range e.Hub.ReadLog(id) {
			if ev.Kind == agentd.EventTurnEnd {
				ends++
			}
		}
		return ends >= turns
	})
	e.Hub.Flush()
}

// Get GETs path into v, failing on anything but 200.
func (e *Env) Get(t *testing.T, path string, v any) {
	t.Helper()
	res, err := http.Get(e.API.URL + path)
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

// Post POSTs body to path, the answer into v, failing on anything but 200.
func (e *Env) Post(t *testing.T, path string, body, v any) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(e.API.URL+path, "application/json", strings.NewReader(string(b)))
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

// PostStatus POSTs body to path: the status and the answer.
func (e *Env) PostStatus(t *testing.T, path string, body any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(e.API.URL+path, "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(rb)
}

// PutJSON PUTs body to path, the answer into v when 200: the status.
func (e *Env) PutJSON(t *testing.T, path string, body, v any) int {
	t.Helper()
	return e.send(t, http.MethodPut, path, body, v)
}

// Patch PATCHes body to path, the answer into v when 200: the status.
func (e *Env) Patch(t *testing.T, path string, body, v any) int {
	t.Helper()
	return e.send(t, http.MethodPatch, path, body, v)
}

// Status sends method to path with no body: the status.
func (e *Env) Status(t *testing.T, method, path string) int {
	t.Helper()
	req, _ := http.NewRequest(method, e.API.URL+path, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func (e *Env) send(t *testing.T, method, path string, body, v any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, e.API.URL+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(res.Body)
	if v != nil && res.StatusCode == 200 {
		if err := json.Unmarshal(rb, v); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, rb)
		}
	}
	return res.StatusCode
}

// Call runs a `paddock` MCP tool for session, failing on an error.
func (e *Env) Call(t *testing.T, session, tool string, args any) mcpbus.Result {
	t.Helper()
	b, _ := json.Marshal(args)
	res, err := e.Hub.Call(context.Background(), session, tool, b)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res
}

// Worker is an idle fake agent in a folder of its own, in the Hub's store.
func (e *Env) Worker(t *testing.T) agentd.Meta {
	t.Helper()
	meta, err := e.M.Create(context.Background(), agentd.CreateRequest{Agent: "fake", Dir: t.TempDir(), Title: "Dummy work"})
	if err != nil {
		t.Fatal(err)
	}
	WaitFor(t, "worker ready", 30*time.Second, func() bool {
		m, err := e.M.Session(meta.ID)
		return err == nil && m.Status == agentd.StatusIdle
	})
	e.Hub.EnsureRow(meta.ID)
	return meta
}

// Pending waits for an approval of session and returns it.
func (e *Env) Pending(t *testing.T, session string) agentd.Approval {
	t.Helper()
	var out agentd.Approval
	WaitFor(t, "an approval of "+session, 30*time.Second, func() bool {
		for _, a := range e.M.Approvals() {
			if a.Session == session {
				out = a
				return true
			}
		}
		return false
	})
	return out
}

// Project is a project of a fresh git repository.
func (e *Env) Project(t *testing.T) store.Project {
	t.Helper()
	p, err := e.Hub.Store().ProjectForCheckout("local", GitRepo(t), "", "session")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// PostCode POSTs body to path: the status.
func (e *Env) PostCode(t *testing.T, path string, body any) int {
	t.Helper()
	code, _ := e.PostStatus(t, path, body)
	return code
}
