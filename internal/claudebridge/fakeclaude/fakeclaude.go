// Package fakeclaude is a stand-in for the `claude` binary in tests: a
// test binary re-runs itself as it (Main) when FAKE_CLAUDE=1. It speaks
// Claude Code's stream-json, calls the bridge's MCP server for a tool when
// a message says "use tool", and reports plan windows.
package fakeclaude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Active reports whether this process should act as claude.
func Active() bool { return os.Getenv("FAKE_CLAUDE") == "1" }

var out = bufio.NewWriter(os.Stdout)

func emit(v any) {
	b, _ := json.Marshal(v)
	out.Write(b)
	out.WriteByte('\n')
	out.Flush()
}

func ev(e map[string]any) {
	emit(map[string]any{"type": "stream_event", "event": e, "parent_tool_use_id": nil})
}

// Main runs the fake and exits.
func Main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		v := os.Getenv("FAKE_VERSION")
		if v == "" {
			v = "9.9.9"
		}
		fmt.Println(v + " (Claude Code)")
		os.Exit(0)
	}
	mcpURL, model := "", ""
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--mcp-config":
			var c struct {
				Servers map[string]struct {
					URL string `json:"url"`
				} `json:"mcpServers"`
			}
			cfg := []byte(args[i+1])
			if b, err := os.ReadFile(args[i+1]); err == nil {
				cfg = b // a file, as Claude Code also takes it
			}
			_ = json.Unmarshal(cfg, &c)
			mcpURL = c.Servers["paddock"].URL
		case "--model":
			model = args[i+1]
		}
	}
	if len(args) > 0 && args[0] == "-p" && !contains(args, "stream-json") {
		// a warm-up: plain -p with a json result
		io.ReadAll(os.Stdin)
		fmt.Println(`{"type":"result","is_error":false,"result":"hi"}`)
		os.Exit(0)
	}
	if !contains(args, "-p") {
		interactive(args, mcpURL)
		os.Exit(0)
	}
	n := printSession(args)
	emit(map[string]any{"type": "system", "subtype": "init", "model": model})
	q := &queue{row: printRow}
	lines := make(chan []byte, 16)
	go func() {
		defer close(lines)
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(make([]byte, 1<<20), 64<<20)
		for in.Scan() {
			var m struct {
				Type    string `json:"type"`
				Message struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(in.Bytes(), &m) == nil && m.Type == "user" {
				said := ""
				for _, c := range m.Message.Content {
					said += c.Text
				}
				if q.hold(said) {
					continue
				}
			}
			lines <- bytes.Clone(in.Bytes())
		}
	}()
	for line := range lines {
		var m struct {
			Type    string `json:"type"`
			ID      string `json:"request_id"`
			Request struct {
				Subtype  string `json:"subtype"`
				Settings struct {
					Effort *string `json:"effortLevel"`
				} `json:"settings"`
			} `json:"request"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		if m.Type == "control_request" {
			// Claude Code's SDK changes a setting so (apply_flag_settings)
			if m.Request.Subtype == "apply_flag_settings" && m.Request.Settings.Effort != nil {
				effortNow = m.Request.Settings.Effort
			}
			emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m.ID}})
			continue
		}
		var text strings.Builder
		for _, c := range m.Message.Content {
			text.WriteString(c.Text)
		}
		t := text.String()
		n++
		printRow(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": t}})
		_, opusSpent := os.Stat(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".fake-opus-spent"))
		_, noMythos := os.Stat(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".fake-no-mythos"))
		switch {
		case noMythos == nil && strings.Contains(model, "mythos"):
			emit(map[string]any{"type": "result", "is_error": true, "result": "There's an issue with the selected model (" + model + "). It may not exist or you may not have access to it. Run --model to pick a different model."})
		case opusSpent == nil && strings.Contains(model, "opus"):
			// this account's "Week · Opus" is used up; its other models go on
			emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "rejected", "resetsAt": 4102444800, "rateLimitType": "seven_day_opus"}})
			emit(map[string]any{"type": "result", "is_error": true, "result": "You've hit your Opus limit"})
		case strings.Contains(t, "HANG_BEFORE"):
			// a turn that takes long to begin: its request may be cancelled
			time.Sleep(time.Minute)
		case strings.Contains(t, "HANG_MID"):
			// a reply that begins and takes long to go on
			ev(map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg_%d", n), "type": "message", "role": "assistant", "model": "fake",
				"content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
			ev(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
			ev(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "thinking it over"}})
			time.Sleep(time.Minute)
		case strings.Contains(t, "SAY_ENV"):
			message(fmt.Sprintf("msg_%d", n), []string{envSaid()}, nil, "end_turn")
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		case strings.Contains(t, "FAIL_LIMIT"):
			emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "rejected", "resetsAt": 4102444800, "rateLimitType": "five_hour"}})
			emit(map[string]any{"type": "result", "is_error": true, "result": "You've hit your session limit"})
		case strings.Contains(t, "use websearch"):
			webSearch(args, n, t, message, func(id string, isErr bool, res any) {
				emit(map[string]any{"type": "user", "parent_tool_use_id": nil, "tool_use_result": res, "message": map[string]any{"role": "user",
					"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isErr, "content": fmt.Sprint(res)}}}})
			})
			limits()
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		case strings.Contains(t, "use search"):
			say := func(id string, texts []string, tc *toolCall, stop string) { message(id, texts, tc, stop) }
			search(mcpURL, n, t, say, func(string, string) {})
			limits()
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		case strings.Contains(current(t), "use tool"):
			message(fmt.Sprintf("msg_%d_a", n), nil, &toolCall{useID(t), "mcp__paddock__echo", `{"text":"ping"}`}, "tool_use")
			q.turn(true)
			res := callTool(mcpURL, "echo", `{"text":"ping"}`, useID(t))
			q.turn(false)
			printRow(map[string]any{"type": "user", "message": map[string]any{"role": "user",
				"content": []any{map[string]any{"type": "tool_result", "tool_use_id": useID(t), "content": res}}}})
			message(fmt.Sprintf("msg_%d_b", n), []string{"tool said: ", res + q.said()}, nil, "end_turn")
			limits()
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		default:
			if strings.Contains(t, "CREDITS_OUT") && strings.Contains(flagsOf(args), "fast=true") {
				// fast mode refused: Claude Code goes on at standard speed and says so
				emit(map[string]any{"type": "system", "subtype": "notification", "text": "Fast mode disabled · Out of usage credits"})
			}
			short := t
			if len(short) > 40 {
				short = short[len(short)-40:]
			}
			message(fmt.Sprintf("msg_%d", n), []string{"hello ", fmt.Sprintf("turn=%d dir=%s said=%q %s", n, os.Getenv("CLAUDE_CONFIG_DIR"), short, flagsOf(args))}, nil, "end_turn")
			limits()
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		}
		printRow(map[string]any{"type": "system", "subtype": "turn_duration", "durationMs": 5})
	}
	os.Exit(0)
}

// envSaid tells the variables that keep a run's prompt as the agent sent
// it, as the run has them.
func envSaid() string {
	var sb strings.Builder
	for _, k := range []string{"DISABLE_AUTO_COMPACT", "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "ENABLE_CLAUDEAI_MCP_SERVERS", "CLAUDE_CODE_DISABLE_ARTIFACT"} {
		fmt.Fprintf(&sb, "%s=%s ", k, os.Getenv(k))
	}
	return sb.String()
}

// useID is the id of the echo call "use tool" makes: toolu_fake1, or
// toolu_<word> for "use tool as <word>", so conversations running at once
// make calls of their own.
func useID(t string) string {
	if _, rest, ok := strings.Cut(current(t), "use tool as "); ok {
		if w := strings.Fields(rest); len(w) > 0 {
			return "toolu_" + w[0]
		}
	}
	return "toolu_fake1"
}

// current is the turn to answer in a message that tells the conversation
// so far: what follows its last "Human: ", as a person reads it.
func current(t string) string {
	if i := strings.LastIndex(t, "Human: "); i >= 0 {
		return t[i:]
	}
	return t
}

// effortNow is the effort the run was told since it started, nil when none
// (-p's apply_flag_settings).
var effortNow *string

// guardEffort is the effort the bridge's guard file asks a run's requests
// at, as tap.js reads it; "" when there is none or no tap is loaded.
func guardEffort() string {
	f := os.Getenv("PADDOCK_CLAUDE_GUARD")
	if f == "" {
		return ""
	}
	b, _ := os.ReadFile(f)
	var g struct {
		Effort string `json:"effort"`
	}
	_ = json.Unmarshal(b, &g)
	return g.Effort
}

// flagsOf tells, for the reply, what the run was started as: its model
// (with [1m] for the 1M variant), effort and fast mode; the effort as the
// run was told since.
func flagsOf(args []string) string {
	model, effort, fast, think := "", "", false, ""
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--model":
			model = args[i+1]
		case "--effort":
			effort = args[i+1]
		case "--thinking":
			think = " thinking=" + args[i+1]
		case "--settings":
			var s map[string]any
			_ = json.Unmarshal([]byte(args[i+1]), &s)
			fast = s["fastMode"] == true
		}
	}
	if effortNow != nil {
		effort = *effortNow
	}
	cwd, _ := os.Getwd()
	return fmt.Sprintf("model=%s effort=%s fast=%v bash=%v cwd=%s scratch=%v%s", model, effort, fast, BuiltinOn(args, "Bash"), cwd, scratchNote(args), think)
}

// scratchNote says whether the run's instructions say its folder isn't the
// user's.
func scratchNote(args []string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--system-prompt-file" {
			b, _ := os.ReadFile(args[i+1])
			return strings.Contains(string(b), "scratch folder")
		}
	}
	return false
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

type toolCall struct{ id, name, input string }

// printRows is the transcript of a -p run's session, "" when it keeps
// none (--no-session-persistence).
var printRows string

// printSession reads a -p run's session flags: --session-id starts one,
// --resume goes on in one, ending as Claude Code does when there is none.
// It returns how many turns the session had.
func printSession(args []string) int {
	sid, resume := "", false
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--session-id":
			sid = args[i+1]
		case "--resume":
			sid, resume = args[i+1], true
		}
	}
	if sid == "" || contains(args, "--no-session-persistence") {
		return 0
	}
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".claude")
	}
	dir := filepath.Join(home, "projects", "print")
	_ = os.MkdirAll(dir, 0o700)
	printRows = filepath.Join(dir, sid+".jsonl")
	_ = os.WriteFile(filepath.Join(dir, sid+".args"), []byte(strings.Join(args, "\n")), 0o600)
	if !resume {
		return 0
	}
	old, err := os.ReadFile(printRows)
	if err != nil || os.Getenv("FAKE_RESUME_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "No conversation found with session ID: "+sid)
		os.Exit(1)
	}
	// By the replies that ended a turn, not by the "turn_duration" rows:
	// those are written after the turn's result, and a run let go in
	// between (a busy CI machine) ended without its last one.
	return strings.Count(string(old), `"stop_reason":"end_turn"`)
}

func printRow(v any) {
	if printRows == "" {
		return
	}
	b, _ := json.Marshal(v)
	w, _ := os.OpenFile(printRows, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	w.Write(append(b, '\n'))
	w.Close()
}

func message(id string, texts []string, tc *toolCall, stop string) {
	var content []any
	if len(texts) > 0 {
		content = append(content, map[string]any{"type": "text", "text": strings.Join(texts, "")})
	}
	if tc != nil {
		content = append(content, map[string]any{"type": "tool_use", "id": tc.id, "name": tc.name, "input": json.RawMessage(tc.input)})
	}
	defer func() {
		for _, c := range content {
			printRow(map[string]any{"type": "assistant", "message": map[string]any{"id": id, "role": "assistant", "content": []any{c}, "stop_reason": stop}})
		}
	}()
	ev(map[string]any{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant", "model": "fake",
		"content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
	idx := 0
	if len(texts) > 0 {
		ev(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, t := range texts {
			ev(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "text_delta", "text": t}})
		}
		ev(map[string]any{"type": "content_block_stop", "index": idx})
		idx++
	}
	if tc != nil {
		ev(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "tool_use", "id": tc.id, "name": tc.name, "input": map[string]any{}}})
		ev(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": tc.input}})
		ev(map[string]any{"type": "content_block_stop", "index": idx})
	}
	ev(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": 5}})
	ev(map[string]any{"type": "message_stop"})
}

func limits() {
	emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "allowed", "resetsAt": 4102444800, "rateLimitType": "five_hour",
		"unifiedWindows": map[string]any{"five_hour": map[string]any{"utilization": 0.25, "resetsAt": 4102444800, "status": "allowed"},
			"seven_day": map[string]any{"utilization": 0.5, "resetsAt": 4102444800, "status": "allowed"}}}})
}

// rpc makes one MCP request, taking its answer as JSON or, as Claude
// Code's MCP client does, as an SSE stream: told the tools changed
// there, it lists them again (relisted) before it reads on.
func rpc(url string, id int, method string, params any) map[string]any {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	defer resp.Body.Close()
	var out map[string]any
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		d, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(d), &m) != nil {
			continue
		}
		if m["method"] == "notifications/tools/list_changed" {
			names := toolNames(rpc(url, 9, "tools/list", map[string]any{}))
			relistedMu.Lock()
			relisted = names
			relistedMu.Unlock()
			continue
		}
		if m["id"] != nil {
			return m
		}
	}
	return out
}

// relisted is the tools listed again after the server said they changed.
var (
	relistedMu sync.Mutex
	relisted   []string
)

func toolNames(list map[string]any) []string {
	r, _ := list["result"].(map[string]any)
	tools, _ := r["tools"].([]any)
	var names []string
	for _, tl := range tools {
		if m, ok := tl.(map[string]any); ok {
			names = append(names, fmt.Sprint(m["name"]))
		}
	}
	return names
}

// loaded is the deferred tool "use search" loads: the agent's tool from
// Paddock's MCP server, which the run's server offers as list_teammates,
// so the run calls it by the agent's own name.
const loaded, loadedMCP = "mcp__paddock__list_teammates", "list_teammates"

// search loads a deferred tool through the agent's ToolSearch and calls
// it, as Claude Code does with tool search on; told of a ToolSearch that
// loaded it already (a conversation told in full), it calls the tool. A
// tool the run doesn't offer fails as Claude Code fails it.
func search(url string, n int, t string, say func(id string, texts []string, tc *toolCall, stop string), result func(id, res string)) {
	if !strings.Contains(current(t), "Tool loaded: "+loaded) {
		say(fmt.Sprintf("msg_%d_s", n), nil, &toolCall{"toolu_fake_s", "mcp__paddock__ToolSearch", `{"query":"select:` + loaded + `"}`}, "tool_use")
		result("toolu_fake_s", callTool(url, "ToolSearch", `{"query":"select:`+loaded+`"}`, "toolu_fake_s"))
	}
	if !listed(url, loadedMCP) {
		say(fmt.Sprintf("msg_%d_e", n), []string{"Error: No such tool available: " + loaded}, nil, "end_turn")
		return
	}
	say(fmt.Sprintf("msg_%d_c", n), nil, &toolCall{"toolu_fake2", loaded, `{}`}, "tool_use")
	res := callTool(url, loadedMCP, `{}`, "toolu_fake2")
	result("toolu_fake2", res)
	say(fmt.Sprintf("msg_%d_d", n), []string{"teammates said: ", res}, nil, "end_turn")
}

// webSearch answers "use websearch" as Claude Code with its own WebSearch
// does: a message calling it, the result (user, with what it found as
// tool_use_result), and a message after; "websearch fails" has the search
// fail. A run without the tool answers in words.
func webSearch(args []string, n int, t string, say func(id string, texts []string, tc *toolCall, stop string), user func(id string, isErr bool, res any)) {
	if !BuiltinOn(args, "WebSearch") || os.Getenv("FAKE_NO_WEBSEARCH") == "1" {
		say(fmt.Sprintf("msg_%d", n), []string{"I have no web search"}, nil, "end_turn")
		return
	}
	say(fmt.Sprintf("msg_%d_a", n), []string{"Searching. "}, &toolCall{"toolu_web1", "WebSearch", `{"query":"go version"}`}, "tool_use")
	if strings.Contains(t, "websearch fails") {
		user("toolu_web1", true, "Error: search unavailable")
		say(fmt.Sprintf("msg_%d_b", n), []string{"The search failed."}, nil, "end_turn")
		return
	}
	user("toolu_web1", false, map[string]any{"query": "go version", "durationSeconds": 1.5, "results": []any{
		map[string]any{"tool_use_id": "srvtoolu_fake1", "content": []any{
			map[string]any{"title": "All releases", "url": "https://go.dev/dl"},
			map[string]any{"title": "Release History", "url": "https://go.dev/doc/devel/release"}}},
		"Go 1.27 is the current stable release."}})
	say(fmt.Sprintf("msg_%d_b", n), []string{"Go 1.27 (https://go.dev/dl)"}, nil, "end_turn")
}

// BuiltinOn says whether Claude Code, started with args, would run its own
// tool name without asking anyone: the tool is in its set (--tools; every
// one without the flag), not denied (--disallowedTools), and allowed
// (--allowedTools), or permissions are skipped. Claude Code runs a read-only
// command (ls) without asking in its default mode too.
func BuiltinOn(args []string, name string) bool {
	tools, hasTools, mode := "", false, "default"
	var allowed, denied string
	for i := 0; i < len(args); i++ {
		v := ""
		if i+1 < len(args) {
			v = args[i+1]
		}
		switch args[i] {
		case "--tools":
			tools, hasTools = v, true
		case "--allowedTools":
			allowed = v
		case "--disallowedTools":
			denied = v
		case "--permission-mode":
			mode = v
		case "--dangerously-skip-permissions":
			mode = "bypassPermissions"
		}
	}
	in := func(list string) bool {
		for _, x := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
			if x == name {
				return true
			}
		}
		return false
	}
	if hasTools && tools != "default" && !in(tools) || in(denied) {
		return false
	}
	return mode != "dontAsk" || in(allowed)
}

// listed reports whether the run's MCP server lists the tool.
func listed(url, name string) bool {
	list := rpc(url, 2, "tools/list", map[string]any{})
	r, _ := list["result"].(map[string]any)
	tools, _ := r["tools"].([]any)
	for _, tl := range tools {
		if m, ok := tl.(map[string]any); ok && m["name"] == name {
			return true
		}
	}
	return false
}

// callTool calls the run's MCP tool for the tool_use id, as Claude Code
// does: the id in the call's _meta, unless FAKE_NO_TOOL_ID=1.
func callTool(url, name, args, id string) string {
	rpc(url, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	list := rpc(url, 2, "tools/list", map[string]any{})
	if !strings.Contains(fmt.Sprint(list), name) {
		return "tool not listed"
	}
	params := map[string]any{"name": name, "arguments": json.RawMessage(args)}
	if os.Getenv("FAKE_NO_TOOL_ID") != "1" {
		params["_meta"] = map[string]any{"claudecode/toolUseId": id}
	}
	relistedMu.Lock()
	relisted = nil
	relistedMu.Unlock()
	res := rpc(url, 3, "tools/call", params)
	r, _ := res["result"].(map[string]any)
	content, _ := r["content"].([]any)
	var sb strings.Builder
	for _, c := range content {
		if m, ok := c.(map[string]any); ok {
			sb.WriteString(fmt.Sprint(m["text"]))
		}
	}
	relistedMu.Lock()
	if relisted != nil {
		fmt.Fprintf(&sb, " (tools listed again: %s)", strings.Join(relisted, ","))
	}
	relistedMu.Unlock()
	return sb.String()
}
