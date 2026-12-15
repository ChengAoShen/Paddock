package claudebridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/claudebridge/fakeclaude"
	"paddock/internal/config/hometest"
	"paddock/internal/netproxy"
	"paddock/internal/translate"
)

func TestMain(m *testing.M) {
	if fakeclaude.Active() {
		fakeclaude.Main()
	}
	os.Exit(hometest.Run(m))
}

func newFake(t *testing.T, max int) *Bridge { return newFakeMode(t, max, ModePrint) }

// modeNoTap is the interactive mode of a Claude Code that loads no tap
// (2.1.339 and later), its replies told whole from the transcript: a mode
// of the tests only.
const modeNoTap = "interactive-notap"

// testModes are the modes the bridge's tests run in: the interactive
// mode's fake needs a Unix terminal.
func testModes() []string {
	if runtime.GOOS == "windows" {
		return []string{ModePrint}
	}
	return []string{ModeInteractive, modeNoTap, ModePrint}
}

// tapped says whether a run in mode tells the windows of each reply's
// headers: a -p run and an interactive one with its tap.
func tapped(mode string) bool { return mode != modeNoTap }

func forModes(t *testing.T, f func(t *testing.T, mode string)) {
	for _, m := range testModes() {
		t.Run(m, func(t *testing.T) { f(t, m) })
	}
}

// newFakeMode is a bridge on the fake claude, in a home of its own: Claude
// Code's ~/.claude (its transcripts, -p's too) and Paddock's work folder
// are under it.
func newFakeMode(t *testing.T, max int, mode string, env ...string) *Bridge {
	t.Helper()
	if mode == modeNoTap {
		mode, env = ModeInteractive, append(env, "FAKE_NO_TAP=1")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	b := New(Options{Binary: os.Args[0], Env: append([]string{"FAKE_CLAUDE=1"}, env...), MaxRuns: max, RoomWait: 5 * time.Second, Mode: mode})
	t.Cleanup(func() {
		b.mu.Lock()
		for r := range b.runs {
			r.kill()
		}
		b.mu.Unlock()
	})
	return b
}

func text(s string) translate.Content { return translate.Content{{Type: "text", Text: s}} }

func readAll(t *testing.T, r *Reply) string {
	t.Helper()
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return string(b)
}

var echoTool = translate.Tool{Name: "echo", Description: "echo", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}

func TestPlainTurnAndNextTurnInSameRun(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		var mu sync.Mutex
		var got []claudeauth.Limit
		on := func(ls []claudeauth.Limit) { mu.Lock(); got = append(got, ls...); mu.Unlock() }
		req := translate.MsgRequest{Model: "claude-haiku-5-5", System: translate.SystemPrompt{{Type: "text", Text: "be brief"}},
			Messages: []translate.Message{{Role: "user", Content: text("hi there")}}}
		rep := b.Serve(context.Background(), Turn{Model: req.Model, Req: req, OnLimits: on})
		if rep.Status != 200 {
			t.Fatalf("status %d: %s", rep.Status, readAll(t, rep))
		}
		body := readAll(t, rep)
		if !strings.Contains(body, "turn=1") || !strings.Contains(body, "event: message_stop") {
			t.Fatalf("body %s", body)
		}
		// the reply as the agent echoes it, and a new question
		var said strings.Builder
		for _, line := range strings.Split(body, "\n") {
			if d, ok := strings.CutPrefix(line, "data: "); ok {
				var e translate.StreamEvent
				if json.Unmarshal([]byte(d), &e) == nil && e.Delta != nil {
					said.WriteString(e.Delta.Text)
				}
			}
		}
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(said.String())},
			translate.Message{Role: "user", Content: text("again")},
			translate.Message{Role: "system", Content: text("# Environment update\nPrimary working directory: /tmp")})
		rep = b.Serve(context.Background(), Turn{Model: req.Model, Req: req, OnLimits: on})
		body = readAll(t, rep)
		if !strings.Contains(body, "turn=2") || !strings.Contains(body, `said=\"again\"`) {
			t.Fatalf("next turn did not go on in the run: %s", body)
		}
		mu.Lock()
		defer mu.Unlock()
		found := false
		for _, l := range got {
			if l.Kind == "five_hour" && l.Used == 25 && l.ResetsAt.UTC().Year() == 2100 {
				found = true
			}
		}
		if !found && tapped(mode) {
			t.Fatalf("limits %+v", got)
		}
	})
}

func TestToolRoundTrip(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
			Messages: []translate.Message{{Role: "user", Content: text("please use tool")}}}
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
		body := readAll(t, rep)
		if !strings.Contains(body, `"name":"echo"`) || !strings.Contains(body, `"stop_reason":"tool_use"`) || strings.Contains(body, "mcp__paddock__") {
			t.Fatalf("first reply %s", body)
		}
		inner := text("pong")
		req.Messages = append(req.Messages,
			translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "toolu_fake1", Name: "echo", Input: json.RawMessage(`{"text":"ping"}`)}}},
			translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "toolu_fake1", Content: &inner}}})
		req.Messages = append(req.Messages,
			translate.Message{Role: "user", Content: text("<system-reminder>\nThe user hasn't heard from you in a while.\n</system-reminder>\n<system-reminder>\nPlan mode is active.\n</system-reminder>")},
			translate.Message{Role: "system", Content: text("# Environment update\nPrimary working directory: /tmp")},
			translate.Message{Role: "developer", Content: text("<system-reminder>\nThe user sent a new message while you were working:\nkeep going with the original plan\n\nPlease address this message and continue with your tasks\n</system-reminder>")})

		rep = b.Serve(context.Background(), Turn{Model: "m", Req: req})
		body = readAll(t, rep)
		if rep.Status != 200 || !strings.Contains(body, "tool said: ") || !strings.Contains(body, "pong") || !strings.Contains(body, "keep going with the original plan") || !strings.Contains(body, "Plan mode is active.") || (strings.Contains(body, "Environment update") || strings.Contains(body, "heard from you")) {
			t.Fatalf("second reply %d %s", rep.Status, body)
		}
		b.mu.Lock()
		n := len(b.runs)
		for r := range b.runs {
			if r.tui != (mode != ModePrint) {
				t.Errorf("run tui=%v in %s mode", r.tui, mode)
			}
		}
		b.mu.Unlock()
		if n != 1 {
			t.Fatalf("%d runs, want the one that waited", n)
		}
	})
}

func TestNewRunIsToldTheHistory(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{
			{Role: "user", Content: text("first")}, {Role: "assistant", Content: text("an answer no run gave")},
			{Role: "user", Content: text("second")}}}
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, "turn=1") || !strings.Contains(body, "current_turn") {
			t.Fatalf("%s", body)
		}
		p := firstPrompt(req)
		s, _ := json.Marshal(p)
		if !strings.Contains(string(s), "conversation_history") || !strings.Contains(string(s), "Assistant: an answer no run gave") {
			t.Fatalf("prompt %s", s)
		}
	})
}

func TestRejectedIsRateLimited(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("FAIL_LIMIT")}}}
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
		if rep.Status != 429 || rep.Header.Get("Retry-After") == "" || rep.Header.Get("anthropic-ratelimit-unified-status") != "rejected" {
			t.Fatalf("%d %v", rep.Status, rep.Header)
		}
	})
}

func TestConfigDirAndRoom(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 1, mode)
		dir := t.TempDir()
		for i, d := range []string{dir, ""} {
			req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("conversation " + string(rune('a'+i)))}}}
			rep := b.Serve(context.Background(), Turn{ConfigDir: d, Model: "m", Req: req})
			body := readAll(t, rep)
			if rep.Status != 200 || !strings.Contains(body, "dir="+d+" ") {
				t.Fatalf("%d %s", rep.Status, body)
			}
		}
	})
}

// A run is pointed at its account's home alone: a secure-storage dir
// from the environment would read another home's sign-in.
func TestCleanEnvDropsOtherHomes(t *testing.T) {
	env := cleanEnv([]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR=/elsewhere", "CLAUDE_CONFIG_DIR=/other", "KEEP=1"}, nil, "/mine")
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "/elsewhere") || strings.Contains(joined, "/other") || !strings.Contains(joined, "CLAUDE_CONFIG_DIR=/mine") || !strings.Contains(joined, "KEEP=1") {
		t.Fatalf("env %v", env)
	}
}

// A run gets this machine's proxy setting in place of the gateway's
// inherited variables, with loopback kept direct; a provider's own proxy
// (extra) wins.
func TestCleanEnvProxy(t *testing.T) {
	home := t.TempDir()
	netproxy.SetHome(home)
	t.Cleanup(func() { netproxy.SetHome("") })
	if err := netproxy.Save(home, netproxy.Setting{Mode: netproxy.ModeCustom, URL: "http://127.0.0.1:7890"}); err != nil {
		t.Fatal(err)
	}
	env := cleanEnv([]string{"HTTPS_PROXY=http://inherited:1", "https_proxy=http://inherited:1"}, nil, "")
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "inherited") || !strings.Contains(joined, "HTTPS_PROXY=http://127.0.0.1:7890") || !strings.Contains(joined, "NO_PROXY=127.0.0.1,localhost,::1") {
		t.Fatalf("env %v", env)
	}
	env = cleanEnv(nil, netproxy.EnvFor("http://own:3128"), "")
	last := "" // exec uses the last value of a name
	for _, kv := range env {
		if strings.HasPrefix(kv, "HTTPS_PROXY=") {
			last = kv
		}
	}
	if last != "HTTPS_PROXY=http://own:3128" {
		t.Fatalf("env %v", env)
	}
}

func TestNames(t *testing.T) {
	if bridgeName("Bash") != "Bash" || bridgeName("mcp__linear__get") != "mcp__linear__get" {
		t.Fatal("plain names changed")
	}
	a, c := bridgeName("fs/read"), bridgeName("fs_read")
	if a == c || strings.ContainsAny(a, "/.") || len(a) > 51 {
		t.Fatalf("%q %q", a, c)
	}
	s := objectSchema(json.RawMessage(`{"oneOf":[{"type":"object","properties":{"a":{}}},{"type":"object","properties":{"b":{}}}]}`))
	p := s["properties"].(map[string]any)
	if s["type"] != "object" || p["a"] == nil || p["b"] == nil {
		t.Fatalf("%v", s)
	}
}

func TestSystemTextDropsClaudeCodeLines(t *testing.T) {
	m := translate.MsgRequest{System: translate.SystemPrompt{
		{Type: "text", Text: "x-anthropic-billing-header: cc_version=2.1"},
		{Type: "text", Text: "You are Claude Code, Anthropic's official CLI for Claude.\nDo things."}},
		Tools: []translate.Tool{echoTool}, ToolChoice: &translate.ToolChoice{Type: "any"}}
	s := systemText(m)
	if strings.Contains(s, "billing") || strings.Contains(s, "official CLI") || !strings.HasPrefix(s, "Do things.") || !strings.Contains(s, "calling one of your tools") {
		t.Fatalf("%q", s)
	}
}

func TestParseLimits(t *testing.T) {
	ls := ParseLimits(json.RawMessage(`{"status":"rejected","rateLimitType":"seven_day_opus","resetsAt":2000000000}`))
	if len(ls) != 1 || ls[0].Used != 100 || ls[0].Kind != "seven_day_opus" {
		t.Fatalf("%+v", ls)
	}
}

func TestWarm(t *testing.T) {
	b := newFake(t, 1)
	if err := b.Warm(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
}

// Claude Code with tool search sends its MCP tools deferred: a
// placeholder at first, and a tool's definition once its ToolSearch has
// loaded it, in the request with that result (a tool_reference). The run
// that waited on the ToolSearch goes on: the tool is added to it, and
// Claude Code is told the tools changed with the call's answer
// (notifications/tools/list_changed, magpie's tuitools), lists them again
// and calls it.
func TestDeferredToolLoadedByToolSearch(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		search := translate.Tool{Name: "ToolSearch", Description: "Fetches full schema definitions for deferred tools",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`)}
		placeholder := translate.Tool{Name: deferredPlaceholder, Description: "never call this tool", DeferLoading: true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
		teammates := translate.Tool{Name: "mcp__paddock__list_teammates", Description: "List the agents on your team", DeferLoading: true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
		req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{search, placeholder},
			Messages: []translate.Message{{Role: "user", Content: text("please use search")}}}
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, `"name":"ToolSearch"`) || !strings.Contains(body, `"stop_reason":"tool_use"`) {
			t.Fatalf("first reply %s", body)
		}
		b.mu.Lock()
		for r := range b.runs {
			for _, tl := range r.tools {
				if tl["name"] == deferredPlaceholder {
					t.Errorf("the placeholder is offered")
				}
			}
		}
		b.mu.Unlock()
		ref := translate.Content{{Type: "tool_reference", ToolName: teammates.Name}}
		req.Tools = []translate.Tool{search, teammates, placeholder}
		req.Messages = append(req.Messages,
			translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "toolu_fake_s", Name: "ToolSearch",
				Input: json.RawMessage(`{"query":"select:mcp__paddock__list_teammates"}`)}}},
			translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "toolu_fake_s", Content: &ref}, {Type: "text", Text: "Tool loaded."}}})
		var told resends
		body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on}))
		if strings.Contains(body, "No such tool") || !strings.Contains(body, `"name":"mcp__paddock__list_teammates"`) || !strings.Contains(body, `"stop_reason":"tool_use"`) {
			t.Fatalf("after the tool search %s", body)
		}
		if w := told.all(); len(w) != 0 {
			t.Fatalf("the loaded tool moved the run: %q", w)
		}
		r := onlyRun(t, b)
		r.mu.Lock()
		has := r.defs[teammates.Name] != "" && r.toolsHash == toolsKey(req.Tools)
		r.mu.Unlock()
		if !has {
			t.Fatal("the loaded tool wasn't added to the run")
		}
		team := text("alice, bob")
		req.Messages = append(req.Messages,
			translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "toolu_fake2", Name: "mcp__paddock__list_teammates", Input: json.RawMessage(`{}`)}}},
			translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "toolu_fake2", Content: &team}}})
		body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, "teammates said: ") || !strings.Contains(body, "alice, bob") {
			t.Fatalf("the tool's result %s", body)
		}
		if w := told.all(); len(w) != 0 {
			t.Fatalf("resent: %q", w)
		}
	})
}

// The answer to a call whose run's tools changed is an SSE stream with
// list_changed first, and waits for the tools to be listed again; a GET
// stream held open is told so too.
func TestToolsChangedTold(t *testing.T) {
	b := newFake(t, 2)
	req := toolTurn("alpha")
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	late := translate.Tool{Name: "loaded_late", Description: "late", InputSchema: json.RawMessage(`{"type":"object"}`)}
	next := answered(req, "pong")
	next.Tools = append(next.Tools, late)
	var told resends
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: next, OnResend: told.on}))
	if len(told.all()) != 0 || !strings.Contains(body, "pong (tools listed again: echo,loaded_late)") {
		t.Fatalf("(%q) %s", told.all(), body)
	}
	// a GET stream: list_changed comes on it
	r := onlyRun(t, b)
	addr, _ := b.server()
	get, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/mcp/"+r.token, nil)
	get.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	waitFor(t, "the GET stream", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.notify != nil })
	old := listWait
	listWait = 100 * time.Millisecond
	t.Cleanup(func() { listWait = old })
	r.mu.Lock()
	r.toolsChanged = true
	r.mu.Unlock()
	post := httptest.NewRecorder()
	r.tellToolsChanged(post, httptest.NewRequest(http.MethodPost, "/", nil))
	line := make([]byte, 200)
	n, _ := resp.Body.Read(line)
	if !strings.Contains(string(line[:n]), "notifications/tools/list_changed") {
		t.Fatalf("GET stream said %q", line[:n])
	}
}

// The same tools in another order, or with the placeholder, are the same
// run's; a tool search's result names the loaded tool as the run calls it.
func TestToolsKeyAndToolReference(t *testing.T) {
	a := translate.Tool{Name: "a", InputSchema: json.RawMessage(`{"type":"object"}`)}
	c := translate.Tool{Name: "c", InputSchema: json.RawMessage(`{"type":"object"}`)}
	p := translate.Tool{Name: deferredPlaceholder, DeferLoading: true}
	if toolsKey([]translate.Tool{a, c}) != toolsKey([]translate.Tool{c, p, a}) {
		t.Fatal("order or the placeholder changed the key")
	}
	if toolsKey([]translate.Tool{a}) == toolsKey([]translate.Tool{a, c}) {
		t.Fatal("a new tool kept the key")
	}
	ref := translate.Content{{Type: "tool_reference", ToolName: "mcp__paddock__delegate"}}
	res := resultOf(translate.Block{Type: "tool_result", Content: &ref})
	if len(res.content) != 1 || !strings.Contains(res.content[0]["text"].(string), "(call it as mcp__paddock__delegate)") {
		t.Fatalf("%v", res.content)
	}
	// Paddock's own MCP tools are offered without the prefix, so the run
	// calls them by the agent's name; others keep theirs
	if offeredName("mcp__paddock__delegate") != "delegate" || offeredName("mcp__linear__get") != "mcp__linear__get" || offeredName("echo") != "echo" {
		t.Fatal("offered names")
	}
}

func TestRetireWaitingRequiresToolResult(t *testing.T) {
	b := New(Options{})
	r := &run{state: stWaiting, lastIDs: map[string]bool{"pending": true}}
	b.runs[r] = true
	turn := Turn{Req: translate.MsgRequest{Messages: []translate.Message{
		{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "pending", Name: "echo"}}},
	}}}
	if why := b.retireWaiting(turn); why != "" || r.state != stWaiting {
		t.Fatalf("history-only request changed waiting run: reason %q, state %d", why, r.state)
	}

	turn.Req.Messages = append(turn.Req.Messages,
		translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "pending"}}},
		translate.Message{Role: "system", Content: text("# Environment update")})
	if why := b.retireWaiting(turn); why == "" || r.state != stDead {
		t.Fatalf("matching result did not retire waiting run: reason %q, state %d", why, r.state)
	}
}

func TestNextTurnIgnoresNudgeOnlyTail(t *testing.T) {
	turn := Turn{Req: translate.MsgRequest{Messages: []translate.Message{
		{Role: "assistant", Content: text("Done.")},
		{Role: "system", Content: text("The user hasn't heard from you in a while.")},
	}}}
	if _, after := nextTurn(turn); len(after) != 0 {
		t.Fatalf("nudge-only tail produced a new user message: %+v", after)
	}
}

// A run keeps the prompt the agent sent: Claude Code neither compacts it,
// adds a memory to it, offers the account's claude.ai MCP servers nor names
// an Artifact scratchpad, whatever the gateway's environment says.
func TestRunEnvKeepsThePrompt(t *testing.T) {
	t.Setenv("DISABLE_AUTO_COMPACT", "0")
	t.Setenv("ENABLE_CLAUDEAI_MCP_SERVERS", "1")
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 2, mode)
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m",
			Req: translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("SAY_ENV")}}}}))
		for _, want := range []string{"DISABLE_AUTO_COMPACT=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "ENABLE_CLAUDEAI_MCP_SERVERS=0", "CLAUDE_CODE_DISABLE_ARTIFACT=1"} {
			if !strings.Contains(body, want) {
				t.Fatalf("the run has no %s: %s", want, body)
			}
		}
	})
}

// A next turn goes on in its run when the agent echoes the run's reply
// spaced and split its own way, and past Claude Code's own "No response
// requested." after a cancelled turn (magpie's messageWords,
// pastLocalReply): the run's last reply is still the one before it.
func TestNextTurnPastWhitespaceAndLocalReply(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 2, mode)
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi there")}}}
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		echoed := strings.Join(strings.Fields(replyOf(body)), "\n  ")
		req.Messages = append(req.Messages,
			translate.Message{Role: "assistant", Content: translate.Content{{Type: "text", Text: echoed[:5]}, {Type: "text", Text: echoed[5:] + "\n"}}},
			translate.Message{Role: "user", Content: text("never mind that")},
			translate.Message{Role: "assistant", Content: text(noResponse)},
			translate.Message{Role: "user", Content: text("again")})
		var told resends
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on})
		body = readAll(t, rep)
		if !strings.Contains(body, "turn=2") || len(told.all()) != 0 {
			t.Fatalf("the next turn didn't go on in its run (%q): %s", told.all(), body)
		}
		if !strings.Contains(body, `again`) {
			t.Fatalf("the new message wasn't sent: %s", body)
		}
	})
}

// A turn asking another effort goes on in its run, told the level first:
// -p by apply_flag_settings, the interactive mode by its tap's guard file
// (magpie's setEffort, setTUIEffort). With no tap to tell it, a new run
// resumes at the level (suspendForEffort), not told the conversation again.
// A turn asking none after one asking a level goes on
// only in a run started at none.
func TestEffortChangeKeepsTheRun(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 2, mode)
		// with a tool: not a one-off ask, whose run is let go once answered
		req := first(t, b, translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, Messages: []translate.Message{{Role: "user", Content: text("hi")}}}, "again")
		var told resends
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req, Effort: "high", OnResend: told.on}))
		if !strings.Contains(body, "effort=high") {
			t.Fatalf("the turn didn't run at high: %s", body)
		}
		kept := strings.Contains(body, "turn=2")
		if !kept || len(told.all()) > 0 {
			t.Fatalf("the conversation was told again or the session not kept (%q): %s", told.all(), body)
		}
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(body))},
			translate.Message{Role: "user", Content: text("once more")})
		body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req, Effort: "", OnResend: told.on}))
		// back to Claude Code's own: an interactive run started at none goes on
		if kept := !strings.Contains(body, "turn=1"); kept != (mode != ModePrint) || !strings.Contains(body, "effort= ") {
			t.Fatalf("back to none (kept %v): %s", kept, body)
		}
	})
}

// A turn that turns thinking off runs with --thinking disabled (magpie's
// ThinkOff), and goes on only in a run that has it off too.
func TestThinkingOff(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		off := &translate.Thinking{Type: "disabled"}
		req := translate.MsgRequest{Model: "m", Thinking: off, Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, "thinking=disabled") {
			t.Fatalf("thinking wasn't turned off: %s", body)
		}
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(body))},
			translate.Message{Role: "user", Content: text("again")})
		body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, "turn=2") || !strings.Contains(body, "thinking=disabled") {
			t.Fatalf("the next turn with thinking off didn't go on in its run: %s", body)
		}
		req.Thinking = nil
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(body))},
			translate.Message{Role: "user", Content: text("thinking on")})
		body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, "turn=1") || strings.Contains(body, "thinking=disabled") {
			t.Fatalf("a turn with thinking on went on in a run with it off: %s", body)
		}
	})
}

// A next turn sent the moment the reply's message_stop is read (before the
// body ends and before the run is parked) goes on in the same run.
func TestNextTurnAtMessageStopJoinsRun(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
		var got strings.Builder
		buf := make([]byte, 512)
		for !strings.Contains(got.String(), "event: message_stop") {
			n, err := rep.Body.Read(buf)
			got.Write(buf[:n])
			if err != nil {
				break
			}
		}
		go io.Copy(io.Discard, rep.Body) // a client goes on reading
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(got.String()))},
			translate.Message{Role: "user", Content: text("again")})
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
		if !strings.Contains(body, "turn=2") {
			t.Fatalf("the next turn started a new run: %s", body)
		}
	})
}
