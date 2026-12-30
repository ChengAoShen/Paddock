package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// fakeEnv marks the test binary, re-executed, as a fake claude.
const fakeEnv = "PADDOCK_FAKE_CLAUDE"

// fake is a stand-in for `claude -p` in stream-json mode. Each prompt's
// first word picks a script:
//
//	hello  thinking and text as deltas, then the consolidated messages
//	work   Bash (streamed, asks permission), TodoWrite, Edit (asks
//	       permission), reporting each permission reply as text
//	run    Bash (streamed) that needs no permission
//	guarded  Bash `rm -rf build` that asks nothing (as in bypass), after
//	       the PreToolUse hooks of its --settings file: run unless one
//	       denies it; says "hook: <decision> <reason>"
//	retry  a retried request, a rate limit warning and a compaction
//	wait   ask permission for a tool and block until interrupted
//	mode   report the permission mode
//	image  report the images received
//	args   report argv, $HOME and $PADDOCK_TEST_VAR
//	steer  wait for a message written while it works and say its line
//	late   end the turn with the message still queued, then answer it
//	       in a turn of its own (as Claude Code does)
//	halt   as late, but the first turn ends by an interrupt
//	max    end with stop_reason max_tokens
//	other  refuse: the conversation began on another sign-in (an error
//	       result); other2 the same as a message and a plain result
//	crash  write to stderr and exit 3
//	bg     a Bash command run in the background (the level first, then
//	       its task_started, as Claude Code sends them); get_task_output
//	       answers its output, and stop_task stops it, the request said
//	       back as the error of its task_updated
type fake struct {
	wmu       sync.Mutex
	mu        sync.Mutex
	replies   map[string]chan map[string]any
	interrupt chan struct{}
	steers    chan string // the lines of user messages that carry a priority
	mode      string
	effort    string // the effortLevel apply_flag_settings last set
	sid       string
	cwd       string
	inited    bool
	n         int
	stopTasks any // initialize's perTaskStopAffordance
	// replay: --replay-user-messages; states: session_state_changed lines
	// asked for (sessionStateEnv)
	replay, states bool
	bgs            chan string // background_tasks requests' tool_use_id
}

func fakeMain() {
	f := &fake{replies: map[string]chan map[string]any{}, interrupt: make(chan struct{}, 1), steers: make(chan string, 8), mode: "default",
		bgs: make(chan string, 8)}
	f.cwd, _ = os.Getwd()
	f.replay = slices.Contains(os.Args, "--replay-user-messages")
	f.states = os.Getenv(sessionStateEnv) == "1"
	for i, a := range os.Args {
		if (a == "--session-id" || a == "--resume") && i+1 < len(os.Args) {
			f.sid = os.Args[i+1]
		}
		if a == "--permission-mode" && i+1 < len(os.Args) {
			f.mode = os.Args[i+1]
		}
	}
	users := make(chan map[string]any, 8)
	go func() {
		br := bufio.NewReaderSize(os.Stdin, 1<<20)
		for {
			b, err := br.ReadBytes('\n')
			var m map[string]any
			if json.Unmarshal(b, &m) == nil {
				if _, steer := m["priority"]; steer && m["type"] == "user" {
					f.steers <- strings.TrimSpace(string(b))
				} else {
					f.input(m, users)
				}
			}
			if err != nil {
				close(users)
				return
			}
		}
	}()
	for u := range users {
		f.turn(u)
	}
}

func (f *fake) out(v any) {
	b, _ := json.Marshal(v)
	f.wmu.Lock()
	defer f.wmu.Unlock()
	os.Stdout.Write(append(b, '\n'))
}

func (f *fake) input(m map[string]any, users chan map[string]any) {
	switch m["type"] {
	case "user":
		users <- m
	case "control_request":
		id, _ := m["request_id"].(string)
		req, _ := m["request"].(map[string]any)
		ok := func(resp any) {
			f.out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": resp}})
		}
		switch req["subtype"] {
		case "initialize":
			f.mu.Lock()
			f.stopTasks = req["perTaskStopAffordance"]
			f.mu.Unlock()
			ok(map[string]any{"commands": []any{map[string]any{"name": "compact", "description": "Compact the conversation", "argumentHint": "[focus]"}},
				"models": []any{
					map[string]any{"value": "default", "resolvedModel": "claude-opus-5-5", "displayName": "Default (recommended)", "supportsEffort": true, "supportedEffortLevels": []any{"low", "medium", "high", "xhigh", "max"}},
					map[string]any{"value": "sonnet", "resolvedModel": "claude-sonnet-5-5", "displayName": "Sonnet 5.5", "supportsEffort": true, "supportedEffortLevels": []any{"low", "medium", "high"}},
					map[string]any{"value": "claude-haiku-4-5-20251001", "resolvedModel": "claude-haiku-4-5-20251001", "displayName": "Haiku 4.5"},
				}})
		case "interrupt":
			ok(map[string]any{})
			select {
			case f.interrupt <- struct{}{}:
			default:
			}
		case "set_permission_mode":
			f.mu.Lock()
			f.mode, _ = req["mode"].(string)
			f.mu.Unlock()
			ok(map[string]any{"mode": req["mode"]})
		case "set_model":
			ok(map[string]any{})
		case "background_tasks":
			id, _ := req["tool_use_id"].(string)
			f.bgs <- id
			ok(map[string]any{})
		case "get_task_output":
			ok(map[string]any{"output": "tick 1\ntick 2\n", "total_bytes": 14, "truncated": false})
		case "stop_task":
			raw, _ := json.Marshal(req)
			ok(map[string]any{})
			sys := func(subtype string, m map[string]any) {
				m["type"], m["subtype"], m["session_id"] = "system", subtype, f.sid
				f.out(m)
			}
			sys("task_updated", map[string]any{"task_id": req["task_id"], "patch": map[string]any{"status": "killed", "end_time": 1, "error": string(raw)}})
			sys("task_notification", map[string]any{"task_id": req["task_id"], "tool_use_id": "tu1", "status": "stopped", "summary": "Stopped", "output_file": "/tmp/x"})
			sys("background_tasks_changed", map[string]any{"tasks": []any{}})
		case "apply_flag_settings":
			settings, _ := req["settings"].(map[string]any)
			f.mu.Lock()
			f.effort = fmt.Sprint(settings["effortLevel"])
			f.mu.Unlock()
			ok(map[string]any{})
		default:
			f.out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": id, "error": "unsupported"}})
		}
	case "control_response":
		resp, _ := m["response"].(map[string]any)
		id, _ := resp["request_id"].(string)
		f.mu.Lock()
		ch := f.replies[id]
		f.mu.Unlock()
		if ch != nil {
			r, _ := resp["response"].(map[string]any)
			ch <- r
		}
	}
}

// controlReq sends a control_request and returns the reply channel.
func (f *fake) controlReq(req map[string]any) chan map[string]any {
	f.mu.Lock()
	f.n++
	id := fmt.Sprintf("req-%d", f.n)
	ch := make(chan map[string]any, 1)
	f.replies[id] = ch
	f.mu.Unlock()
	f.out(map[string]any{"type": "control_request", "request_id": id, "request": req})
	return ch
}

// ask sends can_use_tool and returns the reply channel.
func (f *fake) ask(tool, toolUseID string, input map[string]any, suggestions []any) chan map[string]any {
	f.mu.Lock()
	f.n++
	id := fmt.Sprintf("perm-%d", f.n)
	ch := make(chan map[string]any, 1)
	f.replies[id] = ch
	f.mu.Unlock()
	req := map[string]any{"subtype": "can_use_tool", "tool_name": tool, "input": input, "tool_use_id": toolUseID}
	if suggestions != nil {
		req["permission_suggestions"] = suggestions
	}
	f.out(map[string]any{"type": "control_request", "request_id": id, "request": req})
	return ch
}

func (f *fake) stream(ev map[string]any) {
	f.out(map[string]any{"type": "stream_event", "event": ev, "parent_tool_use_id": nil, "session_id": f.sid})
}

func (f *fake) assistant(id string, blocks ...any) { f.assistantIn(nil, id, blocks...) }

// assistantIn is an assistant message of the sub-agent run by the tool call
// parent (nil: the main conversation).
func (f *fake) assistantIn(parent any, id string, blocks ...any) {
	f.out(map[string]any{"type": "assistant", "parent_tool_use_id": parent, "session_id": f.sid, "message": map[string]any{
		"id": id, "role": "assistant", "model": "claude-fake-1", "content": blocks,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_input_tokens": 100, "cache_creation_input_tokens": 0},
	}})
}

func (f *fake) toolResult(id, text string, isErr bool) {
	f.out(map[string]any{"type": "user", "parent_tool_use_id": nil, "session_id": f.sid, "message": map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": text, "is_error": isErr}},
	}})
}

func (f *fake) say(id, text string) {
	f.assistant(id, map[string]any{"type": "text", "text": text})
}

func (f *fake) result(subtype, stop string) { f.resultQueued(subtype, stop, 0) }

// replayed sends a user line read from stdin back, as Claude Code does
// with --replay-user-messages once it takes the message into a turn.
func (f *fake) replayed(line string) {
	if !f.replay {
		return
	}
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil {
		return
	}
	m["isReplay"] = true
	m["session_id"] = f.sid
	f.out(m)
}

// idle is Claude Code's session_state_changed idle, when asked for.
func (f *fake) idle() {
	if f.states {
		f.out(map[string]any{"type": "system", "subtype": "session_state_changed", "state": "idle", "session_id": f.sid})
	}
}

// resultQueued is a result with queued user messages still to answer.
// Claude Code goes idle after it, unless it holds messages to answer.
func (f *fake) resultQueued(subtype, stop string, queued int) {
	defer func() {
		if queued == 0 {
			f.idle()
		}
	}()
	f.out(map[string]any{"type": "result", "subtype": subtype, "is_error": subtype != "success", "stop_reason": stop,
		"result": "", "total_cost_usd": 0.25, "session_id": f.sid, "num_turns": 1, "queued_turn_count": queued,
		"usage":      map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_input_tokens": 100, "cache_creation_input_tokens": 20},
		"modelUsage": map[string]any{"claude-fake-1": map[string]any{"contextWindow": 100000}}})
}

func describeReply(r map[string]any) string {
	s, _ := r["behavior"].(string)
	if ups, ok := r["updatedPermissions"].([]any); ok {
		s += fmt.Sprintf(" perms=%d", len(ups))
	}
	if _, ok := r["updatedInput"]; ok {
		s += " input"
	}
	if r["interrupt"] == true {
		s += " interrupt"
	}
	return s
}

func (f *fake) turn(u map[string]any) {
	if b, err := json.Marshal(u); err == nil {
		f.replayed(string(b))
	}
	msg, _ := u["message"].(map[string]any)
	content, _ := msg["content"].([]any)
	var text string
	var images []string
	for _, c := range content {
		b, _ := c.(map[string]any)
		switch b["type"] {
		case "text":
			t, _ := b["text"].(string)
			text += t
		case "image":
			src, _ := b["source"].(map[string]any)
			mt, _ := src["media_type"].(string)
			images = append(images, mt)
		}
	}
	if !f.inited {
		f.inited = true
		init := map[string]any{"type": "system", "subtype": "init", "session_id": f.sid, "model": "claude-fake-1",
			"permissionMode": f.mode, "cwd": f.cwd, "tools": []any{"Bash", "Edit"}}
		if strings.HasPrefix(text, "commands") {
			init["slash_commands"] = []any{"compact", "/review", "compact", "init"}
			init["skills"] = []any{"pdf", "review"}
		}
		f.out(init)
	}
	word, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	switch word {
	case "commands":
		f.result("success", "end_turn")
	case "hello":
		f.stream(map[string]any{"type": "message_start", "message": map[string]any{"id": "m1"}})
		f.stream(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "thinking", "thinking": ""}})
		f.stream(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": "Hmm."}})
		f.stream(map[string]any{"type": "content_block_stop", "index": 0})
		f.assistant("m1", map[string]any{"type": "thinking", "thinking": "Hmm."})
		f.stream(map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "text", "text": ""}})
		f.stream(map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": "Hello "}})
		f.stream(map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": "world"}})
		f.stream(map[string]any{"type": "content_block_stop", "index": 1})
		f.assistant("m1", map[string]any{"type": "text", "text": "Hello world"})
		f.stream(map[string]any{"type": "message_stop"})
		f.result("success", "end_turn")
	case "work":
		bash := map[string]any{"command": "echo hi", "description": "Say hi"}
		f.stream(map[string]any{"type": "message_start", "message": map[string]any{"id": "m1"}})
		f.stream(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": map[string]any{}}})
		f.stream(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": `{"command":"echo hi"`}})
		f.stream(map[string]any{"type": "content_block_stop", "index": 0})
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": bash})
		r := <-f.ask("Bash", "tu1", bash, []any{map[string]any{"type": "addRules", "behavior": "allow", "destination": "localSettings",
			"rules": []any{map[string]any{"toolName": "Bash", "ruleContent": "echo:*"}}}})
		f.say("m2", "bash: "+describeReply(r))
		f.toolResult("tu1", "hi", r["behavior"] != "allow")

		todos := map[string]any{"todos": []any{
			map[string]any{"content": "Write tests", "status": "in_progress", "activeForm": "Writing tests"},
			map[string]any{"content": "Ship", "status": "pending", "activeForm": "Shipping"},
		}}
		f.assistant("m3", map[string]any{"type": "tool_use", "id": "tu2", "name": "TodoWrite", "input": todos})
		f.toolResult("tu2", "Todos have been modified successfully", false)

		edit := map[string]any{"file_path": filepath.Join(f.cwd, "a.txt"), "old_string": "a", "new_string": "b"}
		f.assistant("m4", map[string]any{"type": "tool_use", "id": "tu3", "name": "Edit", "input": edit})
		r = <-f.ask("Edit", "tu3", edit, nil)
		f.say("m5", "edit: "+describeReply(r))
		f.toolResult("tu3", "The file a.txt has been updated.", false)

		f.stream(map[string]any{"type": "message_start", "message": map[string]any{"id": "m6"}})
		f.stream(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "Done."}})
		f.assistant("m6", map[string]any{"type": "text", "text": "Done."})
		f.result("success", "end_turn")
	case "guarded":
		in := map[string]any{"command": "rm -rf build"}
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": in})
		dec, why := f.preToolUse("Bash", "tu1", in)
		if dec == "deny" {
			f.toolResult("tu1", why, true)
		} else {
			f.toolResult("tu1", "removed", false)
		}
		f.say("m2", "hook: "+dec+" "+why)
		f.result("success", "end_turn")
	case "run":
		in := map[string]any{"command": "pwd"}
		f.stream(map[string]any{"type": "message_start", "message": map[string]any{"id": "m1"}})
		f.stream(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": map[string]any{}}})
		f.stream(map[string]any{"type": "content_block_stop", "index": 0})
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": in})
		f.toolResult("tu1", f.cwd, false)
		f.say("m2", "Done.")
		f.result("success", "end_turn")
	case "sub":
		// A Task call whose sub-agent thinks, reads a file and says what it found.
		in := map[string]any{"description": "Map sign-in", "subagent_type": "Explore", "prompt": "map it"}
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "Task", "input": in})
		f.assistantIn("tu1", "s1", map[string]any{"type": "thinking", "thinking": "Where is the handler?"},
			map[string]any{"type": "tool_use", "id": "tu2", "name": "Read", "input": map[string]any{"file_path": filepath.Join(f.cwd, "h.go")}})
		f.out(map[string]any{"type": "user", "parent_tool_use_id": "tu1", "session_id": f.sid, "message": map[string]any{
			"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu2", "content": "package h"}}}})
		f.assistantIn("tu1", "s2", map[string]any{"type": "text", "text": "The handler is h.go."})
		f.toolResult("tu1", "Found it: h.go", false)
		f.say("m2", "Done.")
		f.result("success", "end_turn")
	case "retry":
		sys := func(subtype string, m map[string]any) {
			m["type"], m["subtype"], m["session_id"] = "system", subtype, f.sid
			f.out(m)
		}
		sys("api_retry", map[string]any{"attempt": 1, "max_retries": 10, "retry_delay_ms": 1500, "error_status": 529, "error": "overloaded"})
		limit := map[string]any{"status": "allowed_warning", "resetsAt": 1900000000, "rateLimitType": "five_hour", "utilization": 0.91}
		f.out(map[string]any{"type": "rate_limit_event", "rate_limit_info": limit, "session_id": f.sid})
		f.out(map[string]any{"type": "rate_limit_event", "rate_limit_info": limit, "session_id": f.sid})
		sys("status", map[string]any{"status": "compacting"})
		sys("compact_boundary", map[string]any{"compact_metadata": map[string]any{"trigger": "auto", "pre_tokens": 167000}})
		sys("status", map[string]any{"status": nil})
		f.say("m1", "Done.")
		f.result("success", "end_turn")
	case "/compact":
		f.out(map[string]any{"type": "system", "subtype": "compact_boundary", "session_id": f.sid, "compact_metadata": map[string]any{"trigger": "manual", "pre_tokens": 59000}})
		f.result("success", "")
	case "wait":
		f.say("m1", "Working")
		in := map[string]any{"command": "sleep 100"}
		f.assistant("m2", map[string]any{"type": "tool_use", "id": "tu9", "name": "Bash", "input": in})
		reply := f.ask("Bash", "tu9", in, nil)
		<-f.interrupt
		select {
		case r := <-reply:
			f.say("m3", "reply: "+describeReply(r))
		case <-time.After(5 * time.Second):
		}
		f.result("error_during_execution", "")
	case "steer":
		f.say("m1", "Working")
		line := <-f.steers
		f.replayed(line)
		f.say("m2", "steered: "+line)
		f.result("success", "end_turn")
	case "fg":
		// A Bash command and a sub-agent run in the foreground, and a
		// sub-agent's own command; a steer moves the first two to the
		// background (background_tasks) before it is written.
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": map[string]any{"command": "sleep 100"}},
			map[string]any{"type": "tool_use", "id": "tu2", "name": "Agent", "input": map[string]any{"description": "Look", "prompt": "look"}},
			map[string]any{"type": "tool_use", "id": "tu3", "name": "Bash", "input": map[string]any{"command": "npm run dev", "run_in_background": true}})
		f.assistantIn("tu2", "s1", map[string]any{"type": "tool_use", "id": "tu4", "name": "Bash", "input": map[string]any{"command": "ls"}})
		f.say("m2", "Working")
		line := <-f.steers
		var moved []string
	drain:
		for {
			select {
			case id := <-f.bgs:
				moved = append(moved, id)
			default:
				break drain
			}
		}
		slices.Sort(moved)
		var m struct {
			Priority string `json:"priority"`
		}
		_ = json.Unmarshal([]byte(line), &m)
		f.replayed(line)
		f.say("m3", fmt.Sprintf(" moved=%s priority=%s", strings.Join(moved, ","), m.Priority))
		f.result("success", "end_turn")
	case "noresult":
		// The turn ends with Claude Code going idle, and no result.
		f.say("m1", "Working")
		if !f.states {
			f.say("m2", " (no session states asked for)")
			f.result("success", "end_turn")
			break
		}
		f.idle()
	case "plan":
		// ExitPlanMode; the reply's setMode is the mode it goes on in.
		in := map[string]any{"plan": "1. do it"}
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "ExitPlanMode", "input": in})
		r := <-f.ask("ExitPlanMode", "tu1", in, nil)
		ups, _ := r["updatedPermissions"].([]any)
		for _, u := range ups {
			if m, _ := u.(map[string]any); m["type"] == "setMode" {
				f.mu.Lock()
				f.mode, _ = m["mode"].(string)
				f.mu.Unlock()
			}
		}
		f.mu.Lock()
		mode := f.mode
		f.mu.Unlock()
		f.toolResult("tu1", "approved", false)
		f.say("m2", "mode="+mode)
		f.result("success", "end_turn")
	case "unread":
		// A result that counts nothing queued, while the steered message
		// waits; its replay, then its answer, come after.
		f.say("m1", "Working")
		line := <-f.steers
		f.out(map[string]any{"type": "result", "subtype": "success", "is_error": false, "stop_reason": "end_turn",
			"result": "", "session_id": f.sid, "num_turns": 1, "queued_turn_count": 0})
		time.Sleep(100 * time.Millisecond)
		f.replayed(line)
		f.say("m2", "then: "+line)
		f.result("success", "end_turn")
	case "late", "halt":
		f.say("m1", "Working")
		line := <-f.steers
		if word == "halt" {
			<-f.interrupt
			f.resultQueued("error_during_execution", "", 1)
		} else {
			f.resultQueued("success", "end_turn", 1)
		}
		time.Sleep(100 * time.Millisecond)
		f.replayed(line)
		f.say("m2", "then: "+line)
		f.result("success", "end_turn")
	case "mode":
		f.mu.Lock()
		m := f.mode
		f.mu.Unlock()
		f.say("m1", "mode="+m)
		f.result("success", "end_turn")
	case "image":
		f.say("m1", fmt.Sprintf("image: %s %d", strings.Join(images, ","), len(images)))
		f.result("success", "end_turn")
	case "late-idle": // idle a while after the result
		f.say("m1", "first")
		states := f.states
		f.states = false
		f.result("success", "end_turn")
		time.Sleep(200 * time.Millisecond)
		f.states = states
		f.idle()
	case "elicit-url", "elicit-choice", "elicit-form", "dialog":
		// an MCP server asks for input; the fake says what it was answered
		req := map[string]any{"subtype": "elicitation", "mcp_server_name": "docs", "message": "Pick a region"}
		switch text {
		case "elicit-url":
			req["mode"], req["url"], req["message"] = "url", "https://example.com/auth", "Sign in to docs"
		case "elicit-choice":
			req["requested_schema"] = map[string]any{"type": "object", "properties": map[string]any{"region": map[string]any{"type": "string", "enum": []any{"eu", "us"}}}}
		case "elicit-form":
			req["requested_schema"] = map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "age": map[string]any{"type": "number"}}}
		case "dialog":
			req = map[string]any{"subtype": "request_user_dialog", "dialog_kind": "x"}
		}
		r := <-f.controlReq(req)
		b, _ := json.Marshal(r)
		f.say("m1", "answered "+string(b))
		f.result("success", "end_turn")
	case "args":
		f.mu.Lock()
		effort := f.effort
		f.mu.Unlock()
		mcp := ""
		for i, a := range os.Args[:len(os.Args)-1] {
			if a == "--mcp-config" {
				b, _ := os.ReadFile(os.Args[i+1])
				fi, _ := os.Stat(os.Args[i+1])
				if fi != nil {
					mcp = fmt.Sprintf(" mcp=%s mode=%o", b, fi.Mode().Perm())
				}
			}
		}
		f.say("m1", fmt.Sprintf("args=%s home=%s var=%s effort=%s%s", strings.Join(os.Args[1:], " "), os.Getenv("HOME"), os.Getenv("PADDOCK_TEST_VAR"), effort, mcp))
		f.result("success", "end_turn")
	case "max":
		f.say("m1", "truncated")
		f.result("success", "max_tokens")
	case "other", "other2":
		// The conversation began on another sign-in: Claude Code sends
		// nothing. How its print mode tells it is not documented (a real
		// account is needed to see it), so both shapes it might take: an
		// error result, or its words as a message and a plain result.
		msg := "Nothing was sent: this session can't continue on your current sign-in. To continue it here, sign in again with the account or API key it began with."
		if word == "other2" {
			f.say("m1", msg)
		}
		f.out(map[string]any{"type": "result", "subtype": "success", "is_error": word == "other", "result": msg,
			"session_id": f.sid, "num_turns": 0, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0}})
	case "bg":
		sys := func(subtype string, m map[string]any) {
			m["type"], m["subtype"], m["session_id"] = "system", subtype, f.sid
			f.out(m)
		}
		in := map[string]any{"command": "npm run dev", "description": "Start the dev server", "run_in_background": true}
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": in})
		sys("background_tasks_changed", map[string]any{"tasks": []any{map[string]any{"task_id": "t1", "task_type": "local_bash", "description": "Start the dev server"},
			map[string]any{"task_id": "t0", "task_type": "local_bash", "description": "watcher", "ambient": true}}})
		sys("task_started", map[string]any{"task_id": "t1", "tool_use_id": "tu1", "description": "Start the dev server", "task_type": "local_bash", "is_backgrounded": true})
		f.toolResult("tu1", "Command running in background with ID: t1.", false)
		f.mu.Lock()
		stop := f.stopTasks
		f.mu.Unlock()
		f.say("m2", fmt.Sprintf("started stop=%v", stop))
		f.result("success", "end_turn")
	case "bgagent":
		f.assistant("m1", map[string]any{"type": "tool_use", "id": "agent-tool", "name": "Agent", "input": map[string]any{"run_in_background": true, "description": "Explore"}})
		f.toolResult("agent-tool", "Async agent launched successfully. agentId: agent-task", false)
		f.out(map[string]any{"type": "system", "subtype": "task_notification", "session_id": f.sid, "task_id": "agent-task", "status": "completed", "summary": "Explored"})
		f.result("success", "end_turn")
	case "limit", "limit2", "auth":
		// The sign-in's own allowance used up (rate_limit), or the sign-in
		// gone (authentication_failed), as Claude Code 2.1 tells it: its
		// own words as an assistant line carrying the error's kind, then a
		// result marked an error ("limit2": a result not marked one).
		kind, msg := "rate_limit", "You've hit your session limit · resets 3pm"
		if word == "auth" {
			kind, msg = "authentication_failed", "Not logged in · Please run /login"
		}
		f.out(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "rejected", "resetsAt": 1900000000, "rateLimitType": "five_hour"}, "session_id": f.sid})
		f.out(map[string]any{"type": "assistant", "parent_tool_use_id": nil, "session_id": f.sid, "error": kind,
			"message": map[string]any{"id": "m1", "role": "assistant", "model": "<synthetic>", "content": []any{map[string]any{"type": "text", "text": msg}}}})
		f.out(map[string]any{"type": "result", "subtype": "success", "is_error": word != "limit2", "result": msg,
			"session_id": f.sid, "num_turns": 1, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0}})
	case "crash":
		fmt.Fprintln(os.Stderr, "fatal: boom")
		os.Exit(3)
	default:
		f.say("m1", "echo: "+text)
		f.result("success", "end_turn")
	}
}

// preToolUse calls the PreToolUse hooks of the --settings file as Claude
// Code does (HTTP, the header's $VAR from the environment) and returns the
// decision ("" when none) and its reason.
func (f *fake) preToolUse(tool, id string, input any) (string, string) {
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type    string            `json:"type"`
				URL     string            `json:"url"`
				Headers map[string]string `json:"headers"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	for i, a := range os.Args {
		if a == "--settings" && i+1 < len(os.Args) {
			b, _ := os.ReadFile(os.Args[i+1])
			_ = json.Unmarshal(b, &settings)
		}
	}
	body, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": tool, "tool_input": input, "tool_use_id": id, "session_id": f.sid})
	for _, m := range settings.Hooks["PreToolUse"] {
		for _, h := range m.Hooks {
			if h.Type != "http" {
				continue
			}
			req, _ := http.NewRequest(http.MethodPost, h.URL, bytes.NewReader(body))
			for k, v := range h.Headers {
				req.Header.Set(k, os.ExpandEnv(v))
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				continue
			}
			var out struct {
				Specific struct {
					Decision string `json:"permissionDecision"`
					Reason   string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&out)
			resp.Body.Close()
			if out.Specific.Decision != "" {
				return out.Specific.Decision, out.Specific.Reason
			}
		}
	}
	return "", ""
}
