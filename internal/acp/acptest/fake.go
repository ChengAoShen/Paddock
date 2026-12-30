// Package acptest is a fake ACP agent for tests. A test binary re-executes
// itself as the agent:
//
//	func TestMain(m *testing.M) {
//		if acptest.IsAgent() {
//			acptest.Main()
//			return
//		}
//		os.Exit(m.Run())
//	}
//
// and starts it with Command() / Args() / Env(). The agent's behaviour per
// prompt is picked by the prompt's first word:
//
//	work     stream a thought and message, run a tool call that asks
//	         permission, writes hello.txt, reads it back and runs a
//	         terminal command, then a plan; reports each result
//	draw     show an image in a message and one in a tool call's result
//	outside  try to write outside the session directory and report the error
//	wait     ask permission and block until the turn is cancelled
//	usage N SIZE  report the context use (usage_update) and end the turn
//	stream N a thought, then a message in N small pieces (100 by default)
//	/compact (or /compress, /summarize) compact: say "compacted" and
//	         report the use as 10 (CompactStuckEnv: unchanged)
//	launch   report the session/new params, the config options set, the
//	         process arguments and the named environment variables
//	bg       start two background tasks (async_task_spawned): t1, which
//	         _session/async_task/stop stops (its end's summary is the
//	         request), and t2, which cannot be stopped; t1 tells its output
//
// _session/goal is said back as a message: "goal: <action> <objective>".
//
//	anything else: echo the prompt (and any image's mime type)
//
// A prompt with a line "mcp [steps...]" runs that script instead (see
// mcp.go): calls to the session's MCP servers (the team bus), file writes
// and sub-agent tool calls, each reported as a tool call.
package acptest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
)

const envKey = "PADDOCK_FAKE_ACP_AGENT"

// ModesEnv lists the modes the fake agent reports (comma-separated, the
// first is current); default "default,plan".
const ModesEnv = "PADDOCK_FAKE_ACP_MODES"

// RefuseHomeEnv names an account home (its last part) on which the fake
// agent refuses every prompt as Claude Code refuses a conversation begun
// on another sign-in, unless it was given a gateway (ANTHROPIC_BASE_URL).
const RefuseHomeEnv = "PADDOCK_FAKE_ACP_REFUSE_HOME"

// SteerEnv, when "1", makes the fake agent take _session/steering: a
// message for a running turn is said back as "steered: <text>".
const SteerEnv = "PADDOCK_FAKE_ACP_STEER"

// LateTurnEnv, when "1", makes the fake agent take a prompt's turn 300ms
// after the prompt arrives (as a busy agent does: requests are handled
// apart from notifications), so a cancel sent meanwhile finds no turn to
// stop and is dropped.
const LateTurnEnv = "PADDOCK_FAKE_ACP_LATE_TURN"

// IsAgent reports whether this process was started as the fake agent.
func IsAgent() bool { return os.Getenv(envKey) == "1" }

// Command is the program to run as the agent: the test binary itself.
func Command() string { return os.Args[0] }

// Args keeps the test binary from running tests when it is the agent.
func Args() []string { return []string{"-test.run=^$"} }

// Env marks the child as the fake agent.
func Env() []string { return []string{envKey + "=1"} }

type agent struct {
	conn    *acp.Conn
	mu      sync.Mutex
	cwd     map[string]string
	cancels map[string]context.CancelFunc
	mcp     map[string][]acp.McpServer
	clients map[string]*mcpClient
	mode    map[string]string
	modeLog []string
	auth    string          // the sign-in method it was authenticated with
	running map[string]bool // sessions with a prompt running
	n       int
	config  map[string]map[string]any // session -> option id -> value
	setLog  []string                  // "id=value" of every set_config_option
	newReq  map[string]string         // session -> its session/new (or load) params
	launch  map[string]string         // session -> the model it was launched on
	used    map[string][2]int64       // session -> the context use last reported (used, size)
}

// OptionsEnv, when set, lists the config options the fake agent reports
// besides its model: "effort" (a thought_level select: low, medium, high),
// "fast" (a boolean) and "collab" (Codex's collaboration_mode: default,
// plan).
const OptionsEnv = "PADDOCK_FAKE_ACP_OPTIONS"

// ModelsEnv lists more model values the fake agent offers, after its own
// fake-small and fake-large (comma-separated: gpt-6-luna, paddock/x/y).
const ModelsEnv = "PADDOCK_FAKE_ACP_MODELS"

// RefuseUnlistedEnv, when "1", makes the fake agent refuse a model it
// does not list.
const RefuseUnlistedEnv = "PADDOCK_FAKE_ACP_REFUSE_UNLISTED"

// lists reports whether the session's model option offers v.
func (a *agent) lists(sid, v string) bool {
	for _, o := range a.options(sid) {
		m := o.(map[string]any)
		if m["id"] != "model" {
			continue
		}
		for _, x := range m["options"].([]any) {
			if x.(map[string]any)["value"] == v {
				return true
			}
		}
	}
	return false
}

// launchModel is the model a session/new or session/load launches on
// (_meta.paddock.model, as Paddock's drivers of Claude Code and Codex take
// it), which is then its current one, listed among its rows: a provider's
// model by the row of its name when it has one (codex/gpt-6-luna as
// gpt-6-luna), as Paddock's Codex driver does.
func launchModel(params json.RawMessage) string {
	var p struct {
		Meta struct {
			Paddock struct {
				Model string `json:"model"`
			} `json:"paddock"`
		} `json:"_meta"`
	}
	_ = json.Unmarshal(params, &p)
	m := p.Meta.Paddock.Model
	if provider, slug, ok := strings.Cut(m, "/"); ok && provider != "group" && slices.Contains(strings.Split(os.Getenv(ModelsEnv), ","), slug) {
		return slug
	}
	return m
}

// CommandsEnv lists the slash commands the fake agent advertises after a
// session opens (comma-separated: compact, review).
const CommandsEnv = "PADDOCK_FAKE_ACP_COMMANDS"

// CompactStuckEnv, when "1", makes the fake agent's compaction free
// nothing: the context use it reports stays as it was.
const CompactStuckEnv = "PADDOCK_FAKE_ACP_COMPACT_STUCK"

// CapsEnv lists the session capabilities the fake agent advertises
// (comma-separated: additionalDirectories, systemPrompt).
const CapsEnv = "PADDOCK_FAKE_ACP_CAPS"

// NoGoalEnv, when "1", makes the fake agent answer _session/goal as a
// method it does not have. Unset, an objective that begins "hold" is
// answered only when the request is given up (as the Claude adapter
// answers when the goal's turn ends).
const NoGoalEnv = "PADDOCK_FAKE_ACP_NO_GOAL"

// AuthHangEnv, when "1", makes the fake agent ask for a sign-in at
// session/new and never answer authenticate.
const AuthHangEnv = "PADDOCK_FAKE_ACP_AUTH_HANG"

// AuthEnv lists the sign-in methods the fake agent offers (comma-separated
// ids) and makes it ask for one of them before session/new, as a program
// with no sign-in of its own does; the "launch" step says which one it
// was signed in with.
const AuthEnv = "PADDOCK_FAKE_ACP_AUTH"

// options are the session's config options as they now are.
func (a *agent) options(sid string) []any {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur := a.config[sid]
	val := func(id string, def any) any {
		if v, ok := cur[id]; ok {
			return v
		}
		return def
	}
	models := []any{map[string]any{"value": "fake-small", "name": "Fake Small"}, map[string]any{"value": "fake-large", "name": "Fake Large"}}
	listed := map[string]bool{"fake-small": true, "fake-large": true}
	for _, v := range strings.Split(os.Getenv(ModelsEnv), ",") {
		if v != "" {
			models = append(models, map[string]any{"value": v, "name": v})
			listed[v] = true
		}
	}
	current := "fake-small"
	if l := a.launch[sid]; l != "" {
		current = l
		if !listed[l] {
			models = append(models, map[string]any{"value": l, "name": l})
		}
	}
	out := []any{map[string]any{
		"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": val("model", current),
		"options": models,
	}}
	for _, id := range strings.Split(os.Getenv(OptionsEnv), ",") {
		switch id {
		case "effort":
			out = append(out, map[string]any{
				"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": val("effort", "medium"),
				"options": []any{map[string]any{"value": "low", "name": "Low"}, map[string]any{"value": "medium", "name": "Medium"}, map[string]any{"value": "high", "name": "High"}},
			})
		case "fast":
			out = append(out, map[string]any{"id": "fast", "name": "Fast mode", "type": "boolean", "currentValue": val("fast", false)})
		case "collab":
			out = append(out, map[string]any{
				"id": "collaboration_mode", "name": "Collaboration mode", "category": "collaboration_mode", "type": "select", "currentValue": val("collaboration_mode", "default"),
				"options": []any{map[string]any{"value": "default", "name": "Default"}, map[string]any{"value": "plan", "name": "Plan"}},
			})
		}
	}
	return out
}

// Main runs the fake agent on stdin/stdout until stdin closes.
func Main() {
	a := &agent{cwd: map[string]string{}, cancels: map[string]context.CancelFunc{}, mcp: map[string][]acp.McpServer{}, clients: map[string]*mcpClient{}, mode: map[string]string{}, running: map[string]bool{},
		config: map[string]map[string]any{}, newReq: map[string]string{}, launch: map[string]string{}, used: map[string][2]int64{}}
	ready := make(chan struct{}) // a request may come before a.conn is set
	a.conn = acp.NewConn(os.Stdin, os.Stdout, acp.Handlers{
		Request: func(ctx context.Context, method string, params json.RawMessage) (any, error) {
			<-ready
			return a.request(ctx, method, params)
		},
		Notify: func(method string, params json.RawMessage) { <-ready; a.notify(method, params) },
	})
	close(ready)
	<-a.conn.Done()
}

func (a *agent) notify(method string, params json.RawMessage) {
	if method == "session/cancel" {
		var p acp.CancelNotification
		_ = json.Unmarshal(params, &p)
		a.mu.Lock()
		if c := a.cancels[p.SessionID]; c != nil {
			c()
		}
		a.mu.Unlock()
	}
}

func (a *agent) request(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var req acp.InitializeRequest
		_ = json.Unmarshal(params, &req)
		if !req.ClientCapabilities.FS.WriteTextFile || !req.ClientCapabilities.Terminal {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "fake agent needs fs and terminal"}
		}
		// codex-acp tells its warnings as notices only to a client that
		// says it takes them; else as text of the agent's reply
		if s := req.ClientCapabilities.Session; s == nil || s.Notices == nil {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "fake agent needs session notices"}
		}
		caps := map[string]any{}
		for _, c := range strings.Split(os.Getenv(CapsEnv), ",") {
			if c != "" {
				caps[c] = map[string]any{}
			}
		}
		res := map[string]any{
			"protocolVersion": 1,
			"agentCapabilities": map[string]any{
				"loadSession":         true,
				"promptCapabilities":  map[string]any{"image": true, "embeddedContext": true},
				"sessionCapabilities": caps,
				"futureCapability":    map[string]any{"x": 1}, // unknown fields must be ignored
			},
			"authMethods": []any{map[string]any{"id": "fake", "name": "Fake login"}},
			"agentInfo":   map[string]any{"name": "fake-agent", "version": "0.0.1"},
		}
		if v := os.Getenv(AuthEnv); v != "" {
			var methods []any
			for _, id := range strings.Split(v, ",") {
				methods = append(methods, map[string]any{"id": id, "name": id})
			}
			res["authMethods"] = methods
		}
		if os.Getenv(SteerEnv) == "1" {
			res["_meta"] = map[string]any{"steering": map[string]any{"supported": true}, "other": 1}
		}
		return res, nil
	case acp.SteeringMethod:
		if os.Getenv(SteerEnv) != "1" {
			break
		}
		var req acp.SteeringRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: err.Error()}
		}
		a.mu.Lock()
		running := a.running[req.SessionID]
		a.mu.Unlock()
		if !running {
			if req.Meta == nil || req.Meta.Steering.IdleBehavior != acp.SteerPromptRequired {
				return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "fake agent steers only with idleBehavior promptRequired"}
			}
			return acp.SteeringResponse{Outcome: acp.SteerPromptRequired, Reason: "noRunningTurn"}, nil
		}
		text := ""
		for _, b := range req.Prompt {
			text += b.Text
		}
		a.say(req.SessionID, "steered: "+text)
		return acp.SteeringResponse{Outcome: acp.SteerInjected}, nil
	case acp.AsyncTaskStopMethod:
		var req acp.AsyncTaskStopRequest
		_ = json.Unmarshal(params, &req)
		if req.AsyncTaskID != "t1" {
			return acp.AsyncTaskStopResponse{}, nil
		}
		a.update(req.SessionID, map[string]any{"sessionUpdate": acp.UpdateAsyncTaskState, "asyncTaskId": "t1", "state": acp.TaskStopped, "summary": string(params)})
		return acp.AsyncTaskStopResponse{Stopped: true}, nil
	case acp.GoalMethod:
		if os.Getenv(NoGoalEnv) == "1" {
			return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: "method not found: " + method}
		}
		var req acp.GoalRequest
		_ = json.Unmarshal(params, &req)
		a.say(req.SessionID, strings.TrimSpace("goal: "+req.Action+" "+req.Objective))
		if strings.HasPrefix(req.Objective, "hold") {
			// As the Claude adapter does: the answer comes when the turn
			// the goal runs ends, here never.
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return map[string]any{}, nil
	case "authenticate":
		if os.Getenv(AuthHangEnv) == "1" {
			<-ctx.Done() // as a signed-out Qoder CLI: never answers
			return nil, ctx.Err()
		}
		var req struct {
			MethodID string `json:"methodId"`
		}
		_ = json.Unmarshal(params, &req)
		a.mu.Lock()
		a.auth = req.MethodID
		a.mu.Unlock()
		return map[string]any{}, nil
	case "session/new", "session/load":
		if os.Getenv(AuthHangEnv) == "1" {
			return nil, &acp.RPCError{Code: acp.CodeAuthRequired, Message: "Authentication required"}
		}
		a.mu.Lock()
		signedIn := a.auth != ""
		a.mu.Unlock()
		if os.Getenv(AuthEnv) != "" && !signedIn {
			return nil, &acp.RPCError{Code: acp.CodeAuthRequired, Message: "Authentication required"}
		}
		var req acp.LoadSessionRequest
		_ = json.Unmarshal(params, &req)
		id := req.SessionID
		a.mu.Lock()
		if id == "" {
			a.n++
			id = fmt.Sprintf("fake-%d", a.n)
		}
		a.cwd[id] = req.Cwd
		a.mcp[id] = req.McpServers
		a.newReq[id] = string(params)
		a.launch[id] = launchModel(params)
		a.mu.Unlock()
		if cmds := os.Getenv(CommandsEnv); cmds != "" {
			var list []any
			for _, c := range strings.Split(cmds, ",") {
				list = append(list, map[string]any{"name": c, "description": "fake " + c})
			}
			go a.update(id, map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": list})
		}
		if method == "session/load" {
			a.update(id, map[string]any{"sessionUpdate": "user_message_chunk", "content": acp.TextBlock("earlier prompt")})
		}
		modes := []any{map[string]any{"id": "default", "name": "Default"}, map[string]any{"id": "plan", "name": "Plan"}}
		current := "default"
		if v := os.Getenv(ModesEnv); v != "" { // e.g. Claude Code's: default,acceptEdits,plan,bypassPermissions
			modes = nil
			for i, m := range strings.Split(v, ",") {
				if i == 0 {
					current = m
				}
				modes = append(modes, map[string]any{"id": m, "name": m})
			}
		}
		a.mu.Lock()
		if m := a.mode[id]; m != "" {
			current = m
		}
		a.mu.Unlock()
		return map[string]any{
			"sessionId":     id,
			"modes":         map[string]any{"currentModeId": current, "availableModes": modes},
			"configOptions": a.options(id),
		}, nil
	case "session/set_mode":
		var req acp.SetModeRequest
		_ = json.Unmarshal(params, &req)
		a.mu.Lock()
		a.mode[req.SessionID] = req.ModeID
		a.modeLog = append(a.modeLog, req.ModeID)
		a.mu.Unlock()
		a.update(req.SessionID, map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": req.ModeID})
		return map[string]any{}, nil
	case "session/set_config_option":
		var req struct {
			SessionID string `json:"sessionId"`
			ConfigID  string `json:"configId"`
			Value     any    `json:"value"`
		}
		_ = json.Unmarshal(params, &req)
		if req.ConfigID == "" {
			req.ConfigID = "model"
		}
		if v, _ := req.Value.(string); req.ConfigID == "model" && os.Getenv(RefuseUnlistedEnv) == "1" && !a.lists(req.SessionID, v) {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "unknown model " + v}
		}
		a.mu.Lock()
		if a.config[req.SessionID] == nil {
			a.config[req.SessionID] = map[string]any{}
		}
		a.config[req.SessionID][req.ConfigID] = req.Value
		a.setLog = append(a.setLog, fmt.Sprintf("%s=%v", req.ConfigID, req.Value))
		a.mu.Unlock()
		return map[string]any{"configOptions": a.options(req.SessionID)}, nil
	case "session/prompt":
		var req acp.PromptRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: err.Error()}
		}
		return a.prompt(ctx, req)
	}
	return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: method}
}

func (a *agent) update(sid string, u map[string]any) {
	_ = a.conn.Notify("session/update", map[string]any{"sessionId": sid, "update": u})
}

func (a *agent) reportUse(sid string, used, size int64) {
	a.mu.Lock()
	a.used[sid] = [2]int64{used, size}
	a.mu.Unlock()
	a.update(sid, map[string]any{"sessionUpdate": "usage_update", "used": used, "size": size})
}

func (a *agent) say(sid, text string) {
	a.update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": acp.TextBlock(text)})
}

func (a *agent) prompt(ctx context.Context, req acp.PromptRequest) (any, error) {
	sid := req.SessionID
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if os.Getenv(LateTurnEnv) == "1" {
		time.Sleep(300 * time.Millisecond)
	}
	a.mu.Lock()
	a.cancels[sid] = cancel
	a.running[sid] = true
	cwd := a.cwd[sid]
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.running, sid)
		a.mu.Unlock()
	}()
	var text string
	var images []string
	for _, b := range req.Prompt {
		switch b.Type {
		case acp.BlockText:
			if text != "" {
				text += "\n"
			}
			text += b.Text
		case acp.BlockImage:
			images = append(images, b.MimeType)
		case acp.BlockResource:
			if b.Resource != nil {
				text += " [resource " + b.Resource.URI + "]"
			}
		case acp.BlockResourceLink:
			text += " [link " + b.URI + "]"
		}
	}
	if script, ok := findScript(text); ok {
		return a.runScript(ctx, sid, cwd, script)
	}
	if h := os.Getenv(RefuseHomeEnv); h != "" && os.Getenv("ANTHROPIC_BASE_URL") == "" && filepath.Base(os.Getenv("CLAUDE_CONFIG_DIR")) == h {
		// Claude Code holding the conversation to the sign-in it began on
		return nil, &acp.RPCError{Code: acp.CodeInternal, Message: "Internal error",
			Data: json.RawMessage(`"Nothing was sent: this session can't continue on your current sign-in."`)}
	}
	word, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	done := func() (any, error) {
		return acp.PromptResponse{StopReason: acp.StopEndTurn, Usage: &acp.PromptUsage{TotalTokens: 30, InputTokens: 20, OutputTokens: 10}}, nil
	}
	switch word {
	case "stream":
		// a reply streamed as real agents stream it: N small pieces
		n := 100
		fmt.Sscanf(strings.TrimSpace(strings.TrimPrefix(text, "stream")), "%d", &n)
		a.update(sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": acp.TextBlock("thinking...")})
		for i := 0; i < n; i++ {
			a.say(sid, "tok ")
		}
		return done()
	case "tools":
		// "tools N MS": N tool calls, one every MS milliseconds, each
		// begun, finished with some output and followed by a line of
		// text, as a long-working agent streams them (for load and CPU
		// measurements of the app without a real agent).
		n, every := 300, 100
		fmt.Sscanf(strings.TrimSpace(strings.TrimPrefix(text, "tools")), "%d %d", &n, &every)
		for i := 0; i < n; i++ {
			select {
			case <-ctx.Done():
				return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
			case <-time.After(time.Duration(every) * time.Millisecond):
			}
			id := fmt.Sprintf("tc%d", i)
			a.update(sid, map[string]any{"sessionUpdate": acp.UpdateToolCall, "toolCallId": id, "title": fmt.Sprintf("go test ./internal/pkg%d/...", i%40),
				"kind": "execute", "status": "in_progress", "rawInput": map[string]any{"command": fmt.Sprintf("go test ./internal/pkg%d/...", i%40)}})
			a.update(sid, map[string]any{"sessionUpdate": acp.UpdateToolCallUpdate, "toolCallId": id, "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": acp.TextBlock(strings.Repeat(fmt.Sprintf("ok  \tpaddock/internal/pkg%d\t0.%03ds\n", i%40, i%1000), 8))}}})
			a.say(sid, fmt.Sprintf("Step %d passed; moving on to the next package and checking **its** tests and `go vet` output.\n", i))
		}
		return done()
	case "other":
		// Claude Code's adapter, refused for the sign-in: its error carries
		// Claude Code's words (the conversation began on another account).
		return nil, &acp.RPCError{Code: acp.CodeInternal, Message: "Internal error",
			Data: json.RawMessage(`"This session belongs to another account, so nothing was sent. Send a message to choose which account to use."`)}
	case "bg":
		a.update(sid, map[string]any{"sessionUpdate": acp.UpdateAsyncTaskSpawned, "asyncTaskId": "t1", "name": "Start the dev server", "taskType": "shell",
			"canStop": true, "toolCallId": "tc1", "command": "npm run dev"})
		a.update(sid, map[string]any{"sessionUpdate": acp.UpdateAsyncTaskProgress, "asyncTaskId": "t1", "output": "ready on :5173"})
		a.update(sid, map[string]any{"sessionUpdate": acp.UpdateAsyncTaskSpawned, "asyncTaskId": "t2", "description": "Watch the logs", "taskType": "monitor", "canStop": false})
		a.update(sid, map[string]any{"sessionUpdate": acp.UpdateAsyncTaskProgress, "asyncTaskId": "t9", "output": "a task never announced"})
		a.say(sid, "started")
		return done()
	case "usage":
		var used, size int64
		_, _ = fmt.Sscanf(strings.TrimSpace(strings.TrimPrefix(text, "usage")), "%d %d", &used, &size)
		a.reportUse(sid, used, size)
		return done()
	case "/goal":
		// A program's own goal: "/goal clear" clears it; one that begins
		// "hold" works until the turn is cancelled; "report" tells the
		// goal as Codex does (goal_update, active then complete); any
		// other is worked on in the turn and told nothing of (as the
		// Claude adapter tells only JetBrains AIR), the reply ending with
		// the agent's verdict: "GOAL DONE" for one that begins "done",
		// "GOAL BLOCKED: no key" for "blocked", none otherwise. The
		// objective is said back whole first, as Claude Code does; the
		// verdict comes as a message of its own with no line break before
		// it, as Codex's do (after a tool call, or with another
		// messageId).
		obj := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "/goal"))
		msg := func(id, text string) {
			a.update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": id, "content": acp.TextBlock(text)})
		}
		switch {
		case strings.HasPrefix(obj, "done"):
			a.say(sid, "goal: working on "+obj)
			msg("m1", "Made it and checked it.")
			msg("m2", "GOAL ")
			msg("m2", "DONE")
		case strings.HasPrefix(obj, "blocked"):
			a.say(sid, "goal: working on "+obj)
			a.say(sid, "I cannot go on.")
			a.update(sid, map[string]any{"sessionUpdate": acp.UpdateToolCall, "toolCallId": "g1", "title": "Look again", "kind": "read", "status": "completed"})
			a.say(sid, "GOAL BLOCKED: no key")
		case obj == "clear":
			a.say(sid, "goal cleared")
		case strings.HasPrefix(obj, "hold"):
			a.say(sid, "goal: working on "+obj)
			<-ctx.Done()
			return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
		case strings.HasPrefix(obj, "report"):
			a.update(sid, map[string]any{"sessionUpdate": acp.UpdateGoal, "goal": acp.Goal{Objective: obj, Status: "active"}})
			a.say(sid, "goal: working on "+obj)
			a.update(sid, map[string]any{"sessionUpdate": acp.UpdateGoal, "goal": acp.Goal{Objective: obj, Status: "complete", TokensUsed: 42}})
		default:
			a.say(sid, "goal: working on "+obj)
		}
		return done()
	case "/compact", "/compress", "/summarize":
		a.say(sid, "compacted")
		if os.Getenv(CompactStuckEnv) != "1" {
			a.mu.Lock()
			size := a.used[sid][1]
			a.mu.Unlock()
			a.reportUse(sid, 10, size)
		}
		return done()
	case "work":
		a.update(sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": acp.TextBlock("thinking...")})
		a.say(sid, "Hello ")
		a.say(sid, "world.")
		a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Write hello.txt", "kind": "edit", "status": "pending",
			"locations": []any{map[string]any{"path": filepath.Join(cwd, "hello.txt")}}, "unknownField": true})
		var perm acp.RequestPermissionResponse
		err := a.conn.Call(ctx, "session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  map[string]any{"toolCallId": "t1", "title": "Write hello.txt"},
			"options": []any{
				map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
				map[string]any{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
				map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"},
			},
		}, &perm)
		if err != nil {
			return nil, err
		}
		if perm.Outcome.Outcome != "selected" || perm.Outcome.OptionID == "no" {
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "failed"})
			a.say(sid, "permission: "+perm.Outcome.Outcome+" "+perm.Outcome.OptionID)
			return done()
		}
		a.say(sid, "permission: "+perm.Outcome.OptionID)
		path := filepath.Join(cwd, "hello.txt")
		if err := a.conn.Call(ctx, "fs/write_text_file", acp.WriteTextFileRequest{SessionID: sid, Path: path, Content: "hi\nthere\n"}, nil); err != nil {
			a.say(sid, "write error: "+err.Error())
		}
		var rd acp.ReadTextFileResponse
		line, limit := 2, 1
		if err := a.conn.Call(ctx, "fs/read_text_file", acp.ReadTextFileRequest{SessionID: sid, Path: path, Line: &line, Limit: &limit}, &rd); err != nil {
			a.say(sid, "read error: "+err.Error())
		} else {
			a.say(sid, "read: "+rd.Content)
		}
		var term acp.CreateTerminalResponse
		if err := a.conn.Call(ctx, "terminal/create", acp.CreateTerminalRequest{SessionID: sid, Command: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 3"}}, &term); err != nil {
			a.say(sid, "terminal error: "+err.Error())
		} else {
			var st acp.ExitStatus
			_ = a.conn.Call(ctx, "terminal/wait_for_exit", acp.TerminalRequest{SessionID: sid, TerminalID: term.TerminalID}, &st)
			var out acp.TerminalOutputResponse
			_ = a.conn.Call(ctx, "terminal/output", acp.TerminalRequest{SessionID: sid, TerminalID: term.TerminalID}, &out)
			_ = a.conn.Call(ctx, "terminal/release", acp.TerminalRequest{SessionID: sid, TerminalID: term.TerminalID}, nil)
			code := -1
			if st.ExitCode != nil {
				code = *st.ExitCode
			}
			a.say(sid, fmt.Sprintf("terminal: exit=%d output=%q", code, out.Output))
		}
		a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed",
			"content": []any{map[string]any{"type": "diff", "path": path, "newText": "hi\nthere\n"}}})
		a.update(sid, map[string]any{"sessionUpdate": "plan", "entries": []any{map[string]any{"content": "write file", "priority": "high", "status": "completed"}}})
		a.update(sid, map[string]any{"sessionUpdate": "some_future_update", "x": 1})
		return done()
	case "draw":
		img := map[string]any{"type": "image", "data": "aGk=", "mimeType": "image/png"} // "hi"
		a.say(sid, "A chart:")
		a.update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": img})
		a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "shot", "title": "Screenshot", "kind": "other", "status": "completed",
			"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "image", "data": "eW8=", "mimeType": "image/png"}}}}) // "yo"
		return done()
	case "launch":
		// What the agent was started with: its session/new params, the
		// config options set since, its arguments and the environment
		// variables named after the word.
		a.mu.Lock()
		msg := "new: " + a.newReq[sid] + "\nset: " + strings.Join(a.setLog, ",") + "\nargs: " + strings.Join(os.Args[1:], " ")
		if a.auth != "" {
			msg += "\nauth: " + a.auth
		}
		a.mu.Unlock()
		for _, k := range strings.Fields(text)[1:] {
			msg += "\nenv " + k + "=" + os.Getenv(k)
		}
		a.say(sid, msg)
		return done()
	case "modes":
		a.mu.Lock()
		log := strings.Join(a.modeLog, ",")
		cur := a.mode[sid]
		a.mu.Unlock()
		a.say(sid, "modes: "+log+" current="+cur)
		return done()
	case "pid":
		a.say(sid, fmt.Sprintf("pid: %d", os.Getpid()))
		return done()
	case "die":
		// The program ends by itself mid-turn, saying the rest of the
		// prompt as it goes (a crash; with "429 …" a vendor's refusal).
		fmt.Fprintln(os.Stderr, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "die")))
		os.Exit(1)
	case "quota":
		// The turn fails as a vendor out of allowance fails it.
		return nil, &acp.RPCError{Code: acp.CodeInternal, Message: "API Error: 429 rate_limit_error: usage limit reached, try again in 2h 30m"}
	case "quota-at":
		// "quota-at a": out of allowance when run on the account home
		// named a (CLAUDE_CONFIG_DIR's or CODEX_HOME's last part); else
		// the turn says which home it ran on.
		home := cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), os.Getenv("CODEX_HOME"))
		if f := strings.Fields(text); len(f) > 1 && filepath.Base(home) == f[1] {
			return nil, &acp.RPCError{Code: acp.CodeInternal, Message: "API Error: 429 rate_limit_error: 5-hour usage limit reached, try again in 2h 30m"}
		}
		a.say(sid, "home: "+filepath.Base(home))
		return done()
	case "subquota":
		// A subagent's call refused for want of allowance: the turn itself
		// goes on and ends well.
		a.update(sid, map[string]any{"sessionUpdate": acp.UpdateToolCall, "toolCallId": "sub1", "title": "Task: look around", "kind": "think", "status": "in_progress",
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Task"}}})
		a.update(sid, map[string]any{"sessionUpdate": acp.UpdateToolCallUpdate, "toolCallId": "sub1", "status": "failed",
			"content": []any{map[string]any{"type": "content", "content": acp.TextBlock("API Error: 429 Too Many Requests: quota exceeded, retry after 90 seconds")}}})
		a.say(sid, "the subagent could not run")
		return done()
	case "signin":
		// The program's own sign-in asked as a question with nothing to
		// pick (Droid without a Factory account).
		var perm acp.RequestPermissionResponse
		err := a.conn.Call(context.Background(), "session/request_permission", map[string]any{
			"sessionId": sid, "toolCall": map[string]any{"toolCallId": "s1", "title": "Sign in to Factory"},
			"options": []any{},
		}, &perm)
		if err == nil {
			a.say(sid, "signin: "+perm.Outcome.Outcome)
		}
		<-ctx.Done()
		return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
	case "cancelusage":
		// A cancelled turn that reports the whole conversation's usage as
		// its own (Copilot CLI). It says so once it has the turn, so a
		// test cancels a turn that is under way, not one still on its way.
		a.say(sid, "cancelusage: running")
		<-ctx.Done()
		return acp.PromptResponse{StopReason: acp.StopCancelled, Usage: &acp.PromptUsage{InputTokens: 900000, OutputTokens: 50000, TotalTokens: 950000}}, nil
	case "outside":
		err := a.conn.Call(ctx, "fs/write_text_file", acp.WriteTextFileRequest{SessionID: sid, Path: filepath.Join(filepath.Dir(cwd), "escape.txt"), Content: "x"}, nil)
		a.say(sid, fmt.Sprintf("outside: %v", err))
		return done()
	case "latewait":
		// A permission request that reaches the client after the cancel
		// (it was on its way): it must come back cancelled, not wait.
		<-ctx.Done()
		var late acp.RequestPermissionResponse
		_ = a.conn.Call(context.Background(), "session/request_permission", map[string]any{
			"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t9", "title": "Late"},
			"options": []any{map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"}},
		}, &late)
		return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
	case "wait":
		var perm acp.RequestPermissionResponse
		err := a.conn.Call(context.Background(), "session/request_permission", map[string]any{
			"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t2", "title": "Wait"},
			"options": []any{map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"}},
		}, &perm)
		if err == nil {
			a.say(sid, "permission: "+perm.Outcome.Outcome)
		}
		<-ctx.Done()
		return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
	}
	msg := "echo: " + text
	if len(images) > 0 {
		msg += " images=" + strings.Join(images, ",")
	}
	a.say(sid, msg)
	return done()
}
