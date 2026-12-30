package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
)

// fakeEnv makes the test binary run as a fake `codex app-server`.
const fakeEnv = "PADDOCK_FAKE_CODEX_APP_SERVER"

// fakeCodex speaks the app-server v2 protocol. What a turn does is picked
// by the prompt's first word:
//
//	work   reasoning, a streamed message, a command that asks approval, a
//	       file change that asks approval, a plan, token usage, then a
//	       message naming both decisions
//	wait   say "waiting" and block until turn/interrupt; a turn/steer
//	       meanwhile is said back as its params
//	args   say the command line and the policies thread/start and
//	       turn/start carried
//	sent   say the model, config and instructions thread/start carried and
//	       the model and effort of this turn/start
//	fail   fail the turn with "boom"
//	crash  write to stderr and exit
//	bg     leave a command running (its process p1) and end the turn;
//	       thread/backgroundTerminals/list lists it and one more,
//	       terminate ends it (failed, as Codex reports a killed one)
//	calls  say the requests of the commands so far (review/start,
//	       thread/goal/*, backgroundTerminals, skills, a skill's turn
//	       input), each as method and params, one a line
//
// review/start runs a review turn (entered and exited review mode, then
// the review as a message); thread/goal/set with status active starts a
// turn of its own, as Codex does.
type fakeCodex struct {
	conn *acp.Conn

	mu         sync.Mutex
	thread     string
	cwd        string
	start      map[string]any // thread/start or thread/resume params
	n          int
	turns      int // "work" turns, for the thread's token total
	interrupts map[string]chan struct{}
	caps       any      // initialize's capabilities
	calls      []string // the command requests, as "method params"
}

// review is the rendered review the fake's review turn ends with.
const review = "One issue.\n\nReview comment:\n\n- [P1] Guard the divisor — /w/main.go:5-7\n  `div` divides by zero\n  when b is 0."

func fakeMain() {
	f := &fakeCodex{interrupts: map[string]chan struct{}{}}
	ready := make(chan struct{}) // a request may come before f.conn is set
	f.conn = acp.NewConn(os.Stdin, os.Stdout, acp.Handlers{Request: func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		<-ready
		return f.request(ctx, method, params)
	}})
	close(ready)
	<-f.conn.Done()
}

func (f *fakeCodex) request(ctx context.Context, method string, params json.RawMessage) (any, error) {
	var p map[string]any
	_ = json.Unmarshal(params, &p)
	switch method {
	case "initialize":
		if ci, _ := p["clientInfo"].(map[string]any); ci["name"] != "paddock" {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "clientInfo.name missing"}
		}
		f.mu.Lock()
		f.caps = p["capabilities"]
		f.mu.Unlock()
		return map[string]any{"codexHome": os.Getenv("HOME") + "/.codex", "platformFamily": "unix", "platformOs": "macos", "userAgent": "fake/0"}, nil
	case "thread/start", "thread/resume":
		f.mu.Lock()
		f.start, f.cwd = p, fmt.Sprint(p["cwd"])
		f.thread = "thr-new"
		if id, ok := p["threadId"].(string); ok {
			f.thread = id
		}
		th := map[string]any{"id": f.thread, "turns": []any{}}
		f.mu.Unlock()
		if method == "thread/resume" {
			th["turns"] = []any{map[string]any{"id": "turn-0", "status": "completed", "items": []any{
				map[string]any{"type": "userMessage", "id": "u0", "content": []any{map[string]any{"type": "text", "text": "earlier"}}},
				map[string]any{"type": "reasoning", "id": "r0", "summary": []any{"pondered"}},
				map[string]any{"type": "agentMessage", "id": "a0", "text": "earlier answer"},
				map[string]any{"type": "commandExecution", "id": "old-cmd", "command": "echo hi", "cwd": "/w", "commandActions": []any{},
					"status": "completed", "aggregatedOutput": "hi\n", "exitCode": 0},
			}}}
		}
		model := "fake"
		if m, ok := p["model"].(string); ok {
			model = m
		}
		return map[string]any{"thread": th, "model": model, "reasoningEffort": "medium", "modelProvider": "openai", "cwd": p["cwd"],
			"approvalPolicy": p["approvalPolicy"], "approvalsReviewer": "user", "sandbox": map[string]any{"type": "readOnly"}}, nil
	case "review/start", "thread/goal/set", "thread/goal/clear", "thread/backgroundTerminals/terminate", "thread/backgroundTerminals/list", "skills/list":
		f.mu.Lock()
		f.calls = append(f.calls, method+" "+string(params))
		f.mu.Unlock()
		return f.command(method, p)
	case "turn/start":
		if in, _ := p["input"].([]any); len(in) > 0 {
			if first, _ := in[0].(map[string]any); first["type"] == "skill" {
				f.mu.Lock()
				f.calls = append(f.calls, "turn/start input "+string(must(json.Marshal(in))))
				f.mu.Unlock()
			}
		}
		f.mu.Lock()
		f.n++
		id := fmt.Sprintf("turn-%d", f.n)
		stop := make(chan struct{})
		f.interrupts[id] = stop
		f.mu.Unlock()
		go f.run(id, p, stop)
		return map[string]any{"turn": map[string]any{"id": id, "status": "inProgress", "items": []any{}}}, nil
	case "turn/steer":
		f.mu.Lock()
		_, active := f.interrupts[fmt.Sprint(p["expectedTurnId"])]
		f.mu.Unlock()
		if !active {
			return nil, &acp.RPCError{Code: acp.CodeInvalidRequest, Message: "no active turn to steer"}
		}
		f.say(fmt.Sprint(p["expectedTurnId"]), "s1", " steer="+string(params))
		return map[string]any{"turnId": p["expectedTurnId"]}, nil
	case "model/list":
		if os.Getenv("PADDOCK_FAKE_CODEX_NO_MODELS") == "1" {
			return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: method}
		}
		efforts := func(ids ...string) []any {
			var out []any
			for _, id := range ids {
				out = append(out, map[string]any{"reasoningEffort": id, "description": id})
			}
			return out
		}
		return map[string]any{"data": []any{
			map[string]any{"id": "fake", "model": "fake", "displayName": "Fake", "description": "", "hidden": false, "isDefault": true,
				"defaultReasoningEffort": "medium", "supportedReasoningEfforts": efforts("low", "medium", "high"),
				"serviceTiers": []any{map[string]any{"id": "priority", "name": "Fast", "description": "1.5x speed"}}},
			map[string]any{"id": "fake-mini", "model": "fake-mini", "displayName": "Fake Mini", "description": "", "hidden": false, "isDefault": false,
				"defaultReasoningEffort": "low", "supportedReasoningEfforts": efforts("low")},
			map[string]any{"id": "secret", "model": "secret", "displayName": "Secret", "description": "", "hidden": true, "isDefault": false,
				"defaultReasoningEffort": "low", "supportedReasoningEfforts": efforts("low")},
		}}, nil
	case "thread/compact/start":
		f.mu.Lock()
		f.n++
		id := fmt.Sprintf("turn-%d", f.n)
		f.mu.Unlock()
		go func() {
			f.notify("turn/started", map[string]any{"turn": map[string]any{"id": id, "status": "inProgress", "items": []any{}}})
			f.notify("item/completed", map[string]any{"turnId": id, "item": map[string]any{"type": "contextCompaction", "id": "cc1"}})
			f.done(id, "completed", "")
		}()
		return map[string]any{}, nil
	case "turn/interrupt":
		f.mu.Lock()
		if c := f.interrupts[fmt.Sprint(p["turnId"])]; c != nil {
			close(c)
			delete(f.interrupts, fmt.Sprint(p["turnId"]))
		}
		f.mu.Unlock()
		return map[string]any{}, nil
	}
	return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: method}
}

func must(b []byte, _ error) []byte { return b }

// command answers the requests of Codex's commands (see fakeCodex).
func (f *fakeCodex) command(method string, p map[string]any) (any, error) {
	newTurn := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.n++
		return fmt.Sprintf("turn-%d", f.n)
	}
	switch method {
	case "skills/list":
		return map[string]any{"data": []any{map[string]any{"cwd": p["cwds"], "errors": []any{}, "skills": []any{
			map[string]any{"name": "pdf", "description": "Read and write PDFs", "path": "/skills/pdf/SKILL.md", "enabled": true, "scope": "user"},
			map[string]any{"name": "review", "description": "A skill named like a command", "path": "/skills/review/SKILL.md", "enabled": true, "scope": "user"},
			map[string]any{"name": "off", "description": "disabled", "path": "/skills/off/SKILL.md", "enabled": false, "scope": "user"},
		}}}}, nil
	case "review/start":
		id := newTurn()
		go func() {
			f.notify("turn/started", map[string]any{"turn": map[string]any{"id": id, "status": "inProgress", "items": []any{}}})
			f.notify("item/started", map[string]any{"turnId": id, "item": map[string]any{"type": "enteredReviewMode", "id": "rv1", "review": "current changes"}})
			f.notify("item/completed", map[string]any{"turnId": id, "item": map[string]any{"type": "enteredReviewMode", "id": "rv1", "review": "current changes"}})
			f.notify("item/started", map[string]any{"turnId": id, "item": map[string]any{"type": "exitedReviewMode", "id": "rv2", "review": review}})
			f.notify("item/completed", map[string]any{"turnId": id, "item": map[string]any{"type": "exitedReviewMode", "id": "rv2", "review": review}})
			f.notify("item/completed", map[string]any{"turnId": id, "item": map[string]any{"type": "agentMessage", "id": "rm", "text": review}})
			f.done(id, "completed", "")
		}()
		f.mu.Lock()
		thread := f.thread
		f.mu.Unlock()
		return map[string]any{"turn": map[string]any{"id": id, "status": "inProgress", "items": []any{}}, "reviewThreadId": thread}, nil
	case "thread/goal/set":
		goal := map[string]any{"objective": "ship it", "status": "active", "tokenBudget": nil, "tokensUsed": 0, "timeUsedSeconds": 0, "createdAt": 1, "updatedAt": 1}
		if o, ok := p["objective"].(string); ok {
			goal["objective"] = o
		}
		if st, ok := p["status"].(string); ok {
			goal["status"] = st
		}
		go func() {
			f.notify("thread/goal/updated", map[string]any{"turnId": nil, "goal": goal})
			if goal["status"] == "active" {
				id := newTurn()
				f.notify("turn/started", map[string]any{"turn": map[string]any{"id": id, "status": "inProgress", "items": []any{}}})
				f.say(id, "g1", "pursuing "+fmt.Sprint(goal["objective"]))
				f.done(id, "completed", "")
			}
		}()
		return map[string]any{"goal": goal}, nil
	case "thread/goal/clear":
		go f.notify("thread/goal/cleared", map[string]any{})
		return map[string]any{"cleared": true}, nil
	case "thread/backgroundTerminals/list":
		return map[string]any{"nextCursor": nil, "data": []any{
			map[string]any{"itemId": "bg1", "processId": "p1", "command": "npm run dev", "cwd": "/w", "osPid": nil, "cpuPercent": nil, "rssKb": nil},
			map[string]any{"itemId": "bg0", "processId": "p0", "command": "tail -f log", "cwd": "/w", "osPid": nil, "cpuPercent": nil, "rssKb": nil},
		}}, nil
	case "thread/backgroundTerminals/terminate":
		go f.notify("item/completed", map[string]any{"turnId": "turn-bg", "item": map[string]any{"type": "commandExecution", "id": "bg1",
			"command": "/bin/zsh -lc 'npm run dev'", "processId": "p1", "source": "unifiedExecStartup", "status": "failed",
			"aggregatedOutput": "ready\nkilled\n", "exitCode": nil}})
		return map[string]any{"terminated": true}, nil
	}
	return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: method}
}

func (f *fakeCodex) notify(method string, p map[string]any) {
	f.mu.Lock()
	p["threadId"] = f.thread
	f.mu.Unlock()
	_ = f.conn.Notify(method, p)
}

// notifyIn is a notification of another thread: a sub-agent's.
func (f *fakeCodex) notifyIn(thread, method string, p map[string]any) {
	p["threadId"] = thread
	_ = f.conn.Notify(method, p)
}

func (f *fakeCodex) say(turn, item, text string) {
	f.notify("item/agentMessage/delta", map[string]any{"turnId": turn, "itemId": item, "delta": text})
}

func (f *fakeCodex) done(turn, status string, msg string) {
	t := map[string]any{"id": turn, "status": status, "items": []any{}}
	if msg != "" {
		t["error"] = map[string]any{"message": msg}
	}
	f.notify("turn/completed", map[string]any{"turn": t})
}

// approve asks for an approval and returns the decision.
func (f *fakeCodex) approve(method string, p map[string]any) string {
	f.mu.Lock()
	p["threadId"] = f.thread
	f.mu.Unlock()
	var res struct {
		Decision string `json:"decision"`
	}
	if err := f.conn.Call(context.Background(), method, p, &res); err != nil {
		return "error: " + err.Error()
	}
	return res.Decision
}

func (f *fakeCodex) run(turn string, p map[string]any, stop chan struct{}) {
	f.notify("turn/started", map[string]any{"turn": map[string]any{"id": turn, "status": "inProgress", "items": []any{}}})
	var text string
	if in, _ := p["input"].([]any); len(in) > 0 {
		first, _ := in[0].(map[string]any)
		text, _ = first["text"].(string)
	}
	word, _, _ := strings.Cut(text, " ")
	now := time.Now().UnixMilli()
	switch word {
	case "work":
		f.mu.Lock()
		cwd := f.cwd
		f.mu.Unlock()
		f.notify("item/reasoning/summaryTextDelta", map[string]any{"turnId": turn, "itemId": "r1", "delta": "thinking", "summaryIndex": 0})
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": map[string]any{"type": "reasoning", "id": "r1", "summary": []any{"thinking"}}})
		f.say(turn, "m1", "Hello ")
		f.say(turn, "m1", "world.")
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": map[string]any{"type": "agentMessage", "id": "m1", "text": "Hello world."}})

		cmd := f.approve("item/commandExecution/requestApproval", map[string]any{"turnId": turn, "itemId": "cmd1", "startedAtMs": now,
			"command": "ls", "cwd": cwd, "reason": "list files"})
		item := map[string]any{"type": "commandExecution", "id": "cmd1", "command": "ls", "cwd": cwd, "commandActions": []any{}, "status": "inProgress"}
		if cmd == "accept" || cmd == "acceptForSession" {
			f.notify("item/started", map[string]any{"turnId": turn, "startedAtMs": now, "item": item})
			f.notify("item/commandExecution/outputDelta", map[string]any{"turnId": turn, "itemId": "cmd1", "delta": "a.txt\n"})
			item["status"], item["aggregatedOutput"], item["exitCode"] = "completed", "a.txt\n", 0
		} else {
			item["status"] = "declined"
		}
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": item})

		fc := map[string]any{"type": "fileChange", "id": "fc1", "status": "inProgress", "changes": []any{map[string]any{
			"path": cwd + "/a.txt", "kind": map[string]any{"type": "update", "move_path": nil}, "diff": "@@ -1,2 +1,2 @@\n keep\n-old\n+new\n"}}}
		f.notify("item/started", map[string]any{"turnId": turn, "startedAtMs": now, "item": fc})
		edit := f.approve("item/fileChange/requestApproval", map[string]any{"turnId": turn, "itemId": "fc1", "startedAtMs": now})
		fc["status"] = "completed"
		if edit != "accept" && edit != "acceptForSession" {
			fc["status"] = "declined"
		}
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": fc})

		f.notify("turn/plan/updated", map[string]any{"turnId": turn, "plan": []any{
			map[string]any{"step": "look", "status": "completed"}, map[string]any{"step": "edit", "status": "inProgress"}}})
		usage := map[string]any{"totalTokens": 1200, "inputTokens": 1000, "cachedInputTokens": 400, "outputTokens": 200, "reasoningOutputTokens": 50}
		f.mu.Lock()
		f.turns++
		total := map[string]any{"totalTokens": 1200 * f.turns, "inputTokens": 1000 * f.turns, "cachedInputTokens": 400 * f.turns, "outputTokens": 200 * f.turns, "reasoningOutputTokens": 50 * f.turns}
		f.mu.Unlock()
		f.notify("thread/tokenUsage/updated", map[string]any{"turnId": turn, "tokenUsage": map[string]any{"last": usage, "total": total, "modelContextWindow": 200000}})
		f.say(turn, "m2", "decision="+cmd+","+edit)
		f.done(turn, "completed", "")
	case "mcp":
		// An MCP tool call that Codex asks to run (an elicitation of its
		// own kind), then an elicitation of the server's own.
		item := map[string]any{"type": "mcpToolCall", "id": "mcp1", "server": "paddock", "tool": "list_teammates", "arguments": map[string]any{"all": true}, "status": "inProgress"}
		f.notify("item/started", map[string]any{"turnId": turn, "startedAtMs": now, "item": item})
		var res struct {
			Action string `json:"action"`
			Meta   any    `json:"_meta"`
		}
		f.mu.Lock()
		th := f.thread
		f.mu.Unlock()
		err := f.conn.Call(context.Background(), "mcpServer/elicitation/request", map[string]any{"threadId": th, "turnId": turn, "serverName": "paddock",
			"mode": "form", "message": `Allow the paddock MCP server to run tool "list_teammates"?`, "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{}},
			"_meta": map[string]any{"codex_approval_kind": "mcp_tool_call", "persist": []any{"session", "always"}}}, &res)
		meta, _ := json.Marshal(res.Meta)
		f.say(turn, "m1", fmt.Sprintf("tool approval=%s meta=%s err=%v", res.Action, meta, err))
		item["status"] = "completed"
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": item})
		f.done(turn, "completed", "")
	case "spawn":
		// A sub-agent: spawned (the call ends at once), working in a thread
		// of its own, and ended as a wait call tells.
		spawn := map[string]any{"type": "collabAgentToolCall", "id": "sp1", "tool": "spawnAgent", "status": "inProgress",
			"senderThreadId": "thread-1", "receiverThreadIds": []any{}, "prompt": "Review the diff\nand report", "agentsStates": map[string]any{}}
		f.notify("item/started", map[string]any{"turnId": turn, "startedAtMs": now, "item": spawn})
		spawn["status"], spawn["receiverThreadIds"] = "completed", []any{"child-1"}
		spawn["agentsStates"] = map[string]any{"child-1": map[string]any{"status": "running"}}
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": spawn})
		f.notifyIn("child-1", "item/reasoning/summaryTextDelta", map[string]any{"turnId": "ct1", "itemId": "cr1", "delta": "x"})
		f.notifyIn("child-1", "item/started", map[string]any{"turnId": "ct1", "item": map[string]any{"type": "commandExecution", "id": "c1", "command": "git diff", "status": "inProgress"}})
		f.notifyIn("child-1", "item/completed", map[string]any{"turnId": "ct1", "item": map[string]any{"type": "commandExecution", "id": "c1", "command": "git diff",
			"status": "completed", "aggregatedOutput": "+a\n", "exitCode": 0}})
		f.notifyIn("child-1", "item/completed", map[string]any{"turnId": "ct1", "item": map[string]any{"type": "agentMessage", "id": "cm1", "text": "Looks fine."}})
		f.notifyIn("child-2", "item/completed", map[string]any{"turnId": "ct2", "item": map[string]any{"type": "agentMessage", "id": "xm", "text": "not ours"}})
		f.notifyIn("child-1", "turn/completed", map[string]any{"turn": map[string]any{"id": "ct1", "status": "completed", "items": []any{}}})
		wait := map[string]any{"type": "collabAgentToolCall", "id": "w1", "tool": "wait", "status": "completed", "senderThreadId": "thread-1",
			"receiverThreadIds": []any{"child-1"}, "agentsStates": map[string]any{"child-1": map[string]any{"status": "completed", "message": "Looks fine."}}}
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": wait})
		f.say(turn, "m1", "Done.")
		f.done(turn, "completed", "")
	case "wait":
		f.say(turn, "m1", "waiting")
		<-stop
		f.done(turn, "interrupted", "")
	case "args":
		f.mu.Lock()
		start := fmt.Sprintf("start=%v/%v", f.start["approvalPolicy"], f.start["sandbox"])
		f.mu.Unlock()
		sp, _ := p["sandboxPolicy"].(map[string]any)
		f.say(turn, "m1", fmt.Sprintf("args=%s\nenv TOKEN=%s header=%s\n%s\nturn=%v/%v%s", strings.Join(os.Args[1:], " "),
			os.Getenv("TOKEN"), os.Getenv("PADDOCK_MCP_HEADER_1_0"), start, p["approvalPolicy"], sp["type"], reviewerOf(p)))
		f.done(turn, "completed", "")
	case "retry":
		// as codex-cli 0.172.0 sends them
		f.notify("warning", map[string]any{"message": "Model metadata for `group/auto` not found. Defaulting to fallback metadata; this can degrade performance and cause issues."})
		f.notify("configWarning", map[string]any{"summary": "Unknown key", "details": "foo in config.toml"})
		f.notify("error", map[string]any{"turnId": turn, "willRetry": true, "error": map[string]any{"message": "stream disconnected; retrying 1/5"}})
		limits := func(pct int) map[string]any {
			return map[string]any{"rateLimits": map[string]any{
				"primary":   map[string]any{"usedPercent": pct, "windowDurationMins": 300, "resetsAt": 1900000000},
				"secondary": map[string]any{"usedPercent": 12, "windowDurationMins": 10080, "resetsAt": 1900000000}}}
		}
		f.notify("account/rateLimits/updated", limits(40))
		f.notify("account/rateLimits/updated", limits(93))
		f.notify("account/rateLimits/updated", limits(94))
		f.notify("item/started", map[string]any{"turnId": turn, "startedAtMs": now, "item": map[string]any{"type": "contextCompaction", "id": "cc1"}})
		f.notify("item/completed", map[string]any{"turnId": turn, "completedAtMs": now, "item": map[string]any{"type": "contextCompaction", "id": "cc1"}})
		f.say(turn, "m1", "recovered")
		f.done(turn, "completed", "")
	case "sent":
		f.mu.Lock()
		cfg, _ := json.Marshal(f.start["config"])
		start := fmt.Sprintf("thread model=%v config=%s instructions=%v", f.start["model"], cfg, f.start["developerInstructions"])
		f.mu.Unlock()
		f.say(turn, "m1", fmt.Sprintf("%s\nturn model=%v effort=%v", start, p["model"], p["effort"]))
		f.done(turn, "completed", "")
	case "bg":
		item := map[string]any{"type": "commandExecution", "id": "bg1", "command": "/bin/zsh -lc 'npm run dev'", "cwd": "/w", "processId": "p1",
			"source": "unifiedExecStartup", "status": "inProgress", "commandActions": []any{}}
		f.notify("item/started", map[string]any{"turnId": turn, "startedAtMs": now, "item": item})
		f.notify("item/commandExecution/outputDelta", map[string]any{"turnId": turn, "itemId": "bg1", "delta": "ready\n"})
		f.say(turn, "m1", "started")
		f.done(turn, "completed", "")
	case "calls":
		f.mu.Lock()
		calls := strings.Join(f.calls, "\n")
		caps := string(must(json.Marshal(f.caps)))
		f.mu.Unlock()
		f.say(turn, "m1", "caps "+caps+"\n"+calls)
		f.done(turn, "completed", "")
	case "fail":
		f.notify("error", map[string]any{"turnId": turn, "willRetry": false, "error": map[string]any{"message": "boom"}})
		f.done(turn, "failed", "boom")
	case "crash":
		fmt.Fprintln(os.Stderr, "fatal: codex exploded")
		os.Exit(3)
	default:
		f.say(turn, "m1", "echo: "+text)
		f.done(turn, "completed", "")
	}
	f.mu.Lock()
	delete(f.interrupts, turn)
	f.mu.Unlock()
}

// reviewerOf is " by <approvalsReviewer>" when the turn names one.
// and " collab=<mode>/<model>" when it names a collaboration mode.
func reviewerOf(p map[string]any) string {
	out := ""
	if r, ok := p["approvalsReviewer"].(string); ok {
		out += " by " + r
	}
	if v, ok := p["serviceTier"]; ok {
		out += fmt.Sprintf(" tier=%v", v)
	}
	if c, ok := p["collaborationMode"].(map[string]any); ok {
		st, _ := c["settings"].(map[string]any)
		out += fmt.Sprintf(" collab=%v/%v", c["mode"], st["model"])
	}
	return out
}
