package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"paddock/internal/config/hometest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/acp"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) == "1" {
		fakeMain()
		return
	}
	os.Exit(hometest.Run(m))
}

// client is an in-memory ACP client driving Serve.
type client struct {
	t      *testing.T
	conn   *acp.Conn
	stderr *syncBuffer

	mu      sync.Mutex
	answer  string // option id to pick; "" cancels
	updates []acp.SessionNotification
	perms   []acp.RequestPermissionRequest
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// setup isolates the test from the real home and codex config.
func setup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv(BaseURLEnv, "")
	t.Setenv(BinEnv, "/nonexistent/codex") // Options.Bin wins; never the real one
}

func newClient(t *testing.T) *client {
	t.Helper()
	inR, inW := io.Pipe()   // client -> agent
	outR, outW := io.Pipe() // agent -> client
	c := &client{t: t, answer: optAllow, stderr: &syncBuffer{}}
	served := make(chan error, 1)
	go func() {
		served <- Serve(inR, outW, Options{Bin: os.Args[0], Env: []string{fakeEnv + "=1"}, Stderr: c.stderr})
		outW.Close()
	}()
	c.conn = acp.NewConn(outR, inW, acp.Handlers{Request: c.request, Notify: c.notify})
	t.Cleanup(func() {
		inW.Close()
		select {
		case err := <-served:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Serve did not return")
		}
	})
	var init acp.InitializeResponse
	c.call("initialize", acp.InitializeRequest{ProtocolVersion: 1}, &init)
	if init.ProtocolVersion != 1 || !init.AgentCapabilities.LoadSession || !init.AgentCapabilities.PromptCapabilities.Image {
		t.Fatalf("initialize = %+v", init)
	}
	return c
}

func (c *client) request(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method != "session/request_permission" {
		return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: method}
	}
	var req acp.RequestPermissionRequest
	_ = json.Unmarshal(params, &req)
	c.mu.Lock()
	c.perms = append(c.perms, req)
	answer := c.answer
	c.mu.Unlock()
	if answer == "" {
		return acp.RequestPermissionResponse{Outcome: acp.Cancelled()}, nil
	}
	return acp.RequestPermissionResponse{Outcome: acp.Selected(answer)}, nil
}

func (c *client) notify(method string, params json.RawMessage) {
	if method != "session/update" {
		return
	}
	var n acp.SessionNotification
	if err := json.Unmarshal(params, &n); err != nil {
		c.t.Errorf("bad update: %v", err)
		return
	}
	c.mu.Lock()
	c.updates = append(c.updates, n)
	c.mu.Unlock()
}

func (c *client) call(method string, params, out any) {
	c.t.Helper()
	if err := c.callErr(method, params, out); err != nil {
		c.t.Fatalf("%s: %v", method, err)
	}
}

func (c *client) callErr(method string, params, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return c.conn.Call(ctx, method, params, out)
}

func (c *client) newSession(mcp []acp.McpServer) string {
	c.t.Helper()
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: c.t.TempDir(), McpServers: mcp}, &res)
	if res.SessionID != "thr-new" {
		c.t.Fatalf("sessionId = %q", res.SessionID)
	}
	return res.SessionID
}

func (c *client) prompt(sid, text string) (acp.PromptResponse, error) {
	var res acp.PromptResponse
	err := c.callErr("session/prompt", acp.PromptRequest{SessionID: sid, Prompt: []acp.ContentBlock{acp.TextBlock(text)}}, &res)
	return res, err
}

// take returns the updates received so far and forgets them.
func (c *client) take() []acp.SessionNotification {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.updates
	c.updates = nil
	return u
}

// messages joins the agent message chunks.
func messages(us []acp.SessionNotification) string {
	var b strings.Builder
	for _, u := range us {
		if u.Update.Kind == acp.UpdateAgentMessage {
			b.WriteString(u.Update.Content.Text)
		}
	}
	return b.String()
}

// summary is one line per update, for comparing sequences.
func summary(us []acp.SessionNotification) []string {
	var out []string
	for _, n := range us {
		u := n.Update
		switch u.Kind {
		case acp.UpdateAgentMessage, acp.UpdateAgentThought, acp.UpdateUserMessage:
			out = append(out, u.Kind+" "+u.Content.Text)
		case acp.UpdateToolCall, acp.UpdateToolCallUpdate:
			tc := u.ToolCall
			s := fmt.Sprintf("%s %s %s %s %q", u.Kind, tc.ToolCallID, tc.Kind, tc.Status, tc.Title)
			for _, c := range tc.Content {
				switch c.Type {
				case "diff":
					old := "<nil>"
					if c.OldText != nil {
						old = *c.OldText
					}
					s += fmt.Sprintf(" diff(%s %q→%q)", c.Path[strings.LastIndex(c.Path, "/")+1:], old, c.NewText)
				case "content":
					s += fmt.Sprintf(" out(%q)", c.Content.Text)
				}
			}
			if strings.Contains(string(tc.Meta), `"append":true`) {
				s += " +"
			}
			if i := strings.Index(string(tc.Meta), `"parentToolCallId":"`); i >= 0 {
				s += " parent=" + strings.SplitN(string(tc.Meta)[i+20:], `"`, 2)[0]
			}
			out = append(out, s)
		case acp.UpdateSubagent:
			var m struct{ ToolCallID, Message, Thought string }
			_ = json.Unmarshal(u.Raw, &m)
			out = append(out, fmt.Sprintf("%s %s %s%s", u.Kind, m.ToolCallID, m.Message, m.Thought))
		case acp.UpdatePlan:
			s := u.Kind
			for _, e := range u.Plan {
				s += " " + e.Content + ":" + e.Status
			}
			out = append(out, s)
		case acp.UpdateUsage:
			out = append(out, fmt.Sprintf("%s %d/%d", u.Kind, u.Usage.Used, u.Usage.Size))
		case acp.UpdateNotice, acp.UpdateCompaction:
			var m struct{ Severity, Title, Description, Status string }
			_ = json.Unmarshal(u.Raw, &m)
			out = append(out, strings.TrimSpace(strings.Join([]string{u.Kind, m.Severity, m.Status, m.Title, m.Description}, " ")))
		case acp.UpdateCommands:
			// Announced once, with the first prompt (see TestCompact).
		default:
			out = append(out, u.Kind)
		}
	}
	return out
}

func TestPromptStreamsUpdatesAndApprovals(t *testing.T) {
	for _, tc := range []struct {
		answer, decision, cmd, edit string
	}{
		{optAllow, "accept", "completed", "completed"},
		{optAlways, "acceptForSession", "completed", "completed"},
		{optReject, "decline", "failed", "failed"},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			setup(t)
			c := newClient(t)
			sid := c.newSession(nil)
			c.answer = tc.answer
			res, err := c.prompt(sid, "work please")
			if err != nil || res.StopReason != acp.StopEndTurn {
				t.Fatalf("prompt = %+v, %v", res, err)
			}
			want := []string{
				`agent_thought_chunk thinking`,
				`agent_message_chunk Hello `,
				`agent_message_chunk world.`,
				`tool_call cmd1 execute pending "Run ls"`,
			}
			if tc.cmd == "completed" {
				want = append(want,
					`tool_call_update cmd1 execute in_progress "Run ls"`,
					`tool_call_update cmd1   "" out("a.txt\n") +`,
					`tool_call_update cmd1 execute completed "Run ls" out("a.txt")`)
			} else {
				want = append(want, `tool_call_update cmd1 execute failed "Run ls"`)
			}
			want = append(want,
				`tool_call fc1 edit in_progress "Edit a.txt" diff(a.txt "keep\nold\n"→"keep\nnew\n")`,
				fmt.Sprintf(`tool_call_update fc1 edit %s "Edit a.txt" diff(a.txt "keep\nold\n"→"keep\nnew\n")`, tc.edit),
				`plan look:completed edit:in_progress`,
				`usage_update 1200/200000`,
				`agent_message_chunk decision=`+tc.decision+","+tc.decision,
			)
			if got := summary(c.take()); !reflect.DeepEqual(got, want) {
				t.Errorf("updates:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
			}
			// The turn's tokens come with its end: cached input apart.
			if u := res.Usage; u == nil || *u != (acp.PromptUsage{TotalTokens: 1200, InputTokens: 600, OutputTokens: 200, ThoughtTokens: 50, CachedReadTokens: 400}) {
				t.Errorf("prompt usage = %+v", u)
			}
			if len(c.perms) != 2 {
				t.Fatalf("permission requests = %d", len(c.perms))
			}
			// A second turn counts its own, not the thread's total.
			if res, err := c.prompt(sid, "work again"); err != nil || res.Usage == nil || res.Usage.TotalTokens != 1200 {
				t.Errorf("second prompt = %+v, %v", res, err)
			}
			cmd, edit := c.perms[0], c.perms[1]
			if cmd.SessionID != sid || cmd.ToolCall.ToolCallID != "cmd1" || cmd.ToolCall.Title != "Run ls" || cmd.ToolCall.Kind != "execute" ||
				!strings.Contains(string(cmd.ToolCall.RawInput), `"command":"ls"`) {
				t.Errorf("command permission = %+v", cmd)
			}
			if edit.ToolCall.ToolCallID != "fc1" || edit.ToolCall.Kind != "edit" || len(edit.ToolCall.Content) != 1 {
				t.Errorf("edit permission = %+v", edit)
			}
			var ids []string
			for _, o := range cmd.Options {
				ids = append(ids, o.OptionID+":"+o.Kind)
			}
			if got := strings.Join(ids, " "); got != "allow:allow_once always:allow_always reject:reject_once" {
				t.Errorf("options = %s", got)
			}
		})
	}
}

// Codex's warnings, an error it retries by itself and a rate limit window
// nearly used are notices (the window told once), not the agent's reply;
// a compaction item is a compaction.
func TestRetryRateLimitCompaction(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	res, err := c.prompt(sid, "retry it")
	if err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt = %+v, %v", res, err)
	}
	want := []string{
		"notice warning  Model metadata for `group/auto` not found. Defaulting to fallback metadata; this can degrade performance and cause issues.",
		`notice warning  Unknown key foo in config.toml`,
		`notice warning  Retrying the request stream disconnected; retrying 1/5`,
		`paddock_rate_limits`, // the windows, for the gateway, when they change
		`notice warning  Rate limit warning 93% of the 5h limit used · resets ` + acp.ResetText(time.Unix(1900000000, 0)),
		`paddock_rate_limits`,
		`paddock_rate_limits`,
		`compaction_update  started`,
		`compaction_update  completed`,
		`agent_message_chunk recovered`,
	}
	if got := summary(c.take()); !reflect.DeepEqual(got, want) {
		t.Errorf("updates:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

func TestCancelledPermissionCancels(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	c.answer = ""
	if _, err := c.prompt(sid, "work"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "decision=cancel,cancel") {
		t.Errorf("messages = %q", got)
	}
}

func TestCancelInterruptsTurn(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	type result struct {
		res acp.PromptResponse
		err error
	}
	done := make(chan result, 1)
	go func() {
		r, err := c.prompt(sid, "wait")
		done <- result{r, err}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c.mu.Lock()
		started := messages(c.updates) == "waiting"
		c.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("turn never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := c.conn.Notify("session/cancel", acp.CancelNotification{SessionID: sid}); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.err != nil || r.res.StopReason != acp.StopCancelled {
			t.Fatalf("prompt = %+v, %v", r.res, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not end the prompt")
	}
	// The session still works after an interrupt.
	if res, err := c.prompt(sid, "hi"); err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt after cancel = %+v, %v", res, err)
	}
}

func TestLoadResumesThread(t *testing.T) {
	setup(t)
	c := newClient(t)
	var res acp.LoadSessionResponse
	c.call("session/load", acp.LoadSessionRequest{SessionID: "thr-old", Cwd: t.TempDir()}, &res)
	if res.Modes == nil || res.Modes.CurrentModeID != "auto" || len(res.Modes.AvailableModes) != 4 {
		t.Fatalf("modes = %+v", res.Modes)
	}
	want := []string{
		`user_message_chunk earlier`,
		`agent_thought_chunk pondered`,
		`agent_message_chunk earlier answer`,
		`tool_call old-cmd execute completed "Run echo hi" out("hi")`,
	}
	if got := summary(c.take()); !reflect.DeepEqual(got, want) {
		t.Errorf("replay:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
	if _, err := c.prompt("thr-old", "hello"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); got != "echo: hello" {
		t.Errorf("messages = %q", got)
	}
}

// Codex's approval of an MCP tool call (an elicitation it marks
// mcp_tool_call) is a permission request for that tool call, as the Codex
// adapter asks it: the server, the tool and its arguments, and
// _meta.is_mcp_tool_call, so Paddock tells its own tools from any other
// call; the answer goes back as Codex takes it.
func TestMCPToolApproval(t *testing.T) {
	for _, c := range []struct{ answer, want string }{
		{optAllow, `tool approval=accept meta=null`},
		{optAlways, `tool approval=accept meta={"persist":"session"}`},
		{optReject, `tool approval=cancel meta=null`},
		{"", `tool approval=cancel meta=null`},
	} {
		setup(t)
		cl := newClient(t)
		sid := cl.newSession(nil)
		cl.answer = c.answer
		if _, err := cl.prompt(sid, "mcp"); err != nil {
			t.Fatal(err)
		}
		if got := messages(cl.take()); !strings.Contains(got, c.want+" err=<nil>") {
			t.Errorf("%q: %q, want %q", c.answer, got, c.want)
		}
		if len(cl.perms) != 1 {
			t.Fatalf("permission requests: %d", len(cl.perms))
		}
		tc := cl.perms[0].ToolCall
		if tc.ToolCallID != "mcp1" || tc.Kind != "other" || tc.Title != "paddock: list_teammates" ||
			string(tc.RawInput) != `{"arguments":{"all":true},"server":"paddock","tool":"list_teammates"}` || string(tc.Meta) != `{"is_mcp_tool_call":true}` {
			t.Errorf("tool call %+v raw %s meta %s", tc, tc.RawInput, tc.Meta)
		}
	}
}

// A thread resumes on the session's model (a pool model Codex lists, as
// itself), not Codex's default, and its turns go on with it.
func TestLoadKeepsModel(t *testing.T) {
	setup(t)
	c := newClient(t)
	var res acp.LoadSessionResponse
	c.call("session/load", acp.LoadSessionRequest{SessionID: "thr-old", Cwd: t.TempDir(), Meta: json.RawMessage(`{"paddock":{"model":"codex/fake-mini","effort":"low"}}`)}, &res)
	if o := optionsByID(res.ConfigOptions); o["model"].Current() != "fake-mini" {
		t.Fatalf("model option = %+v", o["model"])
	}
	c.take()
	if _, err := c.prompt("thr-old", "sent"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.Contains(got, "thread model=fake-mini ") || !strings.Contains(got, "turn model=fake-mini effort=low") {
		t.Errorf("sent %q", got)
	}
}

func TestCommandLineOverrides(t *testing.T) {
	setup(t)
	t.Setenv(BaseURLEnv, "http://127.0.0.1:9/v1")
	c := newClient(t)
	sid := c.newSession([]acp.McpServer{
		{Name: "paddock bus", Command: "/bin/bus", Args: []string{"--x"}, Env: []acp.EnvVariable{{Name: "TOKEN", Value: "s3"}}},
		{Type: "http", Name: "web", URL: "https://mcp.example/x", Headers: []acp.EnvVariable{{Name: "Authorization", Value: "Bearer h4"}}},
		{Name: "paddock", Command: "/bin/paddock", Args: []string{"mcp-bus"}},
	})
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	got := messages(c.take())
	if args, _, _ := strings.Cut(got, "\n"); strings.Contains(args, "s3") || strings.Contains(args, "h4") {
		t.Errorf("a secret is on the command line: %s", args)
	}
	for _, want := range []string{
		`app-server -c openai_base_url="http://127.0.0.1:9/v1"`,
		`-c mcp_servers.paddock_bus.command="/bin/bus" -c mcp_servers.paddock_bus.args=["--x"] -c mcp_servers.paddock_bus.env_vars=["TOKEN"]`,
		`-c mcp_servers.web.url="https://mcp.example/x" -c mcp_servers.web.env_http_headers={"Authorization" = "PADDOCK_MCP_HEADER_1_0"}`,
		// the values reach the child in its environment, not on its command line
		// Paddock's own tools may wait for the extension's check-in
		`-c mcp_servers.paddock.tool_timeout_sec=180`,
		"env TOKEN=s3 header=Bearer h4",
		`start=on-request/workspace-write`,
		`turn=<nil>/<nil>`, // no override until the mode changes
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestNoBaseURLLeavesConfigAlone(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasPrefix(got, "args=app-server\n") {
		t.Errorf("args = %q", got)
	}
}

func TestSetModeOverridesTurn(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: "full-access"}, nil)
	if us := c.take(); len(us) != 1 || us[0].Update.ModeID != "full-access" {
		t.Errorf("mode updates = %v", summary(us))
	}
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn=never/dangerFullAccess by user") {
		t.Errorf("first turn = %q", got)
	}
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn=<nil>/<nil>") {
		t.Errorf("second turn = %q", got)
	}
	if err := c.callErr("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: "yolo"}, nil); !acp.IsCode(err, acp.CodeInvalidParams) {
		t.Errorf("unknown mode: %v", err)
	}
}

// Read only (Paddock's "ask before changes") asks before every command
// that is not a known safe read: with on-request Codex ran `printf hi >
// hello.txt` in its read-only sandbox, failed, and said the write was
// denied instead of asking (seen with the real Codex 0.172).
func TestReadOnlyAsksFirst(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: "read-only"}, nil)
	c.take()
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn=untrusted/readOnly by user") {
		t.Errorf("turn = %q", got)
	}
}

// Auto review (Paddock's Auto) is Codex's own reviewer agent answering
// what it asks; going back to another mode gives the person the answers
// again, or whoever the session's approvals_reviewer names.
func TestAutoReviewMode(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: "agent"}, nil)
	c.take()
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn=on-request/workspaceWrite by auto_review") {
		t.Errorf("auto review turn = %q", got)
	}
	c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: "auto"}, nil)
	c.take()
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn=on-request/workspaceWrite by user") {
		t.Errorf("back to auto = %q", got)
	}
}

// Codex's plan collaboration mode is a config option: plan goes with
// every turn while it is on (its settings take the place of the model),
// default once to turn it off.
func TestCollaborationMode(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "collaboration_mode", Value: "plan"}, nil)
	c.take()
	for i := 0; i < 2; i++ {
		if _, err := c.prompt(sid, "args"); err != nil {
			t.Fatal(err)
		}
		if got := messages(c.take()); !strings.HasSuffix(got, " collab=plan/fake") {
			t.Errorf("turn %d in plan = %q", i, got)
		}
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "collaboration_mode", Value: "default"}, nil)
	c.take()
	for i, want := range []string{" collab=default/fake", "turn=<nil>/<nil>"} {
		if _, err := c.prompt(sid, "args"); err != nil {
			t.Fatal(err)
		}
		if got := messages(c.take()); !strings.HasSuffix(got, want) {
			t.Errorf("turn %d after plan = %q, want %q", i, got, want)
		}
	}
	if err := c.callErr("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "collaboration_mode", Value: "pair"}, nil); err == nil {
		t.Error("an unknown collaboration mode was taken")
	}
}

// Codex's fast mode is the model's faster service tier, a boolean option
// (codex-acp's id): on, every turn runs on it; off, back to standard.
func TestFastMode(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "fast-mode", Type: "boolean", Value: true}, nil)
	c.take()
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, " tier=priority") {
		t.Errorf("fast turn = %q", got)
	}
	var res struct {
		ConfigOptions []acp.ConfigOption `json:"configOptions"`
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "fast-mode", Type: "boolean", Value: false}, &res)
	c.take()
	if o := optionsByID(res.ConfigOptions); o["fast-mode"].On() {
		t.Errorf("still on: %+v", res.ConfigOptions)
	}
	if _, err := c.prompt(sid, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, " tier=<nil>") {
		t.Errorf("standard turn = %q", got)
	}
}

func TestFailures(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	if _, err := c.prompt(sid, "fail"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("failed turn: %v", err)
	}
	_, err := c.prompt(sid, "crash")
	if err == nil || !strings.Contains(err.Error(), "fatal: codex exploded") || !strings.Contains(err.Error(), "exited") {
		t.Errorf("crash: %v", err)
	}
	if !strings.Contains(c.stderr.String(), "fatal: codex exploded") {
		t.Errorf("stderr not passed through: %q", c.stderr.String())
	}
	if err := c.callErr("session/prompt", acp.PromptRequest{SessionID: "nope", Prompt: []acp.ContentBlock{acp.TextBlock("x")}}, nil); !acp.IsCode(err, acp.CodeNotFound) {
		t.Errorf("unknown session: %v", err)
	}
}

// A spawned sub-agent is a tool call that stays in progress while the agent
// works and ends with it; its thread's tool calls are steps (tagged with the
// call they belong to) and its messages its latest message; another
// thread's items are no one's.
func TestSubagentThread(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	if res, err := c.prompt(sid, "spawn"); err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt = %+v, %v", res, err)
	}
	want := []string{
		`tool_call sp1 other in_progress "Spawn agent"`,
		`tool_call_update sp1 other in_progress "Spawn agent"`,
		`tool_call child-1:c1 execute in_progress "Run git diff" parent=sp1`,
		`tool_call_update child-1:c1 execute completed "Run git diff" out("+a") parent=sp1`,
		`subagent_update sp1 Looks fine.`,
		`tool_call w1 other completed "Agent: wait"`,
		`tool_call_update sp1  completed "" out("Looks fine.")`,
		`agent_message_chunk Done.`,
	}
	got := summary(c.take())
	if !reflect.DeepEqual(got, want) {
		t.Errorf("updates:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

// The same action reads the same as from the Claude driver.
func TestToolTitles(t *testing.T) {
	for _, tc := range []struct {
		item, kind, want string
	}{
		{`{"type":"commandExecution","id":"1","command":"go test ./..."}`, "execute", "Run go test ./..."},
		{`{"type":"commandExecution","id":"1","command":"/bin/zsh -lc 'sleep 2; echo one'"}`, "execute", "Run sleep 2; echo one"},
		{`{"type":"commandExecution","id":"1","command":"bash -lc \"go vet ./...\""}`, "execute", "Run go vet ./..."},
		{`{"type":"commandExecution","id":"1","command":"/bin/zsh -lc 'echo '\\''hi'\\'''"}`, "execute", "Run /bin/zsh -lc 'echo '\\''hi'\\'''"},
		{`{"type":"fileChange","id":"1","changes":[{"path":"/w/a/b.go","kind":{"type":"update"},"diff":""}]}`, "edit", "Edit b.go"},
		{`{"type":"mcpToolCall","id":"1","server":"github","tool":"create_issue"}`, "other", "github: create_issue"},
		{`{"type":"webSearch","id":"1","query":"webauthn"}`, "fetch", `Search "webauthn"`},
		{`{"type":"webSearch","id":"1","query":"","action":{"type":"openPage","url":"https://example.com/"}}`, "fetch", "Fetch https://example.com/"},
		{`{"type":"imageView","id":"1","path":"/w/shot.png"}`, "read", "Read shot.png"},
	} {
		var it threadItem
		if err := json.Unmarshal([]byte(tc.item), &it); err != nil {
			t.Fatal(err)
		}
		got, ok := toolCall(it)
		if !ok || got.Title != tc.want || got.Kind != tc.kind {
			t.Errorf("%s: %q (%s), want %q (%s)", it.Type, got.Title, got.Kind, tc.want, tc.kind)
		}
	}
}

// An MCP tool's result keeps its images next to its text.
func TestMcpResultImages(t *testing.T) {
	var it threadItem
	err := json.Unmarshal([]byte(`{"type":"mcpToolCall","id":"m1","server":"browser","tool":"screenshot","status":"completed","result":{"content":[
		{"type":"text","text":"captured"},{"type":"image","data":"aGk=","mimeType":"image/png"}]}}`), &it)
	if err != nil {
		t.Fatal(err)
	}
	tc, ok := toolCall(it)
	if !ok || len(tc.Content) != 2 || tc.Content[0].Content.Text != "captured" {
		t.Fatalf("content %+v", tc.Content)
	}
	if img := tc.Content[1].Content; img.Type != acp.BlockImage || img.Data != "aGk=" || img.MimeType != "image/png" {
		t.Fatalf("image %+v", img)
	}
}

func TestSplitDiff(t *testing.T) {
	old, upd := splitDiff("--- a/f\n+++ b/f\n@@ -1,3 +1,3 @@\n a\n-b\n+B\n c\n@@ -9 +9,2 @@\n-x\n+y\n+z\n\\ No newline at end of file\n")
	if old != "a\nb\nc\nx\n" || upd != "a\nB\nc\ny\nz\n" {
		t.Errorf("splitDiff = %q, %q", old, upd)
	}
}

func TestUserInput(t *testing.T) {
	got := userInput([]acp.ContentBlock{
		acp.TextBlock("look"),
		acp.ImageBlock("AAAA", "image/png"),
		acp.ResourceBlock("file:///w/a.go", "text/x-go", "package a"),
		acp.LinkBlock("file:///w/b.txt", "b.txt"),
	})
	b, _ := json.Marshal(got)
	want := `[{"text":"look","type":"text"},{"type":"image","url":"data:image/png;base64,AAAA"},` +
		`{"text":"\u003cfile path=\"/w/a.go\"\u003e\npackage a\n\u003c/file\u003e","type":"text"},{"text":"File: /w/b.txt","type":"text"}]`
	if string(b) != want {
		t.Errorf("userInput =\n%s\nwant\n%s", b, want)
	}
}

func optionsByID(list []acp.ConfigOption) map[string]acp.ConfigOption {
	out := map[string]acp.ConfigOption{}
	for _, o := range list {
		out[o.ID] = o
	}
	return out
}

// The model and the effort are config options read from model/list; what
// is chosen goes with the next turn/start, and _meta.paddock with
// thread/start.
func TestModelAndEffortOptions(t *testing.T) {
	setup(t)
	c := newClient(t)
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{}}, &res)
	o := optionsByID(res.ConfigOptions)
	if len(o) != 4 || o["collaboration_mode"].Current() != "default" || o["fast-mode"].On() || o["model"].Category != "model" || o["model"].Current() != "fake" || len(o["model"].Options) != 2 ||
		o["reasoning_effort"].Category != "thought_level" || o["reasoning_effort"].Current() != "medium" || len(o["reasoning_effort"].Options) != 3 {
		t.Fatalf("config options = %+v", res.ConfigOptions)
	}
	sid := res.SessionID
	// Nothing chosen: the turn carries neither.
	if _, err := c.prompt(sid, "sent"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.Contains(got, "thread model=<nil> config=null instructions=<nil>") || !strings.HasSuffix(got, "turn model=<nil> effort=<nil>") {
		t.Errorf("an untouched session sent %q", got)
	}
	var cfg struct {
		ConfigOptions []acp.ConfigOption `json:"configOptions"`
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "reasoning_effort", Value: "high"}, &cfg)
	if got := optionsByID(cfg.ConfigOptions)["reasoning_effort"].Current(); got != "high" {
		t.Fatalf("effort = %q", got)
	}
	if err := c.callErr("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "reasoning_effort", Value: "ultra"}, nil); !acp.IsCode(err, acp.CodeInvalidParams) {
		t.Errorf("an effort the model lacks: %v", err)
	}
	if err := c.callErr("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "nope", Value: "x"}, nil); !acp.IsCode(err, acp.CodeInvalidParams) {
		t.Errorf("an unknown option: %v", err)
	}
	if _, err := c.prompt(sid, "sent"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn model=<nil> effort=high") {
		t.Errorf("after the effort: %q", got)
	}
	// Another model: its efforts replace the list, and an effort it lacks
	// gives way to its default.
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: sid, ConfigID: "model", Value: "fake-mini"}, &cfg)
	o = optionsByID(cfg.ConfigOptions)
	if o["model"].Current() != "fake-mini" || o["reasoning_effort"].Current() != "low" || len(o["reasoning_effort"].Options) != 1 {
		t.Fatalf("after the model: %+v", cfg.ConfigOptions)
	}
	if _, err := c.prompt(sid, "sent"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.HasSuffix(got, "turn model=fake-mini effort=low") {
		t.Errorf("after the model: %q", got)
	}
	c.call("session/set_model", acp.SetModelRequest{SessionID: sid, ModelID: "fake"}, nil)
	if _, err := c.prompt(sid, "sent"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.Contains(got, "turn model=fake effort=") {
		t.Errorf("after set_model: %q", got)
	}
}

func TestLaunchMeta(t *testing.T) {
	setup(t)
	c := newClient(t)
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{}, Meta: json.RawMessage(`{"paddock":{
		"model":"gpt-x","effort":"high","instructions":"Be brief.","config":{"model_auto_compact_token_limit":150000,"web_search":"live"},
		"args":["-c","sandbox_workspace_write.writable_roots=[\"/data\"]"]}}`)}, &res)
	o := optionsByID(res.ConfigOptions)
	// A model the list lacks is still the current choice.
	if o["model"].Current() != "gpt-x" || len(o["model"].Options) != 3 {
		t.Fatalf("model option = %+v", o["model"])
	}
	if _, err := c.prompt(res.SessionID, "sent"); err != nil {
		t.Fatal(err)
	}
	got := messages(c.take())
	for _, want := range []string{`thread model=gpt-x config={"model_auto_compact_token_limit":150000,"web_search":"live"} instructions=Be brief.`, "turn model=gpt-x effort=high"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if _, err := c.prompt(res.SessionID, "args"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.Contains(got, `args=app-server -c sandbox_workspace_write.writable_roots=["/data"]`) {
		t.Errorf("args = %q", got)
	}
}

// A pool model whose model Codex lists goes as that model (codex/fake-mini
// is fake-mini, with its efforts), at launch and in place; one it lists
// not as itself.
func TestPoolModelListed(t *testing.T) {
	setup(t)
	c := newClient(t)
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{}, Meta: json.RawMessage(`{"paddock":{"model":"codex/fake-mini"}}`)}, &res)
	o := optionsByID(res.ConfigOptions)
	if o["model"].Current() != "fake-mini" || len(o["model"].Options) != 2 || len(o["reasoning_effort"].Options) != 1 {
		t.Fatalf("config options = %+v", res.ConfigOptions)
	}
	if _, err := c.prompt(res.SessionID, "sent"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); !strings.Contains(got, "thread model=fake-mini ") || !strings.Contains(got, "turn model=fake-mini") {
		t.Errorf("sent %q", got)
	}
	var cfg struct {
		ConfigOptions []acp.ConfigOption `json:"configOptions"`
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: res.SessionID, ConfigID: "model", Value: "codex/fake"}, &cfg)
	if got := optionsByID(cfg.ConfigOptions)["model"].Current(); got != "fake" {
		t.Errorf("in place: %q", got)
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: res.SessionID, ConfigID: "model", Value: "claude/claude-opus-5-5"}, &cfg)
	if got := optionsByID(cfg.ConfigOptions)["model"].Current(); got != "claude/claude-opus-5-5" {
		t.Errorf("unlisted: %q", got)
	}
}

// An app-server without model/list gives a session without a model or
// effort option, only the collaboration mode.
func TestNoModelList(t *testing.T) {
	setup(t)
	t.Setenv("PADDOCK_FAKE_CODEX_NO_MODELS", "1")
	c := newClient(t)
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{}}, &res)
	if len(res.ConfigOptions) != 1 || res.ConfigOptions[0].ID != "collaboration_mode" {
		t.Fatalf("config options = %+v", res.ConfigOptions)
	}
}

// "/compact" is announced as a command (first of Codex's own) and
// compacts the thread.
func TestCompact(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	res, err := c.prompt(sid, "/compact")
	if err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("compact = %+v, %v", res, err)
	}
	us := c.take()
	if len(us) == 0 || us[0].Update.Kind != acp.UpdateCommands || len(us[0].Update.Commands) < 5 || us[0].Update.Commands[0].Name != "compact" {
		t.Fatalf("commands not announced: %v", summary(us))
	}
	if got := strings.Join(summary(us), ","); !strings.Contains(got, acp.UpdateCompaction+"  completed") {
		t.Errorf("updates = %q", got)
	}
	// The session goes on.
	if _, err := c.prompt(sid, "hello"); err != nil {
		t.Fatal(err)
	}
	if got := messages(c.take()); got != "echo: hello" {
		t.Errorf("after compacting: %q", got)
	}
}

// Through the gateway (openai_base_url pointing at it) Codex gets the same
// approval policy, sandbox and reviewer for each mode as direct: only
// where its requests go changes, so its own edit and bypass modes run the
// same in the pool (0.0.23, docs/权限与通讯.md).
func TestGatewaySameApprovals(t *testing.T) {
	policies := func(base string) []string {
		setup(t)
		if base != "" {
			t.Setenv(BaseURLEnv, base)
		}
		c := newClient(t)
		sid := c.newSession(nil)
		var out []string
		for _, mode := range modeOrder {
			c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: mode}, nil)
			c.take()
			if _, err := c.prompt(sid, "args"); err != nil {
				t.Fatal(err)
			}
			got := messages(c.take())
			i := strings.Index(got, "start=")
			if i < 0 {
				t.Fatalf("%s: %q", mode, got)
			}
			out = append(out, mode+": "+got[i:])
		}
		return out
	}
	direct, gateway := policies(""), policies("http://127.0.0.1:9/s/x/v1")
	if !slices.Equal(direct, gateway) {
		t.Fatalf("direct:\n%s\nthrough the gateway:\n%s", strings.Join(direct, "\n"), strings.Join(gateway, "\n"))
	}
	if !strings.HasSuffix(direct[3], "turn=never/dangerFullAccess by user") || !strings.HasSuffix(direct[1], "turn=on-request/workspaceWrite by user") {
		t.Fatalf("policies:\n%s", strings.Join(direct, "\n"))
	}
}
