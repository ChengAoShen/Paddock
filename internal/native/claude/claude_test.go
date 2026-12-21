package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"paddock/internal/config/hometest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/acp"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) == "1" {
		switch {
		case len(os.Args) == 2 && os.Args[1] == "--version":
			v := os.Getenv("FAKE_VERSION")
			if v == "" {
				v = "9.9.9"
			}
			fmt.Println(v + " (Claude Code)")
		case len(os.Args) == 2 && os.Args[1] == "--help":
			fmt.Println(os.Getenv("FAKE_HELP"))
		default:
			fakeMain()
		}
		return
	}
	os.Unsetenv("ANTHROPIC_MODEL") // the "default" model's name reads it (settingsModel)
	os.Exit(hometest.Run(m))
}

// client is an in-memory ACP client of Serve, with the fake claude.
type client struct {
	t    *testing.T
	conn *acp.Conn

	mu      sync.Mutex
	updates []acp.SessionUpdate
	perms   []acp.RequestPermissionRequest
	usage   *acp.PromptUsage // of the last prompt
	answer  func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error)
	// rules answers acp.RuleCheckMethod; nil: the method is not found
	rules func(req acp.RuleCheckRequest) acp.RuleCheckResponse
}

func newClient(t *testing.T) *client {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PADDOCK_TEST_VAR", "passed")
	ar, cw := io.Pipe()
	cr, aw := io.Pipe()
	done := make(chan error, 1)
	seen := os.Getenv("PADDOCK_TEST_SEEN") // a test's clients sharing the seen files
	if seen == "" {
		seen = filepath.Join(t.TempDir(), "claude-seen")
	}
	go func() {
		done <- Serve(ar, aw, Options{Bin: os.Args[0], Env: []string{fakeEnv + "=1"}, Stderr: io.Discard, Grace: 2 * time.Second,
			SeenDir: seen})
		aw.Close()
	}()
	c := &client{t: t}
	c.conn = acp.NewConn(cr, cw, acp.Handlers{
		Request: func(ctx context.Context, method string, params json.RawMessage) (any, error) {
			c.mu.Lock()
			rules := c.rules
			c.mu.Unlock()
			if method == acp.RuleCheckMethod && rules != nil {
				var req acp.RuleCheckRequest
				_ = json.Unmarshal(params, &req)
				return rules(req), nil
			}
			if method != "session/request_permission" {
				return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: method}
			}
			var req acp.RequestPermissionRequest
			_ = json.Unmarshal(params, &req)
			c.mu.Lock()
			c.perms = append(c.perms, req)
			answer := c.answer
			c.mu.Unlock()
			if answer == nil {
				return acp.RequestPermissionResponse{Outcome: acp.Selected("allow")}, nil
			}
			return answer(ctx, req)
		},
		Notify: func(method string, params json.RawMessage) {
			if method != "session/update" {
				return
			}
			var n acp.SessionNotification
			if json.Unmarshal(params, &n) == nil {
				c.mu.Lock()
				c.updates = append(c.updates, n.Update)
				c.mu.Unlock()
			}
		},
	})
	t.Cleanup(func() {
		cw.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("Serve did not return")
		}
	})
	var init acp.InitializeResponse
	c.call("initialize", acp.InitializeRequest{ProtocolVersion: 1}, &init)
	if init.ProtocolVersion != 1 || !init.AgentCapabilities.LoadSession || !init.AgentCapabilities.PromptCapabilities.Image || !init.AgentCapabilities.PromptCapabilities.EmbeddedContext {
		t.Fatalf("initialize = %+v", init)
	}
	return c
}

func (c *client) call(method string, params, out any) {
	c.t.Helper()
	if err := c.try(method, params, out); err != nil {
		c.t.Fatalf("%s: %v", method, err)
	}
}

func (c *client) try(method string, params, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return c.conn.Call(ctx, method, params, out)
}

func (c *client) newSession(dir string) acp.NewSessionResponse {
	c.t.Helper()
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: dir, McpServers: []acp.McpServer{}}, &res)
	return res
}

func (c *client) prompt(sid string, blocks ...acp.ContentBlock) (string, error) {
	var res acp.PromptResponse
	err := c.try("session/prompt", acp.PromptRequest{SessionID: sid, Prompt: blocks}, &res)
	c.mu.Lock()
	c.usage = res.Usage
	c.mu.Unlock()
	return res.StopReason, err
}

// take returns the updates so far, summarised, and forgets them.
func (c *client) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, u := range c.updates {
		if u.Kind == acp.UpdateConfigOption { // the model's name (TestDefaultNamesItsModel)
			continue
		}
		out = append(out, summary(u))
	}
	c.updates = nil
	return out
}

// text is the agent text of the updates so far.
func (c *client) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var b strings.Builder
	for _, u := range c.updates {
		if u.Kind == acp.UpdateAgentMessage {
			b.WriteString(u.Content.Text)
		}
	}
	return b.String()
}

func (c *client) find(kind, id string) []acp.ToolCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []acp.ToolCall
	for _, u := range c.updates {
		if u.Kind == kind && u.ToolCall != nil && u.ToolCall.ToolCallID == id {
			out = append(out, *u.ToolCall)
		}
	}
	return out
}

func summary(u acp.SessionUpdate) string {
	switch u.Kind {
	case acp.UpdateAgentMessage:
		return "msg:" + u.Content.Text
	case acp.UpdateAgentThought:
		return "thought:" + u.Content.Text
	case acp.UpdateToolCall, acp.UpdateToolCallUpdate:
		tc := u.ToolCall
		k := "call"
		if u.Kind == acp.UpdateToolCallUpdate {
			k = "upd"
		}
		return fmt.Sprintf("%s:%s:%s:%s:%s", k, tc.ToolCallID, tc.Kind, tc.Status, tc.Title)
	case acp.UpdatePlan:
		var parts []string
		for _, e := range u.Plan {
			parts = append(parts, e.Content+"="+e.Status)
		}
		return "plan:" + strings.Join(parts, ",")
	case acp.UpdateSubagent:
		var m struct{ ToolCallID, Message, Thought string }
		_ = json.Unmarshal(u.Raw, &m)
		return fmt.Sprintf("sub:%s:%s:%s", m.ToolCallID, m.Message, m.Thought)
	case acp.UpdateUsage:
		return fmt.Sprintf("usage:%d/%d", u.Usage.Used, u.Usage.Size)
	case acp.UpdateCurrentMode:
		return "mode:" + u.ModeID
	case acp.UpdateNotice, acp.UpdateCompaction:
		var m struct {
			Severity, Title, Description, Status, Trigger string
			TokensBefore                                  int64
		}
		_ = json.Unmarshal(u.Raw, &m)
		if u.Kind == acp.UpdateCompaction {
			return fmt.Sprintf("compaction:%s:%s:%d", m.Status, m.Trigger, m.TokensBefore)
		}
		return fmt.Sprintf("notice:%s:%s:%s", m.Severity, m.Title, m.Description)
	}
	return u.Kind
}

func expect(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("updates:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestStreamedText(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if s.SessionID == "" || s.Modes == nil || s.Modes.CurrentModeID != "default" {
		t.Fatalf("session/new = %+v", s)
	}
	var ids []string
	for _, m := range s.Modes.AvailableModes {
		ids = append(ids, m.ID)
	}
	if got := strings.Join(ids, ","); !strings.HasPrefix(got, "default,acceptEdits,plan") {
		t.Fatalf("modes = %s", got)
	}
	stop, err := c.prompt(s.SessionID, acp.TextBlock("hello"))
	if err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	// The cost comes with the usage.
	c.mu.Lock()
	cost := string(c.updates[len(c.updates)-1].Usage.Cost)
	c.mu.Unlock()
	if !strings.Contains(cost, `"amount":0.25`) || !strings.Contains(cost, `"currency":"USD"`) {
		t.Fatalf("cost = %s", cost)
	}
	// Deltas only: the consolidated messages repeat what streamed.
	expect(t, c.take(), []string{"thought:Hmm.", "msg:Hello ", "msg:world", "usage:115/100000"})
	// The turn's tokens come with its end, the cost with the usage.
	if u := c.usage; u == nil || *u != (acp.PromptUsage{TotalTokens: 135, InputTokens: 10, OutputTokens: 5, CachedReadTokens: 100, CachedWriteTokens: 20}) {
		t.Fatalf("prompt usage = %+v", u)
	}
}

// The init message's slash commands and skills fill the "/" menu: one
// available_commands_update, each name once, with the description Claude
// Code gave in its initialize reply.
func TestSlashCommandsFromInit(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("commands")); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var got []acp.AvailableCommand
	n := 0
	for _, u := range c.updates {
		if u.Kind == acp.UpdateCommands {
			got, n = u.Commands, n+1
		}
	}
	want := []acp.AvailableCommand{{Name: "compact", Description: "Compact the conversation"}, {Name: "review"}, {Name: "init"}, {Name: "pdf"}}
	if n != 1 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%d updates, commands %+v, want %+v", n, got, want)
	}
}

func TestToolsPermissionsAndPlan(t *testing.T) {
	c := newClient(t)
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	s := c.newSession(dir)
	c.answer = func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
		if req.ToolCall.Kind == "edit" {
			return acp.RequestPermissionResponse{Outcome: acp.Selected("always")}, nil
		}
		return acp.RequestPermissionResponse{Outcome: acp.Selected("allow")}, nil
	}
	stop, err := c.prompt(s.SessionID, acp.TextBlock("work"))
	if err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	// The Bash call is announced when its block starts streaming.
	bash := c.find(acp.UpdateToolCall, "tu1")
	if len(bash) != 1 || bash[0].Kind != "execute" {
		t.Fatalf("bash tool_call = %+v", bash)
	}
	var meta struct {
		ClaudeCode struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
	}
	_ = json.Unmarshal(bash[0].Meta, &meta)
	if meta.ClaudeCode.ToolName != "Bash" {
		t.Fatalf("bash _meta = %s", bash[0].Meta)
	}
	edit := c.find(acp.UpdateToolCall, "tu3")
	if len(edit) != 1 || len(edit[0].Content) != 1 || edit[0].Content[0].Type != "diff" ||
		edit[0].Content[0].OldText == nil || *edit[0].Content[0].OldText != "a" || edit[0].Content[0].NewText != "b" ||
		len(edit[0].Locations) != 1 || edit[0].Locations[0].Path != filepath.Join(dir, "a.txt") {
		t.Fatalf("edit tool_call = %+v", edit)
	}
	var done *acp.ToolCall
	for _, u := range c.find(acp.UpdateToolCallUpdate, "tu1") {
		if u.Status == acp.ToolCompleted {
			done = &u
		}
	}
	if done == nil || len(done.Content) != 1 || done.Content[0].Content.Text != "hi" {
		t.Fatalf("bash result = %+v", done)
	}
	expect(t, c.take(), []string{
		"call:tu1:execute:pending:Run command",
		"upd:tu1:execute:in_progress:Run echo hi",
		"upd:tu1::pending:",
		"upd:tu1::in_progress:",
		"msg:bash: allow input",
		"upd:tu1::completed:",
		"plan:Writing tests=in_progress,Ship=pending",
		"call:tu3:edit:in_progress:Edit a.txt",
		"upd:tu3::pending:",
		"upd:tu3::in_progress:",
		"msg:edit: allow perms=1 input",
		"upd:tu3::completed:",
		"msg:Done.",
		"usage:115/100000",
	})
	c.mu.Lock()
	perms := c.perms
	c.mu.Unlock()
	if len(perms) != 2 {
		t.Fatalf("permission requests = %d", len(perms))
	}
	p := perms[0]
	var opts []string
	for _, o := range p.Options {
		opts = append(opts, o.OptionID+"="+o.Kind)
	}
	if got := strings.Join(opts, ","); got != "allow=allow_once,always=allow_always,reject=reject_once" {
		t.Fatalf("options = %s", got)
	}
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(p.ToolCall.RawInput, &in)
	if p.SessionID != s.SessionID || p.ToolCall.ToolCallID != "tu1" || p.ToolCall.Title != "Run echo hi" || in.Command != "echo hi" {
		t.Fatalf("permission request = %+v", p)
	}
}

// A tool that needs no permission runs as soon as its input is complete.
func TestToolRunsWithoutPermission(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("run")); err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	expect(t, c.take(), []string{
		"call:tu1:execute:pending:Run command",
		"upd:tu1:execute:in_progress:Run pwd",
		"upd:tu1::completed:",
		"msg:Done.",
		"usage:115/100000",
	})
}

// A sub-agent's text and thinking are told as updates of its Task call
// (its card's latest message), not as the conversation's own, and its tool
// calls carry the call they belong to.
func TestSubagentSays(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("sub")); err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	expect(t, c.take(), []string{
		"call:tu1:think:in_progress:Map sign-in",
		"sub:tu1::Where is the handler?",
		"call:tu2:read:in_progress:Read h.go",
		"upd:tu2::completed:",
		"sub:tu1:The handler is h.go.:",
		"upd:tu1::completed:",
		"msg:Done.",
		"usage:115/100000",
	})
}

// A retried request and a rate limit near its end are notices (the limit
// told once), compacting the context a compaction that starts and ends.
func TestRetryRateLimitCompaction(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("retry")); err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	expect(t, c.take(), []string{
		"notice:warning:Retrying the request:attempt 1 of 10 · in 1.5s · overloaded",
		"paddock_rate_limits", // the window, for the gateway
		"notice:warning:Rate limit warning:91% of the 5h limit used · resets " + acp.ResetText(time.Unix(1900000000, 0)),
		"compaction:started::0",
		"compaction:completed:auto:167000",
		"msg:Done.",
		"usage:115/100000",
	})
}

// A session on Claude Code's own sign-in (direct) whose allowance is used
// up, or whose sign-in is gone, ends its turn at once as an error in
// Claude Code's own words, whether or not the result is marked one; the
// words are not told again as the agent's message.
func TestOwnSignInRefused(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	for _, tc := range []struct{ word, want string }{
		{"limit", "You've hit your session limit"},
		{"limit2", "You've hit your session limit"},
		{"auth", "Not logged in"},
	} {
		done := make(chan error, 1)
		go func() { _, err := c.prompt(s.SessionID, acp.TextBlock(tc.word)); done <- err }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), tc.want) || acp.ErrorKind(err) == acp.ErrorKindAccount {
				t.Fatalf("%s: %v", tc.word, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the turn did not end", tc.word)
		}
		if txt := c.text(); strings.Contains(txt, tc.want) {
			t.Fatalf("%s: told as the agent's words too: %q", tc.word, txt)
		}
	}
}

// The models are those Claude Code lists, and the efforts the current
// one takes: none for a model without efforts.
func TestModelsAndEfforts(t *testing.T) {
	c := newClient(t)
	var s acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{},
		Meta: json.RawMessage(`{"paddock":{"model":"sonnet"}}`)}, &s)
	if len(s.ConfigOptions) != 2 || len(s.ConfigOptions[0].Options) != 3 || s.ConfigOptions[0].Options[2].Name != "Haiku 4.5" {
		t.Fatalf("config options = %+v", s.ConfigOptions)
	}
	var levels []string
	for _, o := range s.ConfigOptions[1].Options {
		levels = append(levels, o.Value)
	}
	expect(t, levels, []string{"default", "low", "medium", "high"})
	var cfg struct {
		ConfigOptions []acp.ConfigOption `json:"configOptions"`
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: s.SessionID, ConfigID: "model", Value: "claude-haiku-4-5-20251001"}, &cfg)
	if len(cfg.ConfigOptions) != 1 || cfg.ConfigOptions[0].Current() != "claude-haiku-4-5-20251001" {
		t.Fatalf("after switching to Haiku 4.5: %+v", cfg.ConfigOptions)
	}
}

// After a compaction the context the last reply used is not told again:
// what is left comes with the next reply.
func TestCompactForgetsUsage(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("retry")); err != nil {
		t.Fatal(err)
	}
	c.take()
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("/compact")); err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	expect(t, c.take(), []string{"compaction:completed:manual:59000"})
}

// The same action reads the same whatever the tool is called: these are
// the words the Codex driver uses too.
func TestToolTitles(t *testing.T) {
	s := &session{cwd: "/w"}
	for _, tc := range []struct {
		name, input, want string
	}{
		{"Bash", `{"command":"go test ./..."}`, "Run go test ./..."},
		{"Read", `{"file_path":"/w/a/b.go"}`, "Read a/b.go"},
		{"Edit", `{"file_path":"/w/a/b.go"}`, "Edit a/b.go"},
		{"MultiEdit", `{"file_path":"/elsewhere/b.go"}`, "Edit /elsewhere/b.go"},
		{"Grep", `{"pattern":"TODO","path":"/w/internal"}`, `Search "TODO" in internal`},
		{"Glob", `{"pattern":"**/*.go"}`, `Search "**/*.go"`},
		{"WebSearch", `{"query":"webauthn"}`, `Search "webauthn"`},
		{"WebFetch", `{"url":"https://example.com/"}`, "Fetch https://example.com/"},
		{"mcp__github__create_issue", `{}`, "github: create_issue"},
		{"BashOutput", `{}`, "Read command output"},
	} {
		var in map[string]any
		_ = json.Unmarshal([]byte(tc.input), &in)
		if got := s.toolTitle(tc.name, in); got != tc.want {
			t.Errorf("%s: title %q, want %q", tc.name, got, tc.want)
		}
		if toolKind(tc.name) != "other" && s.toolTitle(tc.name, nil) == tc.name {
			t.Errorf("%s: its kind is known, yet its title is the tool's name", tc.name)
		}
	}
}

func TestReject(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	c.answer = func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
		return acp.RequestPermissionResponse{Outcome: acp.Selected("reject")}, nil
	}
	if _, err := c.prompt(s.SessionID, acp.TextBlock("work")); err != nil {
		t.Fatal(err)
	}
	if txt := c.text(); !strings.Contains(txt, "bash: deny") || !strings.Contains(txt, "edit: deny") {
		t.Fatalf("text = %q", txt)
	}
	var failed bool
	for _, u := range c.find(acp.UpdateToolCallUpdate, "tu1") {
		failed = failed || u.Status == acp.ToolFailed
	}
	if !failed {
		t.Fatal("rejected tool call did not fail")
	}
}

func TestCancel(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	asked := make(chan struct{})
	withdrawn := make(chan struct{})
	c.answer = func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
		close(asked)
		<-ctx.Done() // the agent withdraws the request on cancel
		close(withdrawn)
		return acp.RequestPermissionResponse{Outcome: acp.Cancelled()}, nil
	}
	type res struct {
		stop string
		err  error
	}
	got := make(chan res, 1)
	go func() {
		stop, err := c.prompt(s.SessionID, acp.TextBlock("wait"))
		got <- res{stop, err}
	}()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("no permission request")
	}
	if err := c.conn.Notify("session/cancel", acp.CancelNotification{SessionID: s.SessionID}); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-got:
		if r.err != nil || r.stop != acp.StopCancelled {
			t.Fatalf("prompt = %q, %v", r.stop, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled prompt did not return")
	}
	select {
	case <-withdrawn:
	case <-time.After(5 * time.Second):
		t.Fatal("permission request not withdrawn")
	}
	if txt := c.text(); !strings.Contains(txt, "reply: deny") || !strings.Contains(txt, "interrupt") {
		t.Fatalf("text = %q", txt)
	}
	// The session goes on.
	c.take()
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("ping")); err != nil || stop != acp.StopEndTurn || c.text() != "echo: ping" {
		t.Fatalf("after cancel: %q %v %q", stop, err, c.text())
	}
}

func TestModeAndModel(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if len(s.ConfigOptions) != 2 || s.ConfigOptions[0].Category != "model" || s.ConfigOptions[0].Current() != "default" ||
		s.ConfigOptions[1].Category != "thought_level" || s.ConfigOptions[1].Current() != "default" {
		t.Fatalf("config options = %+v", s.ConfigOptions)
	}
	c.call("session/set_mode", acp.SetModeRequest{SessionID: s.SessionID, ModeID: "acceptEdits"}, nil)
	if err := c.try("session/set_mode", acp.SetModeRequest{SessionID: s.SessionID, ModeID: "bogus"}, nil); !acp.IsCode(err, acp.CodeInvalidParams) {
		t.Fatalf("bogus mode: %v", err)
	}
	var cfg struct {
		ConfigOptions []acp.ConfigOption `json:"configOptions"`
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: s.SessionID, ConfigID: "model", Value: "opus"}, &cfg)
	if len(cfg.ConfigOptions) != 2 || cfg.ConfigOptions[0].Current() != "opus" {
		t.Fatalf("set model = %+v", cfg)
	}
	// A model by its full name is taken, and shows as a choice.
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: s.SessionID, ConfigID: "model", Value: "claude-opus-5-5[1m]"}, &cfg)
	if o := cfg.ConfigOptions[0]; o.Current() != "claude-opus-5-5[1m]" || len(o.Options) != 4 {
		t.Fatalf("set a full model name = %+v", o)
	}
	if _, err := c.prompt(s.SessionID, acp.TextBlock("mode")); err != nil {
		t.Fatal(err)
	}
	expect(t, c.take(), []string{"mode:acceptEdits", "msg:mode=acceptEdits", "usage:115/100000"})
}

func TestImagesAndStopReasons(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("image"), acp.ImageBlock("iVBORw0KGgo=", "image/png")); err != nil {
		t.Fatal(err)
	}
	if got := c.text(); got != "image: image/png 1" {
		t.Fatalf("text = %q", got)
	}
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("max")); err != nil || stop != acp.StopMaxTokens {
		t.Fatalf("max = %q, %v", stop, err)
	}
	// A conversation begun on another sign-in: the turn fails with an
	// error of its own kind, whichever way Claude Code tells it.
	for _, word := range []string{"other", "other2"} {
		_, err := c.prompt(s.SessionID, acp.TextBlock(word))
		if err == nil || acp.ErrorKind(err) != acp.ErrorKindAccount || !strings.Contains(err.Error(), "current sign-in") {
			t.Fatalf("%s: %v (kind %q)", word, err, acp.ErrorKind(err))
		}
	}
}

func TestLoadResumes(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	var res acp.LoadSessionResponse
	c.call("session/load", acp.LoadSessionRequest{SessionID: "abc-123", Cwd: dir, McpServers: []acp.McpServer{
		{Name: "bus", Command: "/bin/bus", Args: []string{"serve"}},
	}, Meta: json.RawMessage(`{"paddock":{"model":"claude/claude-haiku-5-5","effort":"low"}}`)}, &res)
	if res.Modes == nil || res.Modes.CurrentModeID != "default" {
		t.Fatalf("load = %+v", res)
	}
	if _, err := c.prompt("abc-123", acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	txt := c.text()
	// The session's model and effort go on, as at its start.
	for _, want := range []string{"--resume abc-123", "--model claude/claude-haiku-5-5", "--effort low", "--input-format stream-json", "--permission-prompt-tool stdio",
		// the servers in a file only this user reads, not on the command line
		`mcp={"mcpServers":{"bus":{"args":["serve"],"command":"/bin/bus","env":{},"type":"stdio"}}} mode=600`,
		"home=" + os.Getenv("HOME"), "var=passed"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("args text %q lacks %q", txt, want)
		}
	}
	if strings.Contains(txt, "--session-id") {
		t.Fatalf("load passed --session-id: %q", txt)
	}
	if strings.Contains(txt, `--mcp-config {`) {
		t.Fatalf("the MCP config is on the command line: %q", txt)
	}
}

func TestNewSessionID(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if txt := c.text(); !strings.Contains(txt, "--session-id "+s.SessionID) {
		t.Fatalf("args text %q lacks the session id %s", txt, s.SessionID)
	}
}

func TestCrashThenResume(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	_, err := c.prompt(s.SessionID, acp.TextBlock("crash"))
	if err == nil || !strings.Contains(err.Error(), "fatal: boom") || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("crash error = %v", err)
	}
	// The next prompt starts Claude again on the same conversation.
	c.take()
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if txt := c.text(); !strings.Contains(txt, "--resume "+s.SessionID) {
		t.Fatalf("restart args %q", txt)
	}
}

func TestPromptContent(t *testing.T) {
	got := claudeContent([]acp.ContentBlock{
		acp.TextBlock("look"),
		acp.LinkBlock("file:///w/a.go", "a.go"),
		acp.ResourceBlock("file:///w/b.go", "text/x-go", "package b"),
	})
	var texts []string
	for _, b := range got {
		texts = append(texts, b["type"].(string)+":"+b["text"].(string))
	}
	want := []string{"text:look", "text:[@a.go](file:///w/a.go)", "text:[@b.go](file:///w/b.go)\n<context ref=\"file:///w/b.go\">\npackage b\n</context>"}
	expect(t, texts, want)
}

// What _meta.paddock names goes on claude's command line, at the first
// start and at every later one; a changed effort reaches the running
// claude at once and goes on the command line of the next.
func TestLaunchEffortAndArgs(t *testing.T) {
	c := newClient(t)
	var s acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{},
		Meta: json.RawMessage(`{"paddock":{"effort":"high","model":"claude-opus-5-5","args":["--max-turns","3","--add-dir","/tmp/x"]}}`)}, &s)
	if len(s.ConfigOptions) != 2 || s.ConfigOptions[0].Current() != "claude-opus-5-5" || s.ConfigOptions[1].ID != "effort" ||
		s.ConfigOptions[1].Current() != "high" {
		t.Fatalf("config options = %+v", s.ConfigOptions)
	}
	auto := false
	for _, m := range s.Modes.AvailableModes {
		auto = auto || m.ID == "auto"
	}
	if !auto {
		t.Fatalf("no auto mode in %+v", s.Modes.AvailableModes)
	}
	c.call("session/set_mode", acp.SetModeRequest{SessionID: s.SessionID, ModeID: "auto"}, nil)
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	txt := c.text()
	for _, want := range []string{"--effort high", "--model claude-opus-5-5", "--max-turns 3 --add-dir /tmp/x", "--session-id " + s.SessionID} {
		if !strings.Contains(txt, want) {
			t.Errorf("no %q in the first start's args: %q", want, txt)
		}
	}
	var cfg struct {
		ConfigOptions []acp.ConfigOption `json:"configOptions"`
	}
	c.call("session/set_config_option", acp.SetConfigOptionRequest{SessionID: s.SessionID, ConfigID: "effort", Value: "xhigh"}, &cfg)
	if len(cfg.ConfigOptions) != 2 || cfg.ConfigOptions[1].Current() != "xhigh" {
		t.Fatalf("set effort = %+v", cfg)
	}
	if err := c.try("session/set_config_option", acp.SetConfigOptionRequest{SessionID: s.SessionID, ConfigID: "effort", Value: "bogus"}, nil); !acp.IsCode(err, acp.CodeInvalidParams) {
		t.Fatalf("bogus effort: %v", err)
	}
	// The running claude takes it now; the next one gets it at its start.
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if txt := c.text(); !strings.Contains(txt, "effort=xhigh") {
		t.Errorf("the running claude's effort: %q", txt)
	}
	_, _ = c.prompt(s.SessionID, acp.TextBlock("crash"))
	c.take()
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	txt = c.text()
	for _, want := range []string{"--effort xhigh", "--resume " + s.SessionID, "--max-turns 3", "--permission-mode auto"} {
		if !strings.Contains(txt, want) {
			t.Errorf("no %q in the restart's args: %q", want, txt)
		}
	}
}

func TestSyntheticReplyPreservesContextUsage(t *testing.T) {
	s := &session{}
	s.assistant("", json.RawMessage(`{"model":"claude-opus-5-5","usage":{"input_tokens":2,"cache_read_input_tokens":117000,"cache_creation_input_tokens":3000,"output_tokens":5}}`))
	s.assistant("", json.RawMessage(`{"model":"group/auto","usage":{"input_tokens":0,"output_tokens":0}}`))
	if !s.haveUsage || s.used != 120007 || s.modelID != "claude-opus-5-5" {
		t.Fatalf("context usage = %d (%t), model = %s", s.used, s.haveUsage, s.modelID)
	}
}

// The MCP config file lives while the session does and goes with it; one
// a killed driver left a day ago is cleaned away.
func TestMCPConfigFileRemoved(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	stale := filepath.Join(tmp, mcpDirPrefix+"old")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(stale, old, old)
	t.Cleanup(func() {
		if m, _ := filepath.Glob(filepath.Join(tmp, mcpDirPrefix+"*")); len(m) > 0 {
			t.Errorf("left after the session closed: %v", m)
		}
	})
	c := newClient(t)
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{
		{Name: "bus", Command: "/bin/bus", Env: []acp.EnvVariable{{Name: "PADDOCK_BUS_TOKEN", Value: "secret"}}},
	}}, &res)
	if _, err := c.prompt(res.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if txt := c.text(); strings.Contains(strings.SplitN(txt, " home=", 2)[0], "secret") || !strings.Contains(txt, `"PADDOCK_BUS_TOKEN":"secret"`) {
		t.Fatalf("args text %q", txt)
	}
	m, _ := filepath.Glob(filepath.Join(tmp, mcpDirPrefix+"*"))
	if len(m) != 1 || m[0] == stale {
		t.Fatalf("config folders %v", m)
	}
}

// An MCP server's request for input is a question in the queue: a link to
// open and a one-choice form are answered from its options, a longer form
// is declined with a notice, and a user dialog settles at its default.
func TestElicitation(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	pick := func(name string) {
		c.mu.Lock()
		c.answer = func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
			for _, o := range req.Options {
				if o.Name == name {
					return acp.RequestPermissionResponse{Outcome: acp.Selected(o.OptionID)}, nil
				}
			}
			return acp.RequestPermissionResponse{Outcome: acp.Cancelled()}, nil
		}
		c.perms = nil
		c.mu.Unlock()
	}
	for _, tc := range []struct{ word, pick, want, title string }{
		{"elicit-url", "I've opened it, continue", `answered {"action":"accept"}`, "Sign in to docs"},
		{"elicit-url", "Decline", `answered {"action":"decline"}`, "Sign in to docs"},
		{"elicit-choice", "us", `answered {"action":"accept","content":{"region":"us"}}`, "Pick a region"},
		{"elicit-choice", "nothing", `answered {"action":"cancel"}`, "Pick a region"},
		{"elicit-form", "", `answered {"action":"decline"}`, ""},
		{"dialog", "", `answered {}`, ""},
	} {
		pick(tc.pick)
		if _, err := c.prompt(s.SessionID, acp.TextBlock(tc.word)); err != nil {
			t.Fatal(err)
		}
		if got := c.text(); !strings.Contains(got, tc.want) {
			t.Errorf("%s/%s: %q, want %q", tc.word, tc.pick, got, tc.want)
		}
		c.mu.Lock()
		perms := c.perms
		c.mu.Unlock()
		switch {
		case tc.title == "" && len(perms) > 0:
			t.Errorf("%s asked %+v", tc.word, perms)
		case tc.title != "" && (len(perms) != 1 || perms[0].ToolCall.Title != tc.title):
			t.Errorf("%s asked %+v", tc.word, perms)
		}
	}
	found := false
	for _, u := range c.take() {
		found = found || strings.Contains(u, "asked for input Paddock can't show") && strings.Contains(u, "age, name")
	}
	if !found {
		t.Error("no notice for the form that can't be shown")
	}
}
