package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/claudetui"
	hideproc "paddock/internal/proc"
)

// Claude Code's permission modes, the session's ACP modes.
const (
	modeDefault = "default"
	modeEdits   = "acceptEdits"
	modePlan    = "plan"
	modeAuto    = "auto"
	modeBypass  = "bypassPermissions"
)

// sessionStateEnv asks Claude Code for its session_state_changed lines
// (idle, running, requires_action).
const sessionStateEnv = "CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS"

// defaultWindow is the context window assumed until a result names one.
const defaultWindow = 200000

// session is one ACP session: a claude child and the state that maps its
// messages to session updates.
type session struct {
	a   *agent
	id  string
	cwd string
	mcp []acp.McpServer
	// mcpDir holds mcpFile, the --mcp-config file (writeMCPConfig).
	mcpDir, mcpFile string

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
	// runMode is Launch.RunMode; tuiReplied: Save mode gave a reply since
	// the session started.
	runMode    string
	tuiReplied bool
	// effort is --effort for the next start of the child ("" leaves
	// Claude Code's own) and extra more arguments for every start.
	effort string
	extra  []string
	// catalog are the models initialize listed, with their efforts.
	catalog []claudeModel
	// caps are what the installed Claude Code has (caps.go), read at
	// each start.
	caps caps
	// fork is the conversation a new session copies (Launch.Fork), and
	// resumeAt the message it, or a loaded one, is cut after
	// (Launch.ResumeAt). Both hold until the first prompt: Claude Code
	// writes the new branch only then.
	fork, resumeAt string
	// prePlan is the mode the session was in before plan mode: an
	// approved plan goes back to it.
	prePlan string
	// seen is the uuid of the last line of the conversation this driver
	// handled, kept in seenFile for a catch-up (catchup.go).
	seen, seenFile string
	// catchUp are transcript rows written while Paddock was closed, told
	// after session/load returns (catchup.go).
	catchUpMu   sync.Mutex
	catchUp     [][]byte
	catchUpDone bool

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
	rateTold   string // the window last passed on (acp.UpdateRateLimits)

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
	done      bool   // its result came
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
	// unread are the uuids of steered messages Claude Code has not yet
	// said it took (with --replay-user-messages); sent are the uuids of
	// every user line of the turn, whose replays are not shown.
	unread, sent map[string]bool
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

// proc is a running claude child: a -p process, or the interactive
// mode's stand-in (tui).
type proc struct {
	stdin  io.WriteCloser
	wmu    sync.Mutex
	stderr *tailBuffer
	exited chan struct{} // closed once the child has exited and err is set
	err    error
	wait   func() error
	kill   func()
	tui    *tuiChild
	// temporary: a -p child that runs one turn Save mode couldn't; the
	// next prompt starts Save mode again
	temporary bool
	// replaced: another child takes over its turn (fallBack); swapFailed:
	// it couldn't start
	replaced, swapFailed bool
	// replay: started with --replay-user-messages
	replay bool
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
	c, fork, at := s.caps, s.fork, s.resumeAt
	s.mu.Unlock()
	if c.replay {
		args = append(args, "--replay-user-messages")
	}
	switch {
	case fork != "" && !resume:
		// A copy of conversation fork under the session's own id.
		args = append(args, "--resume", fork, "--fork-session", "--session-id", s.id)
	case resume:
		args = append(args, "--resume", s.id)
	default:
		args = append(args, "--session-id", s.id)
	}
	if at != "" && (resume || fork != "") {
		args = append(args, "--resume-session-at", at)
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
	if s.mcpFile != "" {
		args = append(args, "--mcp-config", s.mcpFile)
	}
	return args
}

// writeMCPConfig writes the session's MCP servers for --mcp-config to a
// file only this user can read, in a folder of the session's own, and
// keeps its path (mcpFile). On the command line, any user's ps showed the
// servers' env and headers, the bus token among them. It is written again
// at each start, so a file cleaned away (dropStaleMCP) costs nothing; the
// session's close removes it.
func (s *session) writeMCPConfig() error {
	if len(s.mcp) == 0 {
		return nil
	}
	s.mu.Lock()
	dir := s.mcpDir
	s.mu.Unlock()
	if dir == "" {
		dropStaleMCP()
		d, err := os.MkdirTemp("", mcpDirPrefix)
		if err != nil {
			return err
		}
		dir = d
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(f, []byte(mcpConfig(s.mcp)), 0o600); err != nil {
		return err
	}
	_ = os.Chmod(f, 0o600) // a file left from before keeps its mode
	s.mu.Lock()
	s.mcpDir, s.mcpFile = dir, f
	s.mu.Unlock()
	return nil
}

// dropMCPConfig removes the session's MCP config file and its folder.
func (s *session) dropMCPConfig() {
	s.mu.Lock()
	dir := s.mcpDir
	s.mcpDir, s.mcpFile = "", ""
	s.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

const mcpDirPrefix = "paddock-claude-mcp-"

// dropStaleMCP removes MCP config folders a driver that was killed left
// behind: those not written for a day. A live session's is written again
// at its next start, the only time Claude Code reads it.
func dropStaleMCP() {
	m, _ := filepath.Glob(filepath.Join(os.TempDir(), mcpDirPrefix+"*"))
	for _, d := range m {
		fi, err := os.Stat(filepath.Join(d, "mcp.json"))
		if err != nil {
			fi, err = os.Stat(d)
		}
		if err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(d)
		}
	}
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
	if err := s.writeMCPConfig(); err != nil {
		return fmt.Errorf("write the MCP config: %w", err)
	}
	env := s.env()
	c := capsOf(s.a.opts.bin(), s.a.opts.Args, env)
	s.mu.Lock()
	s.caps = c
	fork, at := s.fork, s.resumeAt
	s.mu.Unlock()
	if fork != "" && !c.fork {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "this Claude Code can't fork a conversation (no --fork-session)"}
	}
	if at != "" && !c.resumeAt {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "this Claude Code can't rewind a conversation (no --resume-session-at)"}
	}
	save, why := s.saveMode(env)
	if save {
		err := s.launchTUI(ctx, env)
		if err == nil {
			s.ran(claudetui.ModeInteractive, "")
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		why = whyTUIStart
		s.tuiFailed(why, err.Error())
	} else if why != "" {
		s.compatNotice(why)
	}
	if err := s.launchPrint(ctx, env); err != nil {
		return err
	}
	if why == "" {
		why = claudetui.WhyPrintChosen
	}
	s.ran(claudetui.ModePrint, why)
	return nil
}

// launchTUI starts the session's Claude Code in Save mode (tui.go).
func (s *session) launchTUI(ctx context.Context, env []string) error {
	s.mu.Lock()
	resume, dir := s.prompted, s.mcpDir
	s.mu.Unlock()
	if dir == "" {
		d, err := os.MkdirTemp("", mcpDirPrefix)
		if err != nil {
			return err
		}
		s.mu.Lock()
		s.mcpDir, dir = d, d
		s.mu.Unlock()
	}
	c, err := startTUI(ctx, s, s.a.opts.bin(), s.args(), env, dir, resume)
	if err != nil {
		return err
	}
	stderr := s.a.opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	p := &proc{stdin: c, stderr: &tailBuffer{w: stderr}, exited: make(chan struct{}), wait: c.Wait, kill: c.Kill, tui: c}
	s.mu.Lock()
	s.p = p
	s.mu.Unlock()
	go s.read(p, c.outR)
	go s.probeCommands(env)
	return nil
}

// launchPrint starts the session's Claude Code as -p (Compatible mode).
func (s *session) launchPrint(ctx context.Context, env []string) error {
	cmd := hideproc.Hide(exec.Command(s.a.opts.bin(), s.args()...))
	cmd.Dir = s.cwd
	// A sub-agent's text and thinking come with its tool calls when asked
	// for (documented as --forward-subagent-text; the variable does the
	// same, and a Claude Code without it ignores it where the flag would
	// be refused): they are its card's latest message.
	// Claude Code tells when it goes idle (session_state_changed), which
	// ends a turn that gets no result.
	cmd.Env = append(append([]string{}, env...), sessionStateEnv+"=1")
	stderr := s.a.opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	s.mu.Lock()
	replay := s.caps.replay
	s.mu.Unlock()
	p := &proc{stderr: &tailBuffer{w: stderr}, exited: make(chan struct{}), wait: cmd.Wait,
		kill: func() { _ = cmd.Process.Kill() }, replay: replay}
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

// running is the live child, started again (resuming) if it exited. A
// Save mode child a model or effort change waits on, and a -p child that
// ran one turn for Save mode, are ended first (no turn runs).
func (s *session) running(ctx context.Context) (*proc, error) {
	s.mu.Lock()
	p, idle := s.p, s.turn == nil
	s.mu.Unlock()
	if idle && (p.temporary || p.tui != nil && p.tui.stale.Load()) {
		p.stop()
	}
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
	s.dropMCPConfig()
}

// stop closes the child's stdin, which ends it, and kills it if it lingers.
func (p *proc) stop() {
	_ = p.stdin.Close()
	if p.tui != nil {
		p.kill() // closing its input doesn't end the interactive mode
	}
	select {
	case <-p.exited:
	case <-time.After(3 * time.Second):
		p.kill()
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
	UUID      string          `json:"uuid"`
	IsReplay  bool            `json:"isReplay"` // a user line read from stdin, sent back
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
	// system/session_state_changed: idle, running, requires_action
	State string `json:"state"`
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
	p.err = p.wait()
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
		switch head.Subtype {
		case "can_use_tool":
			go s.canUseTool(p, l.RequestID, l.Request)
		case "elicitation":
			go s.elicit(p, l.RequestID, l.Request)
		case "request_user_dialog":
			// settled as the dialog's default (elicit.go)
			p.reply(l.RequestID, map[string]any{}, nil)
		default:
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
		if l.Subtype == "session_state_changed" && l.State == "idle" && p.tui == nil {
			s.idle()
		}
		s.system(l)
	case fallbackLine:
		var f struct {
			Why  string          `json:"why"`
			Line json.RawMessage `json:"line"`
		}
		_ = json.Unmarshal(l.raw, &f)
		go s.fallBack(p, f.Why, f.Line)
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
		if parent == "" {
			s.saw(l.UUID)
		}
		if parent == "" && s.apiError(l) {
			break
		}
		s.assistant(parent, l.Message)
	case "user":
		if parent == "" {
			s.saw(l.UUID)
			if s.replayed(l) {
				break // the person's own message, already in the conversation
			}
		}
		s.user(parent, l.Message)
	case "result":
		s.result(p, l)
	}
}

// replayed takes a user line Claude Code sent back (--replay-user-messages):
// a steered message it names is no longer unread. True for a line that is
// such a replay, which is not shown again.
func (s *session) replayed(l *line) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	mine := false
	if t := s.turn; t != nil && l.UUID != "" {
		mine = t.sent[l.UUID]
		delete(t.unread, l.UUID)
	}
	return l.IsReplay || mine
}

// idle is Claude Code saying it is idle (session_state_changed): the turn
// is over, with or without a result. A result that came first already
// ended it. Steered messages still unread were dropped.
func (s *session) idle() {
	s.mu.Lock()
	t := s.turn
	if t == nil || t.finished {
		s.mu.Unlock()
		return
	}
	cancelled, apiErr := t.cancelled, t.apiError
	s.mu.Unlock()
	e := turnEnd{stop: acp.StopEndTurn}
	switch {
	case cancelled:
		e.stop = acp.StopCancelled
	case acp.AccountRefusal(apiErr):
		e.err = acp.AccountError(apiErr)
	case apiErr != "":
		e.err = &acp.RPCError{Code: acp.CodeInternal, Message: apiErr}
	}
	s.finish(t, e)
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
	case fallbackNotice:
		var f struct {
			Why string `json:"why"`
		}
		_ = json.Unmarshal(l.raw, &f)
		s.compatNotice(f.Why)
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
	s.tellLimit(r)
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
		parts = append(parts, "resets "+acp.ResetText(time.Unix(int64(r.ResetsAt), 0)))
	}
	if r.Status == "rejected" {
		s.notice("error", "Rate limit reached", strings.Join(parts, " · "))
	} else {
		s.notice("warning", "Rate limit warning", strings.Join(parts, " · "))
	}
}

// tellLimit passes a window Claude Code told on to Paddock (its fallback
// when the vendor's usage endpoint tells nothing), when it changed.
func (s *session) tellLimit(r rateLimitInfo) {
	if r.Type == "" || (r.Utilization <= 0 && r.Status != "rejected") {
		return
	}
	u := r.Utilization
	if u <= 1 {
		u *= 100
	}
	x := map[string]any{"name": r.Type, "usedPercent": u, "status": r.Status}
	switch {
	case r.Type == "five_hour":
		x["minutes"] = 300
	case strings.HasPrefix(r.Type, "seven_day"):
		x["minutes"] = 7 * 24 * 60
	}
	if r.ResetsAt > 0 {
		x["resetsAt"] = int64(r.ResetsAt)
	}
	key := fmt.Sprint(x)
	s.mu.Lock()
	same := s.rateTold == key
	s.rateTold = key
	s.mu.Unlock()
	if !same {
		s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateRateLimits, "limits": []any{x}})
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
	uuid := newUUID()
	t.sent = map[string]bool{uuid: true}
	t.unread = map[string]bool{}
	s.turn = t
	s.prompted = true
	// The new branch is written with this message: later starts resume
	// the session's own conversation.
	s.fork, s.resumeAt = "", ""
	s.mu.Unlock()
	msg := map[string]any{"type": "user", "uuid": uuid, "session_id": s.id, "parent_tool_use_id": nil,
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
	for {
		select {
		case e := <-t.done:
			return end(e)
		case <-p.exited:
			select {
			case e := <-t.done:
				return end(e)
			default:
			}
			if next := s.successor(p); next != nil {
				p = next // the turn goes on in the child that took it over
				continue
			}
			err := p.exitError()
			s.finish(t, turnEnd{err: err})
			return nil, err
		case <-ctx.Done():
			s.cancel()
			return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
		}
	}
}

// successor is the child that took over p's turn (fallBack), once it is
// started; nil when none did, or it couldn't start.
func (s *session) successor(p *proc) *proc {
	for by := time.Now().Add(2 * time.Minute); time.Now().Before(by); time.Sleep(50 * time.Millisecond) {
		s.mu.Lock()
		next, replaced, failed := s.p, p.replaced, p.swapFailed
		s.mu.Unlock()
		switch {
		case !replaced || failed:
			return nil
		case next != p:
			return next
		}
	}
	return nil
}

// fallBack runs the turn of user line, which Save mode couldn't take, as
// -p: the interactive child ends, a -p child resumes the conversation and
// is sent the line, and the next prompt starts Save mode again.
func (s *session) fallBack(old *proc, why string, line json.RawMessage) {
	if why != whyCommand {
		s.tuiFailed(why, "")
	} else {
		s.compatNotice(why)
	}
	s.mu.Lock()
	old.replaced = true
	s.mu.Unlock()
	old.stop()
	err := s.launchPrint(context.Background(), s.env())
	s.mu.Lock()
	t, p := s.turn, s.p
	old.swapFailed = err != nil
	s.mu.Unlock()
	if err == nil {
		p.temporary = true
		s.ran(claudetui.ModePrint, why)
		err = p.send(json.RawMessage(line))
	}
	if err != nil && t != nil {
		s.finish(t, turnEnd{err: err})
	}
}

// steer writes a message into the running turn. Claude Code reads a user
// message of priority "next" once the tool calls it is running finish,
// and answers it in the same turn. Priority "now" (SteerNow) ends the
// running step at once; Claude Code still waits on work in the
// foreground, so the main conversation's sub-agents and commands are
// moved to the background first (as Ctrl+B does). Save mode takes "now"
// as "next". Without a turn to steer nothing is written and the client
// is told to prompt.
func (s *session) steer(blocks []acp.ContentBlock, priority string) acp.SteeringResponse {
	idle := acp.SteeringResponse{Outcome: acp.SteerPromptRequired, Reason: "noRunningTurn"}
	s.mu.Lock()
	t, p := s.turn, s.p
	if t == nil || t.cancelled || t.finished {
		s.mu.Unlock()
		return idle
	}
	s.mu.Unlock()
	if priority != acp.SteerNow || p.tui != nil {
		priority = acp.SteerNext
	}
	if priority == acp.SteerNow {
		s.toBackground(p)
	}
	uuid := newUUID()
	s.mu.Lock()
	if t.cancelled || t.finished {
		s.mu.Unlock()
		return idle
	}
	t.steered++
	t.sent[uuid] = true
	if p.replay {
		t.unread[uuid] = true
	}
	s.mu.Unlock()
	// The origin says a person typed it: Claude Code then counts it in a
	// result's queued_turn_count, which is how result knows the turn goes
	// on when no replay tells it.
	msg := map[string]any{"type": "user", "uuid": uuid, "session_id": s.id, "parent_tool_use_id": nil,
		"priority": priority, "origin": map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": claudeContent(blocks)}}
	if err := p.send(msg); err != nil {
		s.mu.Lock()
		t.steered--
		delete(t.unread, uuid)
		s.mu.Unlock()
		return idle
	}
	return acp.SteeringResponse{Outcome: acp.SteerInjected}
}

// backgroundWait bounds each background_tasks request of a "now" steer,
// so an unanswered one still lets the message through.
const backgroundWait = 5 * time.Second

// toBackground asks Claude Code to move each sub-agent and command of the
// main conversation still running in the foreground to the background
// (control request background_tasks with its tool_use_id). A
// sub-agent's own commands stay with it: they would end with it.
func (s *session) toBackground(p *proc) {
	s.mu.Lock()
	var ids []string
	for id, t := range s.tools {
		if t.parent == "" && t.running && !t.done && foregroundTool(t) {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), backgroundWait)
			defer cancel()
			if _, err := s.control(ctx, map[string]any{"subtype": "background_tasks", "tool_use_id": id}); err != nil {
				fmt.Fprintf(s.stderr(), "claude: moving %s to the background: %v\n", id, err)
			}
		}()
	}
	wg.Wait()
}

// foregroundTool: a tool call that can run in the background and was not
// started there.
func foregroundTool(t *toolUse) bool {
	switch t.name {
	case "Task", "Agent", "Bash", "PowerShell":
	default:
		return false
	}
	var in struct {
		Background bool `json:"run_in_background"`
	}
	_ = json.Unmarshal(t.input, &in)
	return !in.Background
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
func (s *session) result(p *proc, l *line) {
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
	// and a later Stop interrupts that one. With replays, a steered
	// message not yet sent back is one Claude has not read; without, the
	// result's count of queued messages tells.
	goesOn := t.steered > 0 && l.Queued > 0
	if p.replay {
		goesOn = len(t.unread) > 0
	}
	if goesOn {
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
