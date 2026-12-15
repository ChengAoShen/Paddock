package claude

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/claudetui"
)

// 省额度 (Save mode): the session's Claude Code runs its real interactive
// mode in a pseudo-terminal (internal/claudetui), not -p. Anthropic counts
// a request by its entrypoint, and -p's ("sdk-cli") uses a subscription's
// 5-hour and weekly limits about 1.5 to 2.9 times faster per token than
// the interactive mode's ("cli") in public measurements
// (anthropics/claude-code#97074). Nothing is relabelled: Paddock never
// sets CLAUDE_CODE_ENTRYPOINT; it runs the interactive mode.
//
// tuiChild stands where the -p child stands: the session writes it the
// same stream-json lines and reads the same back, so the rest of the
// driver doesn't know which runs.
//
//   - A user message is pasted into the prompt and sent (claudetui); one
//     written while a turn runs (steering) is queued in the prompt, as a
//     person types while Claude Code works.
//   - What Claude Code says comes from the session's transcript
//     (<config>/projects/<folder>/<session>.jsonl), a whole message at a
//     time: assistant rows, tool results, compaction, permission-mode
//     changes, API errors. A turn ends with the transcript's turn_duration
//     row (or the Stop hook when that row doesn't come).
//   - Approvals go through hooks Claude Code calls over HTTP on a loopback
//     port of the session's own, set in a settings file of the session's
//     own (--settings; the person's settings.json is never written):
//     PermissionRequest becomes can_use_tool, answered from Paddock's
//     queue; Elicitation becomes elicitation. PreToolUse tells a tool call
//     as soon as it starts, with the id PermissionRequest lacks. The hooks'
//     token is in the environment, named in the settings file, never on a
//     command line.
//   - Interrupt is Esc; a permission mode is reached with Shift+Tab, read
//     from the footer; a model or effort change starts Claude Code again
//     on the same conversation before the next message (stale).
//   - Sub-agents' transcripts (<session>/subagents/agent-*.jsonl) are read
//     as they grow and told with their Task call as parent.
//
// What Save mode doesn't give, which -p (兼容, Compatible) does: replies
// word by word (only whole messages), background tasks' events and their
// Stop (stop_task), rate_limit_event (the usage endpoint tells the plan's
// windows), and the cost of a turn. Slash commands run their turn as -p.

// whys a session runs -p, told in its conversation
const (
	whyTUIStart   = "Save mode didn't start"
	whyTUIResting = "Save mode failed a moment ago; it is tried again in a few minutes"
	whyCommand    = "commands run in Compatible mode"
	whyUntaken    = "Claude Code's prompt didn't take the message"
	whyImage      = "Claude Code's prompt didn't take the image"
	whyQueuedImg  = "an image can't be added while Claude Code works"
)

// hookTokenEnv names the hooks' token in Claude Code's environment.
const hookTokenEnv = "PADDOCK_HOOK_TOKEN"

// tuiChild is a session's Claude Code in its interactive mode.
type tuiChild struct {
	s        *session
	d        *claudetui.Driver
	projects string
	skip     int64
	dir      string // the session's folder: settings, images

	inR  *io.PipeReader
	inW  *io.PipeWriter
	outR *io.PipeReader
	outW *io.PipeWriter

	outMu sync.Mutex
	srv   *http.Server
	token string
	done  chan struct{}
	// stale: a model or effort change waits for Claude Code to start again
	stale atomic.Bool

	mu        sync.Mutex
	busy      bool
	typed     int                       // messages typed in (prompts and queued ones)
	usage     map[string]map[string]any // this turn's messages' usage, by id
	failed    bool                      // the turn ended in an API error
	stopAt    time.Time                 // the Stop hook said the turn ended
	escAt     time.Time                 // Esc was pressed
	nreq      int
	asks      map[string]chan json.RawMessage // can_use_tool and elicitation answers
	pre       []preTool                       // tool calls PreToolUse told, latest last
	subs      map[string]*subTail
	modeLabel string
}

// preTool is a tool call PreToolUse told.
type preTool struct {
	id, name string
	input    json.RawMessage
}

// subTail is a sub-agent's transcript being read.
type subTail struct {
	parent string
	off    int64
	part   []byte
}

// tuiArgs are the -p arguments made the interactive mode's: without what
// only -p takes, with the session's settings file (its hooks, and the
// settings the session was given, merged).
func tuiArgs(pargs []string, settings string) []string {
	var out []string
	for i := 0; i < len(pargs); i++ {
		switch pargs[i] {
		case "-p", "--print", "--verbose", "--include-partial-messages", "--replay-user-messages":
			continue
		case "--input-format", "--output-format", "--permission-prompt-tool", "--settings":
			i++
			continue
		}
		out = append(out, pargs[i])
	}
	return append(out, "--settings", settings)
}

// givenSettings is the --settings the session was given (a file or JSON),
// as a map; nil when none.
func givenSettings(pargs []string) map[string]any {
	for i := 0; i+1 < len(pargs); i++ {
		if pargs[i] != "--settings" {
			continue
		}
		raw := []byte(pargs[i+1])
		if t := strings.TrimSpace(pargs[i+1]); !strings.HasPrefix(t, "{") {
			b, err := os.ReadFile(t)
			if err != nil {
				return nil
			}
			raw = b
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			return m
		}
	}
	return nil
}

// hookSettings is the settings file's content: given, with Paddock's hooks
// added to any of its own.
func hookSettings(given map[string]any, url string) []byte {
	m := map[string]any{}
	for k, v := range given {
		m[k] = v
	}
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	entry := func(timeout int) map[string]any {
		return map[string]any{"matcher": "", "hooks": []any{map[string]any{"type": "http", "url": url,
			"headers":        map[string]any{"Authorization": "Bearer $" + hookTokenEnv},
			"allowedEnvVars": []any{hookTokenEnv}, "timeout": timeout}}}
	}
	// an approval waits for the person, as long as it takes; the others
	// are answered at once
	for ev, timeout := range map[string]int{"PermissionRequest": 7 * 24 * 3600, "Elicitation": 7 * 24 * 3600, "PreToolUse": 30, "Stop": 30} {
		list, _ := hooks[ev].([]any)
		hooks[ev] = append(list, entry(timeout))
	}
	m["hooks"] = hooks
	// Bypass chosen in Paddock is not asked again in the terminal (-p
	// doesn't ask either).
	m["skipDangerousModePermissionPrompt"] = true
	b, _ := json.MarshalIndent(m, "", " ")
	return b
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// startTUI starts the session's Claude Code in its interactive mode with
// the -p arguments pargs, resuming its conversation when resume, and
// returns once it is ready for a message. An error is the caller's to fall
// back on.
func startTUI(ctx context.Context, s *session, bin string, pargs, env []string, dir string, resume bool) (*tuiChild, error) {
	c := &tuiChild{s: s, dir: dir, token: randomHex(24), done: make(chan struct{}), usage: map[string]map[string]any{},
		asks: map[string]chan json.RawMessage{}, subs: map[string]*subTail{}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	path := "/hook/" + randomHex(8)
	mux := http.NewServeMux()
	mux.HandleFunc(path, c.hook)
	c.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = c.srv.Serve(ln) }()
	fail := func(err error) (*tuiChild, error) {
		_ = c.srv.Close()
		return nil, err
	}
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, hookSettings(givenSettings(pargs), "http://"+ln.Addr().String()+path), 0o600); err != nil {
		return fail(err)
	}
	config := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "CLAUDE_CONFIG_DIR="); ok {
			config = v
		}
	}
	c.projects = filepath.Join(claudetui.ConfigHome(config), "projects")
	if resume {
		if f := claudetui.Transcript(c.projects, s.id); f != "" {
			if fi, err := os.Stat(f); err == nil {
				c.skip = fi.Size() // what an earlier run wrote was told
			}
		}
	}
	images := filepath.Join(dir, "images")
	_ = os.MkdirAll(images, 0o700)
	t, err := claudetui.StartTerm(bin, tuiArgs(pargs, settings), claudetui.Env(env, []string{hookTokenEnv + "=" + c.token}, hookTokenEnv), s.cwd)
	if err != nil {
		return fail(fmt.Errorf("Claude Code's interactive mode could not start: %w", err))
	}
	c.d = claudetui.NewDriver(t, nil, images)
	if err := c.d.Ready(ctx); err != nil {
		t.Stop()
		return fail(err)
	}
	c.inR, c.inW = io.Pipe()
	c.outR, c.outW = io.Pipe()
	go c.take()
	go func() {
		c.tail()
		_ = c.srv.Close()
		c.mu.Lock()
		for id, ch := range c.asks {
			close(ch)
			delete(c.asks, id)
		}
		c.mu.Unlock()
		c.outW.Close()
		close(c.done)
	}()
	return c, nil
}

func (c *tuiChild) Write(b []byte) (int, error) { return c.inW.Write(b) }
func (c *tuiChild) Close() error                { return c.inW.Close() }
func (c *tuiChild) Wait() error                 { <-c.done; return c.d.T.Exit() }
func (c *tuiChild) Kill()                       { c.d.T.Stop() }

func (c *tuiChild) emit(v any) {
	b, _ := json.Marshal(v)
	c.outMu.Lock()
	defer c.outMu.Unlock()
	_, _ = c.outW.Write(append(b, '\n'))
}

func (c *tuiChild) result(subtype string, isErr bool, text string, queued int) {
	c.mu.Lock()
	var in, out, read, made float64
	for _, u := range c.usage {
		num := func(k string) float64 { f, _ := u[k].(float64); return f }
		in, out, read, made = in+num("input_tokens"), out+num("output_tokens"), read+num("cache_read_input_tokens"), made+num("cache_creation_input_tokens")
	}
	c.usage = map[string]map[string]any{}
	c.mu.Unlock()
	r := map[string]any{"type": "result", "subtype": subtype, "is_error": isErr, "result": text,
		"usage": map[string]any{"input_tokens": in, "output_tokens": out, "cache_read_input_tokens": read, "cache_creation_input_tokens": made}}
	if queued > 0 {
		r["queued_turn_count"] = queued
	}
	c.emit(r)
}

// ---- what the session writes ----

// take handles each line the session writes, in order.
func (c *tuiChild) take() {
	sc := bufio.NewScanner(c.inR)
	sc.Buffer(make([]byte, 64<<10), 256<<20)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		var m struct {
			Type      string          `json:"type"`
			Priority  string          `json:"priority"`
			RequestID string          `json:"request_id"`
			Request   json.RawMessage `json:"request"`
			Response  json.RawMessage `json:"response"`
			Message   struct {
				Content []claudetui.UserBlock `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		switch m.Type {
		case "user":
			c.user(line, m.Priority, m.Message.Content)
		case "control_request":
			go c.control(m.RequestID, m.Request)
		case "control_response":
			var r struct {
				RequestID string          `json:"request_id"`
				Response  json.RawMessage `json:"response"`
				Subtype   string          `json:"subtype"`
			}
			_ = json.Unmarshal(m.Response, &r)
			c.mu.Lock()
			ch := c.asks[r.RequestID]
			delete(c.asks, r.RequestID)
			c.mu.Unlock()
			if ch != nil {
				if r.Subtype == "error" {
					r.Response = nil
				}
				ch <- r.Response
			}
		}
	}
}

// command is the slash command a message is, "" when it is none.
func command(content []claudetui.UserBlock) string {
	if len(content) != 1 || content[0].Type != "text" {
		return ""
	}
	t := strings.TrimSpace(content[0].Text)
	if strings.HasPrefix(t, "/") && !strings.ContainsAny(t, "\n") && len(t) > 1 && !strings.HasPrefix(t, "//") {
		return t
	}
	return ""
}

// fallBack asks the session to run this message's turn as -p.
func (c *tuiChild) fallBack(why string, line []byte) {
	c.emit(map[string]any{"type": fallbackLine, "why": why, "line": json.RawMessage(line)})
}

// user types a user message: a new turn, or one queued into the running
// turn (priority "next").
func (c *tuiChild) user(line []byte, priority string, content []claudetui.UserBlock) {
	c.mu.Lock()
	queue := c.busy && priority == "next"
	c.mu.Unlock()
	if command(content) != "" {
		// a command's output is the screen's, and it may end no turn
		c.fallBack(whyCommand, line)
		return
	}
	pieces, err := c.d.Pieces(content)
	if err != nil {
		c.d.DropImages()
		c.fallBack(whyImage, line)
		return
	}
	if queue {
		if err := c.d.Queue(pieces); err != nil {
			c.emit(map[string]any{"type": "system", "subtype": fallbackNotice, "why": whyQueuedImg})
			return
		}
		c.mu.Lock()
		c.typed++
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	c.busy, c.failed, c.stopAt, c.escAt = true, false, time.Time{}, time.Time{}
	c.usage = map[string]map[string]any{}
	c.typed++
	c.mu.Unlock()
	err = c.d.Send(pieces)
	c.d.DropImages()
	if err == nil {
		return
	}
	c.mu.Lock()
	c.busy = false
	c.typed--
	c.mu.Unlock()
	switch {
	case strings.HasPrefix(err.Error(), claudetui.ImageNotTaken):
		c.fallBack(whyImage, line)
	case strings.HasPrefix(err.Error(), claudetui.MessageNotTaken):
		c.fallBack(whyUntaken, line)
	default:
		c.result("error_during_execution", true, err.Error(), 0)
		c.d.T.Stop()
	}
}

// control answers a control request the session sent.
func (c *tuiChild) control(id string, raw json.RawMessage) {
	var r struct {
		Subtype string `json:"subtype"`
		Mode    string `json:"mode"`
	}
	_ = json.Unmarshal(raw, &r)
	ok := func(resp any) {
		c.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": resp}})
	}
	bad := func(msg string) {
		c.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": id, "error": msg}})
	}
	switch r.Subtype {
	case "initialize":
		// the commands and models come from a -p that asks nothing of the
		// model (probeCommands)
		ok(map[string]any{})
	case "interrupt":
		c.mu.Lock()
		c.escAt = time.Now()
		c.mu.Unlock()
		_ = c.d.T.Keys("\x1b")
		ok(map[string]any{})
	case "set_permission_mode":
		if err := c.setMode(r.Mode); err != nil {
			bad(err.Error())
			return
		}
		ok(map[string]any{"mode": r.Mode})
	case "set_model", "apply_flag_settings":
		// taken as Claude Code starts again on the conversation, before
		// the next message (session.running)
		c.stale.Store(true)
		ok(map[string]any{})
	default:
		bad(fmt.Sprintf("%s is not available in Save mode", r.Subtype))
	}
}

// modeLabels are the footer's words for each permission mode (2.1.347).
var modeLabels = []struct{ mode, label string }{
	{modeEdits, "accept edits on"},
	{modePlan, "plan mode on"},
	{modeBypass, "bypass permissions on"},
	{modeAuto, "auto mode on"},
	{modeDefault, "manual mode on"},
}

// footerMode is the permission mode the footer shows; default when it
// shows none.
func (c *tuiChild) footerMode() string {
	rows := strings.Split(c.d.T.Now(), "\n")
	seen := 0
	for i := len(rows) - 1; i >= 0 && seen < 8; i-- {
		if strings.TrimSpace(rows[i]) == "" {
			continue
		}
		seen++
		for _, m := range modeLabels {
			if strings.Contains(rows[i], m.label) {
				return m.mode
			}
		}
	}
	return modeDefault
}

// setMode presses Shift+Tab until the footer shows mode: Claude Code
// cycles default, acceptEdits, plan, bypassPermissions (when allowed),
// auto (when offered).
func (c *tuiChild) setMode(mode string) error {
	for try := 0; try < 7; try++ {
		if c.footerMode() == mode {
			return nil
		}
		before := c.d.T.Now()
		if err := c.d.T.Keys("\x1b[Z"); err != nil {
			return err
		}
		by := time.After(1500 * time.Millisecond)
	wait:
		for c.d.T.Now() == before {
			select {
			case <-c.d.T.Changed():
			case <-time.After(50 * time.Millisecond):
			case <-by:
				break wait
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("Claude Code's interactive mode didn't reach %s with Shift+Tab: %s", mode, c.d.T.LastScreen())
}

// ---- hooks ----

// hook answers a hook Claude Code calls.
func (c *tuiChild) hook(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+c.token {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	var in struct {
		Event       string          `json:"hook_event_name"`
		Tool        string          `json:"tool_name"`
		Input       json.RawMessage `json:"tool_input"`
		ToolUseID   string          `json:"tool_use_id"`
		AgentID     string          `json:"agent_id"`
		Suggestions json.RawMessage `json:"permission_suggestions"`
	}
	_ = json.Unmarshal(body, &in)
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch in.Event {
	case "PreToolUse":
		c.mu.Lock()
		c.pre = append(c.pre, preTool{id: in.ToolUseID, name: in.Tool, input: in.Input})
		if len(c.pre) > 64 {
			c.pre = c.pre[len(c.pre)-64:]
		}
		c.mu.Unlock()
		if in.AgentID == "" && in.ToolUseID != "" {
			// the call shows as it starts, not once its message is written
			c.emit(map[string]any{"type": "assistant", "parent_tool_use_id": nil, "message": map[string]any{"role": "assistant",
				"content": []any{map[string]any{"type": "tool_use", "id": in.ToolUseID, "name": in.Tool, "input": in.Input}}}})
		}
		reply(map[string]any{})
	case "PermissionRequest":
		req := map[string]any{"subtype": "can_use_tool", "tool_name": in.Tool, "input": in.Input, "tool_use_id": c.callOf(in.Tool, in.Input)}
		if len(in.Suggestions) > 0 && string(in.Suggestions) != "null" {
			req["permission_suggestions"] = in.Suggestions
		}
		resp, ok := c.ask(r.Context(), req)
		if !ok {
			reply(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PermissionRequest",
				"decision": map[string]any{"behavior": "deny", "message": "The user cancelled the tool use", "interrupt": true}}})
			return
		}
		var res struct {
			Behavior    string          `json:"behavior"`
			Input       json.RawMessage `json:"updatedInput"`
			Permissions json.RawMessage `json:"updatedPermissions"`
			Message     string          `json:"message"`
			Interrupt   bool            `json:"interrupt"`
		}
		_ = json.Unmarshal(resp, &res)
		dec := map[string]any{"behavior": "deny", "message": res.Message}
		if res.Behavior == "allow" {
			dec = map[string]any{"behavior": "allow"}
			if len(res.Input) > 0 && !bytes.Equal(compact(res.Input), compact(in.Input)) {
				dec["updatedInput"] = res.Input
			}
			if len(res.Permissions) > 0 && string(res.Permissions) != "null" {
				dec["updatedPermissions"] = res.Permissions
			}
		} else if res.Interrupt {
			dec["interrupt"] = true
		}
		reply(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PermissionRequest", "decision": dec}})
	case "Elicitation":
		var e map[string]any
		_ = json.Unmarshal(body, &e)
		req := map[string]any{"subtype": "elicitation"}
		for _, k := range []string{"mcp_server_name", "message", "mode", "url", "elicitation_id", "requested_schema"} {
			if v, ok := e[k]; ok {
				req[k] = v
			}
		}
		resp, ok := c.ask(r.Context(), req)
		out := map[string]any{"hookEventName": "Elicitation", "action": "cancel"}
		if ok {
			var a map[string]any
			_ = json.Unmarshal(resp, &a)
			if a["action"] != nil {
				out["action"] = a["action"]
			}
			if a["content"] != nil {
				out["content"] = a["content"]
			}
		}
		reply(map[string]any{"hookSpecificOutput": out})
	case "Stop":
		c.mu.Lock()
		c.stopAt = time.Now()
		c.mu.Unlock()
		reply(map[string]any{})
	default:
		reply(map[string]any{})
	}
}

func compact(b []byte) []byte {
	var out bytes.Buffer
	if json.Compact(&out, b) != nil {
		return b
	}
	return out.Bytes()
}

// callOf is the id of the tool call PreToolUse told for a permission
// request (which carries none): the latest of that tool with that input.
func (c *tuiChild) callOf(name string, input json.RawMessage) string {
	want := compact(input)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.pre) - 1; i >= 0; i-- {
		if p := c.pre[i]; p.name == name && bytes.Equal(compact(p.input), want) {
			return p.id
		}
	}
	return "toolu_paddock_" + randomHex(8)
}

// ask sends a control request to the session and waits for its answer;
// false when ctx ended first (Claude Code withdrew the question) or the
// session answered with an error.
func (c *tuiChild) ask(ctx context.Context, req map[string]any) (json.RawMessage, bool) {
	c.mu.Lock()
	c.nreq++
	id := fmt.Sprintf("tui-%d", c.nreq)
	ch := make(chan json.RawMessage, 1)
	c.asks[id] = ch
	c.mu.Unlock()
	c.emit(map[string]any{"type": "control_request", "request_id": id, "request": req})
	select {
	case resp, open := <-ch:
		return resp, open && resp != nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.asks, id)
		c.mu.Unlock()
		c.emit(map[string]any{"type": "control_cancel_request", "request_id": id})
		return nil, false
	case <-c.done:
		return nil, false
	}
}

// ---- reading the transcript ----

// tail reads the session's transcript, and its sub-agents', as Claude
// Code writes them, until Claude Code ends.
func (c *tuiChild) tail() {
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var rd *bufio.Reader
	var part []byte
	read := func() {
		if f == nil {
			if path := claudetui.Transcript(c.projects, c.s.id); path != "" {
				if f, _ = os.Open(path); f != nil {
					if c.skip > 0 {
						_, _ = f.Seek(c.skip, io.SeekStart)
					}
					rd = bufio.NewReaderSize(f, 1<<20)
				}
			}
		}
		for rd != nil {
			line, err := rd.ReadBytes('\n')
			part = append(part, line...)
			if err != nil {
				break
			}
			c.row(part)
			part = nil
		}
		c.readSubagents()
	}
	for {
		read()
		c.mu.Lock()
		busy, stopAt, escAt := c.busy, c.stopAt, c.escAt
		c.mu.Unlock()
		switch {
		case busy && !stopAt.IsZero() && time.Since(stopAt) > 2*time.Second:
			// the Stop hook came and turn_duration didn't
			c.endTurn(read)
		case busy && !escAt.IsZero() && time.Since(escAt) > 1500*time.Millisecond:
			// interrupted: an interrupted turn writes no turn_duration
			c.endTurn(read)
		}
		select {
		case <-c.d.T.Exited():
			read()
			c.mu.Lock()
			busy := c.busy
			c.busy = false
			c.mu.Unlock()
			if busy {
				c.result("error_during_execution", true, fmt.Sprintf("Claude Code ended (%v): %s", c.d.T.Exit(), c.d.T.LastScreen()), 0)
			}
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// endTurn ends the running turn with its result. A message queued while
// it ran that Claude Code hadn't read starts another turn at once: the
// result says so (queued_turn_count), and the turn goes on.
func (c *tuiChild) endTurn(read func()) {
	c.mu.Lock()
	if !c.busy {
		c.mu.Unlock()
		return
	}
	waiting := c.typed > c.d.Sent.N()
	c.mu.Unlock()
	queued := 0
	if waiting {
		before := c.d.Sent.N()
		for by := time.Now().Add(1500 * time.Millisecond); time.Now().Before(by) && c.d.Sent.N() == before; {
			time.Sleep(50 * time.Millisecond)
			read()
		}
		if c.d.Sent.N() > before {
			queued = 1
		}
	}
	c.mu.Lock()
	failed := c.failed
	c.stopAt, c.escAt, c.failed = time.Time{}, time.Time{}, false
	if queued == 0 {
		c.busy = false
	}
	c.mu.Unlock()
	if failed {
		return // the API error's result was told
	}
	c.result("success", false, "", queued)
}

// row tells what a transcript row says.
func (c *tuiChild) row(b []byte) {
	var r struct {
		Type          string          `json:"type"`
		Subtype       string          `json:"subtype"`
		UUID          string          `json:"uuid"` // kept for a catch-up (catchup.go)
		IsSidechain   bool            `json:"isSidechain"`
		IsMeta        bool            `json:"isMeta"`
		IsAPIError    bool            `json:"isApiErrorMessage"`
		Message       json.RawMessage `json:"message"`
		ToolUseResult json.RawMessage `json:"toolUseResult"`
		Mode          string          `json:"permissionMode"`
		Compact       struct {
			Trigger   string `json:"trigger"`
			PreTokens int64  `json:"preTokens"`
		} `json:"compactMetadata"`
		APIParams struct {
			RateLimitInfo json.RawMessage `json:"rate_limit_info"`
		} `json:"apiErrorParams"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(b, &r) != nil || r.IsSidechain {
		return
	}
	switch r.Type {
	case "user":
		if !r.IsMeta && claudetui.IsPrompt(r.Message) {
			c.d.Sent.Add()
			return
		}
		line := map[string]any{"type": "user", "uuid": r.UUID, "message": r.Message, "parent_tool_use_id": nil}
		if len(r.ToolUseResult) > 0 && string(r.ToolUseResult) != "null" {
			line["tool_use_result"] = r.ToolUseResult
		}
		c.emit(line)
	case "assistant":
		var m struct {
			ID      string         `json:"id"`
			Model   string         `json:"model"`
			Usage   map[string]any `json:"usage"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(r.Message, &m)
		if m.Model != "<synthetic>" {
			if m.ID != "" && m.Usage != nil {
				c.mu.Lock()
				c.usage[m.ID] = m.Usage
				c.mu.Unlock()
			}
			c.s.a.opts.tuiWorked(c.s)
			c.emit(map[string]any{"type": "assistant", "uuid": r.UUID, "message": r.Message, "parent_tool_use_id": nil})
			return
		}
		if !r.IsAPIError {
			return
		}
		var text strings.Builder
		for _, x := range m.Content {
			if x.Type == "text" {
				text.WriteString(x.Text)
			}
		}
		kind := "api_error"
		if len(r.Error) > 0 && string(r.Error) != "null" {
			var k string
			if json.Unmarshal(r.Error, &k) == nil && k != "" {
				kind = k
			}
		}
		if len(r.APIParams.RateLimitInfo) > 0 && string(r.APIParams.RateLimitInfo) != "null" {
			kind = "rate_limit"
			c.emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": r.APIParams.RateLimitInfo})
		}
		c.emit(map[string]any{"type": "assistant", "uuid": r.UUID, "error": kind, "message": r.Message, "parent_tool_use_id": nil})
		c.mu.Lock()
		busy := c.busy
		c.failed, c.busy = true, false
		c.mu.Unlock()
		if busy {
			c.result("error_during_execution", true, text.String(), 0)
		}
	case "system":
		switch r.Subtype {
		case "turn_duration":
			c.endTurn(func() {})
		case "compact_boundary":
			c.emit(map[string]any{"type": "system", "subtype": "compact_boundary",
				"compact_metadata": map[string]any{"trigger": r.Compact.Trigger, "pre_tokens": r.Compact.PreTokens}})
		}
	case "permission-mode":
		if r.Mode != "" {
			c.emit(map[string]any{"type": "system", "subtype": "paddock_mode", "permissionMode": r.Mode})
		}
	}
}

// readSubagents reads what the session's sub-agents wrote since last read,
// each line told with the call that started it as parent.
func (c *tuiChild) readSubagents() {
	files, _ := filepath.Glob(filepath.Join(c.projects, "*", c.s.id, "subagents", "agent-*.jsonl"))
	for _, path := range files {
		c.mu.Lock()
		st := c.subs[path]
		c.mu.Unlock()
		if st == nil {
			var meta struct {
				ToolUseID string `json:"toolUseId"`
			}
			raw, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".meta.json")
			if err != nil || json.Unmarshal(raw, &meta) != nil || meta.ToolUseID == "" {
				continue // its call is named once the meta file is written
			}
			st = &subTail{parent: meta.ToolUseID}
			if c.skip > 0 {
				// a resumed session's: what was written before was told
				if fi, err := os.Stat(path); err == nil {
					st.off = fi.Size()
				}
			}
			c.mu.Lock()
			c.subs[path] = st
			c.mu.Unlock()
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		if _, err := f.Seek(st.off, io.SeekStart); err == nil {
			rd := bufio.NewReader(f)
			for {
				line, err := rd.ReadBytes('\n')
				st.off += int64(len(line))
				st.part = append(st.part, line...)
				if err != nil {
					break
				}
				c.subRow(st.parent, st.part)
				st.part = nil
			}
		}
		f.Close()
	}
}

// subRow tells a sub-agent's transcript row: its replies and its tools'
// results, under its call.
func (c *tuiChild) subRow(parent string, b []byte) {
	var r struct {
		Type    string          `json:"type"`
		Message json.RawMessage `json:"message"`
	}
	if json.Unmarshal(b, &r) != nil {
		return
	}
	switch r.Type {
	case "assistant":
		c.emit(map[string]any{"type": "assistant", "message": r.Message, "parent_tool_use_id": parent})
	case "user":
		if !claudetui.IsPrompt(r.Message) {
			c.emit(map[string]any{"type": "user", "message": r.Message, "parent_tool_use_id": parent})
		}
	}
}

// errTUIOff says the session's Claude Code isn't to run its interactive
// mode.
var errTUIOff = errors.New("save mode is off")
