package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
)

// Claude Code's permission modes, the session's ACP modes.
const (
	modeDefault = "default"
	modeEdits   = "acceptEdits"
	modePlan    = "plan"
	modeAuto    = "auto"
	modeBypass  = "bypassPermissions"
)

// defaultWindow is the context window assumed until a result names one.
const defaultWindow = 200000

// session is one ACP session: a claude child and the state that maps its
// messages to session updates.
type session struct {
	a   *agent
	id  string
	cwd string
	mcp []acp.McpServer

	mu       sync.Mutex
	p        *proc
	prompted bool // the conversation exists on disk, so a restart resumes it
	nextReq  int
	pending  map[string]chan controlReply
	perms    map[string]context.CancelFunc // can_use_tool being asked, by request_id
	dropped  map[string]bool               // can_use_tool the CLI withdrew
	turn     *turn
	mode     string
	model    string // the model option's value
	modelID  string // the model Claude reports using
	// effort is --effort for the next start of the child ("" leaves
	// Claude Code's own) and extra more arguments for every start.
	effort string
	extra  []string
	// catalog are the models initialize listed, with their efforts.
	catalog []claudeModel

	// What Claude Code's initialize reply says about its commands, by
	// name; and the list last announced.
	cmdInfo  map[string]string
	commands []string

	// Message mapping state, used by the read loop.
	tools     map[string]*toolUse // by tool_use_id
	blocks    map[int]string      // streamed content block index -> tool_use_id
	streamMsg string              // id of the top-level message being streamed
	streamed  map[string]bool     // message ids whose text came as deltas
	used      int64               // context tokens of the last top-level reply
	haveUsage bool
	window    int64

	compacting bool   // Claude said it is compacting, and not yet that it has
	rateLimit  string // the rate limit state last told

	// Background tasks, by Claude Code's task id (tasks.go), and whether
	// their output is being read.
	tasks   map[string]*bgTask
	polling bool
}

// toolUse is a tool call Claude made.
type toolUse struct {
	name      string
	input     json.RawMessage
	parent    string // the Task/Agent call of a sub-agent's tool
	announced bool   // a tool_call was sent
	running   bool   // it was reported in progress
	asking    bool   // a permission request for it is open
}

// turn is a running prompt.
type turn struct {
	done      chan turnEnd // gets the turn's end, once
	ended     chan struct{}
	cancelled bool
	said      bool // agent text was sent
	finished  bool
	steered   int // messages written into the turn while it ran
	// apiError is Claude Code's own message for a request the API
	// refused (its assistant line's error: rate_limit, authentication_failed,
	// billing_error…): the turn's error whatever the result says.
	apiError string
}

type turnEnd struct {
	stop  string
	err   error
	usage *acp.PromptUsage
}

// proc is a running claude child.
type proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	wmu    sync.Mutex
	stderr *tailBuffer
	exited chan struct{} // closed once the child has exited and err is set
	err    error
}

type controlReply struct {
	resp json.RawMessage
	err  error
}

func newSession(a *agent, id, cwd string, mcp []acp.McpServer) *session {
	return &session{a: a, id: id, cwd: cwd, mcp: mcp, mode: modeDefault, model: "default",
		pending: map[string]chan controlReply{}, perms: map[string]context.CancelFunc{}, dropped: map[string]bool{},
		tools: map[string]*toolUse{}, blocks: map[int]string{}, streamed: map[string]bool{}}
}

// canBypass reports whether Claude Code will take bypassPermissions: it
// refuses it to root outside a sandbox.
func canBypass() bool {
	return runtime.GOOS == "windows" || os.Geteuid() != 0 || os.Getenv("IS_SANDBOX") == "1"
}

func (s *session) args() []string {
	args := append([]string{}, s.a.opts.Args...)
	args = append(args, "-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--include-partial-messages", "--permission-prompt-tool", "stdio")
	if canBypass() {
		args = append(args, "--allow-dangerously-skip-permissions")
	}
	s.mu.Lock()
	resume, mode, model, effort := s.prompted, s.mode, s.model, s.effort
	s.mu.Unlock()
	if resume {
		args = append(args, "--resume", s.id)
	} else {
		args = append(args, "--session-id", s.id)
	}
	// Always named: the user's own settings.json may default to another
	// mode (bypassPermissions), which would replace the one Paddock chose.
	args = append(args, "--permission-mode", mode)
	if model != "default" {
		args = append(args, "--model", model)
	}
	if effort != "" {
		args = append(args, "--effort", effort)
	}
	args = append(args, s.extra...)
	if len(s.mcp) > 0 {
		args = append(args, "--mcp-config", mcpConfig(s.mcp))
	}
	return args
}

// mcpConfig is the --mcp-config JSON for the session's MCP servers.
func mcpConfig(servers []acp.McpServer) string {
	m := map[string]any{}
	for _, sv := range servers {
		kv := func(vs []acp.EnvVariable) map[string]string {
			out := map[string]string{}
			for _, v := range vs {
				out[v.Name] = v.Value
			}
			return out
		}
		switch {
		case sv.Command != "":
			args := sv.Args
			if args == nil {
				args = []string{}
			}
			m[sv.Name] = map[string]any{"type": "stdio", "command": sv.Command, "args": args, "env": kv(sv.Env)}
		case sv.URL != "":
			typ := sv.Type
			if typ == "" {
				typ = "http"
			}
			m[sv.Name] = map[string]any{"type": typ, "url": sv.URL, "headers": kv(sv.Headers)}
		}
	}
	b, _ := json.Marshal(map[string]any{"mcpServers": m})
	return string(b)
}

// launch starts the child and runs the SDK's initialize handshake.
func (s *session) launch(ctx context.Context) error {
	cmd := exec.Command(s.a.opts.bin(), s.args()...)
	cmd.Dir = s.cwd
	// A sub-agent's text and thinking come with its tool calls when asked
	// for (documented as --forward-subagent-text; the variable does the
	// same, and a Claude Code without it ignores it where the flag would
	// be refused): they are its card's latest message.
	cmd.Env = append(append(os.Environ(), "CLAUDE_CODE_FORWARD_SUBAGENT_TEXT=1"), s.a.opts.Env...)
	stderr := s.a.opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	p := &proc{cmd: cmd, stderr: &tailBuffer{w: stderr}, exited: make(chan struct{})}
	cmd.Stderr = p.stderr
	var err error
	if p.stdin, err = cmd.StdinPipe(); err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start claude: %w", err)
	}
	s.mu.Lock()
	s.p = p
	s.mu.Unlock()
	go s.read(p, out)
	ictx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// The page has a Stop for each background task (stop_task), so a Stop
	// of the turn need not end them.
	resp, err := s.control(ictx, map[string]any{"subtype": "initialize", "perTaskStopAffordance": true})
	if err != nil {
		p.stop()
		return err
	}
	s.noteCommandInfo(resp)
	return nil
}

// running is the live child, started again (resuming) if it exited.
func (s *session) running(ctx context.Context) (*proc, error) {
	s.mu.Lock()
	p := s.p
	s.mu.Unlock()
	select {
	case <-p.exited:
	default:
		return p, nil
	}
	if err := s.launch(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p, nil
}

func (s *session) close() {
	s.mu.Lock()
	p := s.p
	s.mu.Unlock()
	if p != nil {
		p.stop()
	}
}

// stop closes the child's stdin, which ends it, and kills it if it lingers.
func (p *proc) stop() {
	_ = p.stdin.Close()
	select {
	case <-p.exited:
	case <-time.After(3 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
}

// send writes one stream-json line to the child.
func (p *proc) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.wmu.Lock()
	defer p.wmu.Unlock()
	_, err = p.stdin.Write(append(b, '\n'))
	return err
}

// exitError says why the child is gone, with the end of its stderr.
func (p *proc) exitError() error {
	msg := "claude exited"
	if p.err != nil {
		msg += ": " + p.err.Error()
	}
	if t := strings.TrimSpace(p.stderr.String()); t != "" {
		msg += "\n" + t
	}
	if acp.AccountRefusal(msg) {
		return acp.AccountError(msg)
	}
	return &acp.RPCError{Code: acp.CodeInternal, Message: msg}
}

// control sends a control_request and waits for its control_response.
func (s *session) control(ctx context.Context, req map[string]any) (json.RawMessage, error) {
	s.mu.Lock()
	s.nextReq++
	id := fmt.Sprintf("paddock-%d", s.nextReq)
	ch := make(chan controlReply, 1)
	s.pending[id] = ch
	p := s.p
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	if err := p.send(map[string]any{"type": "control_request", "request_id": id, "request": req}); err != nil {
		select {
		case <-p.exited:
			return nil, p.exitError()
		default:
			return nil, err
		}
	}
	select {
	case r := <-ch:
		return r.resp, r.err
	case <-p.exited:
		return nil, p.exitError()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// reply answers a control_request from the child.
func (p *proc) reply(id string, resp any, err error) {
	r := map[string]any{"subtype": "success", "request_id": id, "response": resp}
	if err != nil {
		r = map[string]any{"subtype": "error", "request_id": id, "error": err.Error()}
	}
	_ = p.send(map[string]any{"type": "control_response", "response": r})
}

// line is a stream-json line from the child; which fields are set depends
// on its type.
type line struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	Parent    *string         `json:"parent_tool_use_id"`
	RequestID string          `json:"request_id"`
	Request   json.RawMessage `json:"request"`
	Response  json.RawMessage `json:"response"`
	Message   json.RawMessage `json:"message"`
	Event     json.RawMessage `json:"event"`
	raw       []byte          // the line as it came

	// system
	Model          string   `json:"model"`
	PermissionMode string   `json:"permissionMode"`
	SlashCommands  []string `json:"slash_commands"`
	Skills         []string `json:"skills"`
	// system/api_retry
	Attempt      int             `json:"attempt"`
	MaxRetries   int             `json:"max_retries"`
	RetryDelayMS int64           `json:"retry_delay_ms"`
	ErrorStatus  int             `json:"error_status"`
	Error        json.RawMessage `json:"error"`
	// system/status, system/compact_boundary
	Status          *string `json:"status"`
	CompactMetadata struct {
		Trigger   string `json:"trigger"`
		PreTokens int64  `json:"pre_tokens"`
	} `json:"compact_metadata"`
	// rate_limit_event
	RateLimit *rateLimitInfo `json:"rate_limit_info"`
	ResetsAt  float64        `json:"resetsAt"`
	Used      float64        `json:"utilization"`
	Limit     string         `json:"rateLimitType"`

	// result
	IsError    bool     `json:"is_error"`
	StopReason string   `json:"stop_reason"`
	Result     string   `json:"result"`
	Errors     []string `json:"errors"`
	Cost       *float64 `json:"total_cost_usd"`
	Usage      *struct {
		Input         int64 `json:"input_tokens"`
		Output        int64 `json:"output_tokens"`
		CacheRead     int64 `json:"cache_read_input_tokens"`
		CacheCreation int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	// Queued counts the user's messages Claude Code still holds when it
	// ends a turn: it goes on to answer them without further input.
	Queued     int `json:"queued_turn_count"`
	ModelUsage map[string]struct {
		ContextWindow int64 `json:"contextWindow"`
	} `json:"modelUsage"`
}

// read handles the child's output until it ends, then reaps the child.
func (s *session) read(p *proc, out io.Reader) {
	br := bufio.NewReaderSize(out, 1<<20)
	for {
		b, err := br.ReadBytes('\n')
		if len(strings.TrimSpace(string(b))) > 0 {
			var l line
			if json.Unmarshal(b, &l) == nil {
				l.raw = b
				s.handle(p, &l)
			}
		}
		if err != nil {
			break
		}
	}
	p.err = p.cmd.Wait()
	close(p.exited)
	s.mu.Lock()
	for _, cancel := range s.perms {
		cancel()
	}
	s.mu.Unlock()
	s.tasksGone()
}

func (s *session) handle(p *proc, l *line) {
	parent := ""
	if l.Parent != nil {
		parent = *l.Parent
	}
	switch l.Type {
	case "control_response":
		var r struct {
			Subtype   string          `json:"subtype"`
			RequestID string          `json:"request_id"`
			Response  json.RawMessage `json:"response"`
			Error     string          `json:"error"`
		}
		_ = json.Unmarshal(l.Response, &r)
		s.mu.Lock()
		ch := s.pending[r.RequestID]
		s.mu.Unlock()
		if ch != nil {
			rep := controlReply{resp: r.Response}
			if r.Subtype == "error" {
				rep.err = &acp.RPCError{Code: acp.CodeInternal, Message: "claude: " + r.Error}
			}
			ch <- rep
		}
	case "control_request":
		var head struct {
			Subtype string `json:"subtype"`
		}
		_ = json.Unmarshal(l.Request, &head)
		if head.Subtype == "can_use_tool" {
			go s.canUseTool(p, l.RequestID, l.Request)
		} else {
			p.reply(l.RequestID, nil, fmt.Errorf("unsupported control request %q", head.Subtype))
		}
	case "control_cancel_request":
		s.mu.Lock()
		if cancel := s.perms[l.RequestID]; cancel != nil {
			s.dropped[l.RequestID] = true
			cancel()
		}
		s.mu.Unlock()
	case "system":
		if l.Subtype == "init" && l.Model != "" {
			s.mu.Lock()
			s.modelID = l.Model
			s.mu.Unlock()
		}
		if l.Subtype == "init" {
			s.commandsChanged(append(l.SlashCommands, l.Skills...))
		}
		if l.PermissionMode != "" {
			s.modeChanged(l.PermissionMode)
		}
		s.system(l)
	case "rate_limit_event":
		info := l.RateLimit
		if info == nil { // the fields at the top level
			info = &rateLimitInfo{ResetsAt: l.ResetsAt, Utilization: l.Used, Type: l.Limit}
			if l.Status != nil {
				info.Status = *l.Status
			}
		}
		s.rateLimited(*info)
	case "stream_event":
		s.streamEvent(parent, l.Event)
	case "assistant":
		if parent == "" && s.apiError(l) {
			break
		}
		s.assistant(parent, l.Message)
	case "user":
		s.user(parent, l.Message)
	case "result":
		s.result(l)
	}
}

// system maps what Claude tells about itself besides the conversation:
// a request it retries is a notice, compacting the context a
// compaction_update (started with the status, completed with the
// boundary that carries the tokens before).
func (s *session) system(l *line) {
	switch l.Subtype {
	case "api_retry":
		parts := []string{fmt.Sprintf("attempt %d", l.Attempt)}
		if l.MaxRetries > 0 {
			parts[0] += fmt.Sprintf(" of %d", l.MaxRetries)
		}
		if l.RetryDelayMS > 0 {
			parts = append(parts, "in "+(time.Duration(l.RetryDelayMS)*time.Millisecond).Round(100*time.Millisecond).String())
		}
		var msg string
		if json.Unmarshal(l.Error, &msg) != nil && len(l.Error) > 0 && string(l.Error) != "null" {
			msg = string(l.Error)
		}
		if msg == "" && l.ErrorStatus > 0 {
			msg = fmt.Sprintf("HTTP %d", l.ErrorStatus)
		}
		if msg != "" {
			parts = append(parts, msg)
		}
		s.notice("warning", "Retrying the request", strings.Join(parts, " · "))
	case "status":
		on := l.Status != nil && *l.Status == "compacting"
		s.mu.Lock()
		was := s.compacting
		s.compacting = on
		s.mu.Unlock()
		switch {
		case on && !was:
			s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateCompaction, "status": "started"})
		case was && !on: // over without a boundary
			s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateCompaction, "status": "completed"})
		}
	case "task_started", "task_updated", "task_progress", "task_notification", "background_tasks_changed":
		s.taskEvent(l.Subtype, l.raw)
	case "compact_boundary":
		s.mu.Lock()
		s.compacting = false
		// The context the last reply used is gone; how much is left Claude
		// tells with its next reply, so the result does not tell the old.
		s.haveUsage = false
		s.mu.Unlock()
		u := map[string]any{"sessionUpdate": acp.UpdateCompaction, "status": "completed"}
		if m := l.CompactMetadata; m.PreTokens > 0 || m.Trigger != "" {
			u["trigger"] = m.Trigger
			u["tokensBefore"] = m.PreTokens
		}
		s.a.update(s.id, u)
	}
}

// apiError takes an assistant line that is Claude Code's own message for
// a request the API refused (its "error" says the kind: rate_limit when
// the sign-in's allowance is used up, authentication_failed when it is
// gone…) as the running turn's error, so the turn ends as an error
// whether or not the result is marked one; it is then not told as the
// agent's words. False when the line is no such message, or no turn runs.
func (s *session) apiError(l *line) bool {
	var kind string
	if json.Unmarshal(l.Error, &kind) != nil || kind == "" {
		return false
	}
	var m struct {
		Content []block `json:"content"`
	}
	_ = json.Unmarshal(l.Message, &m)
	var text []string
	for _, b := range m.Content {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			text = append(text, strings.TrimSpace(b.Text))
		}
	}
	msg := strings.Join(text, "\n")
	if msg == "" {
		msg = "claude: " + kind
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn == nil {
		return false
	}
	s.turn.apiError = msg
	return true
}

// rateLimitInfo is a rate_limit_event's: Status is allowed,
// allowed_warning or rejected.
type rateLimitInfo struct {
	Status      string  `json:"status"`
	ResetsAt    float64 `json:"resetsAt"` // Unix seconds
	Utilization float64 `json:"utilization"`
	Type        string  `json:"rateLimitType"`
}

// rateLimited tells a rate limit that is near or reached as a notice,
// once per state.
func (s *session) rateLimited(r rateLimitInfo) {
	key := fmt.Sprintf("%s %s %.0f", r.Status, r.Type, r.ResetsAt)
	s.mu.Lock()
	same := s.rateLimit == key
	s.rateLimit = key
	s.mu.Unlock()
	if same || (r.Status != "allowed_warning" && r.Status != "rejected") {
		return
	}
	var parts []string
	if u := r.Utilization; u > 0 {
		if u <= 1 {
			u *= 100
		}
		if w := limitWindow(r.Type); w != "" {
			parts = append(parts, fmt.Sprintf("%.0f%% of the %s limit used", u, w))
		} else {
			parts = append(parts, fmt.Sprintf("%.0f%% used", u))
		}
	}
	if r.ResetsAt > 0 {
		parts = append(parts, "resets "+resetText(time.Unix(int64(r.ResetsAt), 0)))
	}
	if r.Status == "rejected" {
		s.notice("error", "Rate limit reached", strings.Join(parts, " · "))
	} else {
		s.notice("warning", "Rate limit warning", strings.Join(parts, " · "))
	}
}

// limitWindow names a rate limit by its rateLimitType: "5h", "weekly".
func limitWindow(typ string) string {
	switch typ {
	case "five_hour":
		return "5h"
	case "seven_day":
		return "weekly"
	}
	return strings.ReplaceAll(typ, "_", " ")
}

// resetText is when a limit resets: the time, with the day when it is
// not within a day.
func resetText(t time.Time) string {
	t = t.Local()
	if d := time.Until(t); d < 0 || d > 24*time.Hour {
		return t.Format("Jan 2 15:04")
	}
	return t.Format("15:04")
}

// notice sends an ACP notice: something to tell the user that is not
// part of the conversation.
func (s *session) notice(severity, title, description string) {
	u := map[string]any{"sessionUpdate": acp.UpdateNotice, "severity": severity, "title": title}
	if description != "" {
		u["description"] = description
	}
	s.a.update(s.id, u)
}

// prompt runs a turn: the prompt goes to Claude as a user message, and the
// turn ends with Claude's result.
func (s *session) prompt(ctx context.Context, blocks []acp.ContentBlock) (any, error) {
	p, err := s.running(ctx)
	if err != nil {
		return nil, err
	}
	t := &turn{done: make(chan turnEnd, 1), ended: make(chan struct{})}
	s.mu.Lock()
	if s.turn != nil {
		s.mu.Unlock()
		return nil, &acp.RPCError{Code: acp.CodeInvalidRequest, Message: "a prompt is already running"}
	}
	s.turn = t
	s.prompted = true
	s.mu.Unlock()
	msg := map[string]any{"type": "user", "session_id": s.id, "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": claudeContent(blocks)}}
	if err := p.send(msg); err != nil {
		s.finish(t, turnEnd{err: err})
	}
	end := func(e turnEnd) (any, error) {
		if e.err != nil {
			return nil, e.err
		}
		return acp.PromptResponse{StopReason: e.stop, Usage: e.usage}, nil
	}
	select {
	case e := <-t.done:
		return end(e)
	case <-p.exited:
		select {
		case e := <-t.done:
			return end(e)
		default:
		}
		err := p.exitError()
		s.finish(t, turnEnd{err: err})
		return nil, err
	case <-ctx.Done():
		s.cancel()
		return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
	}
}

// steer writes a message into the running turn: Claude Code reads a user
// message of priority "next" once the tool calls it is running finish,
// and answers it in the same turn. Without a turn to steer nothing is
// written and the client is told to prompt.
func (s *session) steer(blocks []acp.ContentBlock) acp.SteeringResponse {
	idle := acp.SteeringResponse{Outcome: acp.SteerPromptRequired, Reason: "noRunningTurn"}
	s.mu.Lock()
	t, p := s.turn, s.p
	if t == nil || t.cancelled || t.finished {
		s.mu.Unlock()
		return idle
	}
	t.steered++
	s.mu.Unlock()
	// The origin says a person typed it: Claude Code then counts it in a
	// result's queued_turn_count, which is how result knows the turn goes on.
	msg := map[string]any{"type": "user", "session_id": s.id, "parent_tool_use_id": nil,
		"priority": "next", "origin": map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": claudeContent(blocks)}}
	if err := p.send(msg); err != nil {
		s.mu.Lock()
		t.steered--
		s.mu.Unlock()
		return idle
	}
	return acp.SteeringResponse{Outcome: acp.SteerInjected}
}

// finish ends turn t, if it is still the running one.
func (s *session) finish(t *turn, e turnEnd) {
	s.mu.Lock()
	if t.finished {
		s.mu.Unlock()
		return
	}
	t.finished = true
	if s.turn == t {
		s.turn = nil
	}
	s.mu.Unlock()
	t.done <- e
	close(t.ended)
}

// cancel interrupts the running turn: permission prompts are withdrawn and
// Claude is told to stop; the turn ends cancelled with Claude's result (or
// after the grace period without one).
func (s *session) cancel() {
	s.mu.Lock()
	t := s.turn
	if t == nil || t.cancelled {
		s.mu.Unlock()
		return
	}
	t.cancelled = true
	for _, c := range s.perms {
		c()
	}
	s.mu.Unlock()
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), s.a.opts.grace())
		defer stop()
		_, _ = s.control(ctx, map[string]any{"subtype": "interrupt"})
		select {
		case <-t.ended:
		case <-ctx.Done():
			s.mu.Lock()
			still := t.cancelled // not if Claude went on to a steered message
			s.mu.Unlock()
			if still {
				s.finish(t, turnEnd{stop: acp.StopCancelled})
			}
		}
	}()
}

// result ends the turn with Claude's result message.
func (s *session) result(l *line) {
	s.mu.Lock()
	t := s.turn
	if w := s.windowFor(l); w > 0 {
		s.window = w
	}
	used, size, have := s.used, s.window, s.haveUsage
	s.mu.Unlock()
	if size == 0 {
		size = defaultWindow
	}
	if have {
		u := map[string]any{"sessionUpdate": acp.UpdateUsage, "used": used, "size": size}
		if l.Cost != nil {
			u["cost"] = map[string]any{"amount": *l.Cost, "currency": "USD"}
		}
		s.a.update(s.id, u)
	}
	if t == nil {
		return
	}
	s.mu.Lock()
	// A steered message Claude had not read when its turn ended (or was
	// interrupted) starts another at once: the prompt goes on with it,
	// and a later Stop interrupts that one.
	if t.steered > 0 && l.Queued > 0 {
		t.cancelled = false
		s.mu.Unlock()
		return
	}
	cancelled, said, apiErr := t.cancelled, t.said, t.apiError
	s.mu.Unlock()
	e := turnEnd{stop: acp.StopEndTurn}
	// The result's usage is this turn's alone (all its requests);
	// total_cost_usd, sent above, is the session's so far, resumes included.
	if u := l.Usage; u != nil {
		e.usage = &acp.PromptUsage{InputTokens: u.Input, OutputTokens: u.Output, CachedReadTokens: u.CacheRead, CachedWriteTokens: u.CacheCreation,
			TotalTokens: u.Input + u.Output + u.CacheRead + u.CacheCreation}
	}
	refusal := ""
	for _, t := range append([]string{l.Result, apiErr}, l.Errors...) {
		if acp.AccountRefusal(t) {
			refusal = t
		}
	}
	switch {
	case cancelled:
		e.stop = acp.StopCancelled
	case refusal != "":
		// Claude Code would not send the turn: the conversation began on
		// another sign-in. Told as its own kind, so the prompt is kept and
		// the ways out offered, whether or not the result says is_error.
		e.err = acp.AccountError(refusal)
	case l.Subtype == "error_max_turns":
		e.stop = acp.StopMaxTurnRequests
	case apiErr != "":
		msg := apiErr
		if l.IsError && l.Result != "" {
			msg = l.Result
		}
		e.err = &acp.RPCError{Code: acp.CodeInternal, Message: msg}
	case l.IsError || (l.Subtype != "" && l.Subtype != "success"):
		msg := strings.Join(l.Errors, "; ")
		if msg == "" {
			msg = l.Result
		}
		if msg == "" {
			msg = "claude: " + l.Subtype
		}
		e.err = &acp.RPCError{Code: acp.CodeInternal, Message: msg}
	case l.StopReason == "max_tokens":
		e.stop = acp.StopMaxTokens
	case l.StopReason == "refusal":
		e.stop = acp.StopRefusal
	default:
		// A turn that streamed nothing (a slash command's output, say) shows
		// its result text.
		if !said && l.Result != "" {
			s.text(acp.UpdateAgentMessage, l.Result)
		}
	}
	s.finish(t, e)
}

// windowFor is the context window the result reports for the model in
// use. Callers hold s.mu.
func (s *session) windowFor(l *line) int64 {
	if u, ok := l.ModelUsage[s.modelID]; ok && u.ContextWindow > 0 {
		return u.ContextWindow
	}
	for k, u := range l.ModelUsage {
		if u.ContextWindow > 0 && (s.modelID == "" || strings.HasPrefix(s.modelID, k) || strings.HasPrefix(k, s.modelID)) {
			return u.ContextWindow
		}
	}
	return 0
}

// text sends a message or thought chunk.
func (s *session) text(kind, text string) {
	if text == "" {
		return
	}
	u := map[string]any{"sessionUpdate": kind, "content": acp.TextBlock(text)}
	if kind == acp.UpdateAgentMessage {
		s.mu.Lock()
		if s.turn != nil {
			s.turn.said = true
		}
		// Which of Claude's messages the text is of: two in a row are two
		// paragraphs, and one goes on after what came in between.
		if s.streamMsg != "" {
			u["_meta"] = map[string]any{"paddock": map[string]any{"message": s.streamMsg}}
		}
		s.mu.Unlock()
	}
	s.a.update(s.id, u)
}

// ---- modes and models ----

func (s *session) modes() []acp.SessionMode {
	m := []acp.SessionMode{
		{ID: modeDefault, Name: "Default", Description: "Ask before edits and commands"},
		{ID: modeEdits, Name: "Accept Edits", Description: "Edit files without asking"},
		{ID: modePlan, Name: "Plan Mode", Description: "Plan without changing anything"},
		{ID: modeAuto, Name: "Auto", Description: "Claude Code decides what is safe to run without asking"},
	}
	if canBypass() {
		m = append(m, acp.SessionMode{ID: modeBypass, Name: "Bypass Permissions", Description: "Never ask"})
	}
	return m
}

func (s *session) knownMode(id string) bool {
	for _, m := range s.modes() {
		if m.ID == id {
			return true
		}
	}
	return false
}

func (s *session) modeState() *acp.SessionModeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &acp.SessionModeState{CurrentModeID: s.mode, AvailableModes: s.modes()}
}

// setMode switches Claude's permission mode.
func (s *session) setMode(ctx context.Context, id string) error {
	if !s.knownMode(id) {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "unknown mode " + id}
	}
	if _, err := s.running(ctx); err != nil {
		return err
	}
	resp, err := s.control(ctx, map[string]any{"subtype": "set_permission_mode", "mode": id})
	if err != nil {
		return err
	}
	var r struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(resp, &r)
	if r.Mode == "" {
		r.Mode = id
	}
	s.modeChanged(r.Mode)
	return nil
}

// modeChanged records Claude's mode and tells the client when it moved.
func (s *session) modeChanged(id string) {
	if !s.knownMode(id) {
		return
	}
	s.mu.Lock()
	same := s.mode == id
	s.mode = id
	s.mu.Unlock()
	if !same {
		s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateCurrentMode, "currentModeId": id})
	}
}

// noteCommandInfo keeps the descriptions of the commands in Claude Code's
// initialize reply ({"commands": [{name, description}]}).
func (s *session) noteCommandInfo(resp json.RawMessage) {
	var r struct {
		Commands []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"commands"`
		Models []claudeModel `json:"models"`
	}
	if json.Unmarshal(resp, &r) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(r.Models) > 0 {
		s.catalog = r.Models
	}
	for _, c := range r.Commands {
		if c.Description != "" {
			if s.cmdInfo == nil {
				s.cmdInfo = map[string]string{}
			}
			s.cmdInfo[strings.TrimPrefix(c.Name, "/")] = c.Description
		}
	}
}

// commandsChanged announces the slash commands and skills the init message
// lists as available_commands_update, which fills the "/" menu; the
// description is there when Claude Code gave one.
func (s *session) commandsChanged(names []string) {
	var list []string
	seen := map[string]bool{}
	for _, n := range names {
		if n = strings.TrimPrefix(n, "/"); n != "" && !seen[n] {
			seen[n] = true
			list = append(list, n)
		}
	}
	s.mu.Lock()
	if len(list) == 0 || slices.Equal(list, s.commands) {
		s.mu.Unlock()
		return
	}
	s.commands = list
	cmds := make([]acp.AvailableCommand, len(list))
	for i, n := range list {
		cmds[i] = acp.AvailableCommand{Name: n, Description: s.cmdInfo[n]}
	}
	s.mu.Unlock()
	s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateCommands, "availableCommands": cmds})
}

// models are Claude Code's model aliases.
var models = []acp.ConfigValue{
	{Value: "default", Name: "Default (recommended)"},
	{Value: "opus", Name: "Opus"},
	{Value: "sonnet", Name: "Sonnet"},
	{Value: "haiku", Name: "Haiku"},
}

// efforts are --effort's levels; "default" passes none.
var efforts = []acp.ConfigValue{
	{Value: "default", Name: "Default"},
	{Value: "low", Name: "Low"},
	{Value: "medium", Name: "Medium"},
	{Value: "high", Name: "High"},
	{Value: "xhigh", Name: "Extra high"},
	{Value: "max", Name: "Max"},
}

func validEffort(v string) bool {
	for _, e := range efforts {
		if e.Value == v && v != "default" {
			return true
		}
	}
	return false
}

// claudeModel is a model of initialize's reply: the models Claude Code
// offers this account, and the efforts each takes.
type claudeModel struct {
	Value          string   `json:"value"`
	Resolved       string   `json:"resolvedModel"`
	Name           string   `json:"displayName"`
	SupportsEffort bool     `json:"supportsEffort"`
	Efforts        []string `json:"supportedEffortLevels"`
}

// The model and effort options: the models Claude Code listed (the
// aliases when it listed none), and the efforts of the current model;
// no effort option for a model Claude Code says takes none.
func (s *session) configOptions() []acp.ConfigOption {
	s.mu.Lock()
	model, effort, catalog := s.model, s.effort, s.catalog
	s.mu.Unlock()
	if effort == "" {
		effort = "default"
	}
	cur, _ := json.Marshal(model)
	eff, _ := json.Marshal(effort)
	list, levels := models, efforts
	if len(catalog) > 0 {
		list = nil
		for _, m := range catalog {
			name := m.Name
			if name == "" {
				name = m.Value
			}
			list = append(list, acp.ConfigValue{Value: m.Value, Name: name})
		}
		for _, m := range catalog {
			if m.Value != model && (m.Resolved != model || model == "") {
				continue
			}
			levels = nil
			if m.SupportsEffort {
				levels = []acp.ConfigValue{efforts[0]}
				for _, e := range efforts[1:] {
					if slices.Contains(m.Efforts, e.Value) {
						levels = append(levels, e)
					}
				}
			}
			break
		}
	}
	// A model given by its full name is a choice too, so it shows.
	known := false
	for _, m := range list {
		known = known || m.Value == model
	}
	if !known {
		list = append(append([]acp.ConfigValue(nil), list...), acp.ConfigValue{Value: model, Name: model})
	}
	out := []acp.ConfigOption{{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cur, Options: list}}
	if len(levels) > 1 {
		out = append(out, acp.ConfigOption{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: eff, Options: levels})
	}
	return out
}

// setEffort changes the effort: a running claude takes it at once (the
// effortLevel of its flag settings, apply_flag_settings), and every later
// start takes it as --effort. A model without efforts leaves it unused.
func (s *session) setEffort(ctx context.Context, v string) error {
	if v != "default" && !validEffort(v) {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("unknown effort %q", v)}
	}
	var level any = v
	if v == "default" {
		v, level = "", nil // the flag layer's effort cleared: Claude Code's own
	}
	s.mu.Lock()
	p := s.p
	s.mu.Unlock()
	alive := p != nil
	if alive {
		select {
		case <-p.exited:
			alive = false
		default:
		}
	}
	if alive {
		if _, err := s.control(ctx, map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": level}}); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.effort = v
	s.mu.Unlock()
	return nil
}

// setModel switches the model (an alias or a full model id).
func (s *session) setModel(ctx context.Context, model string) error {
	if model == "" {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "model is required"}
	}
	if _, err := s.running(ctx); err != nil {
		return err
	}
	if _, err := s.control(ctx, map[string]any{"subtype": "set_model", "model": model}); err != nil {
		return err
	}
	s.mu.Lock()
	s.model = model
	s.mu.Unlock()
	return nil
}

// tailBuffer passes writes on and keeps the last few KB.
type tailBuffer struct {
	mu  sync.Mutex
	w   io.Writer
	buf []byte
}

const tailSize = 4096

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if n := len(t.buf); n > tailSize {
		t.buf = append([]byte(nil), t.buf[n-tailSize:]...)
	}
	t.mu.Unlock()
	if t.w != nil {
		_, _ = t.w.Write(p)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
