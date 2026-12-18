// Package acp is a client for the Agent Client Protocol: it starts a coding
// agent (Claude Code through its ACP adapter, Codex, Gemini CLI, OpenCode,
// ...) as a child process and talks JSON-RPC 2.0 to it over stdio.
//
// The client sends prompts and receives session/update notifications; it
// serves the agent's requests for permission (through a pluggable
// Handler), for files (confined to the session's working directory) and
// for terminals (commands it runs with captured, size-limited output).
//
// Spec: https://agentclientprotocol.com (protocol version 1).
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/proc"
)

// Handler receives what the agent sends about its sessions.
type Handler interface {
	// SessionUpdate is called for every session/update, in order, on the
	// read loop: it must not block.
	SessionUpdate(n SessionNotification)
	// RequestPermission asks the user whether a tool call may run. ctx ends
	// when the turn is cancelled or the client closes; the client then
	// answers "cancelled" itself.
	RequestPermission(ctx context.Context, req RequestPermissionRequest) (PermissionOutcome, error)
}

// Elicitor is a Handler that can also ask the user structured questions
// (elicitation/create); the client then advertises elicitation support.
// ctx ends like a permission request's.
type Elicitor interface {
	Elicit(ctx context.Context, req ElicitationRequest) (ElicitationResponse, error)
	// ElicitationComplete reports that a url-mode elicitation finished.
	ElicitationComplete(n ElicitationComplete)
}

// WriteAsker is a Handler that may ask the person before the agent writes
// a file through the client (fs/write_text_file): for a program that
// writes without asking where it should ask. An error refuses the write.
type WriteAsker interface {
	AskWrite(ctx context.Context, req WriteTextFileRequest) error
}

// RuleChecker is a Handler that answers RuleCheckMethod: whether a rule
// of the client's refuses a tool call the agent is about to run without
// asking (its own mode allows it).
type RuleChecker interface {
	RuleCheck(ctx context.Context, req RuleCheckRequest) (RuleCheckResponse, error)
}

// TerminalWatcher is a Handler that also wants the output of the commands
// the agent runs in terminals (terminal/create) as it comes: out is what
// came since the last call, exit is set with the last one. Calls for one
// terminal come in order, off the read loop.
type TerminalWatcher interface {
	TerminalOutput(sessionID, terminalID, out string, exit *ExitStatus)
}

// Options says how to start an agent.
type Options struct {
	Command string
	Args    []string
	// Env is added to the inherited environment ("KEY=value").
	Env []string
	// Unset removes inherited variables by name.
	Unset []string
	// Dir is the process's working directory.
	Dir     string
	Handler Handler
	// Stderr receives the agent's stderr (its logs); nil discards it.
	Stderr     io.Writer
	ClientInfo Implementation
	Log        *slog.Logger
	// ReadOnly refuses the agent's fs/write_text_file (a side thread's).
	ReadOnly bool
}

// sessionState is what the client tracks per agent session.
type sessionState struct {
	root   string
	modes  *SessionModeState
	models *SessionModelState
	config []ConfigOption
	// cancel ends in-flight permission requests when the turn is cancelled.
	cancels map[int]context.CancelFunc
	nextC   int
	// prompting counts the prompts in flight; cancelled says the turn in
	// flight was cancelled: a permission request or question the agent
	// sends after that (it was already on its way) is answered cancelled
	// at once, where it used to wait for a person and hold the turn open.
	prompting int
	cancelled bool
}

// Client is a running agent.
type Client struct {
	opts Options
	cmd  *exec.Cmd
	job  *proc.Job
	conn *Conn
	log  *slog.Logger
	term terminals
	exit chan struct{}

	mu       sync.Mutex
	init     *InitializeResponse
	sessions map[string]*sessionState
	closed   bool
}

// Start launches the agent process. It does not initialize; call
// Initialize next.
func Start(opts Options) (*Client, error) {
	if opts.Handler == nil {
		return nil, errors.New("acp: no handler")
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	cmd := proc.Hide(exec.Command(opts.Command, opts.Args...))
	cmd.Dir = opts.Dir
	cmd.Env = append(environ(opts.Unset), opts.Env...)
	cmd.Stderr = opts.Stderr
	setGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", opts.Command, err)
	}
	c := &Client{opts: opts, cmd: cmd, job: proc.TrackProcess(cmd.Process.Pid), log: opts.Log, sessions: map[string]*sessionState{}, exit: make(chan struct{})}
	if w, ok := opts.Handler.(TerminalWatcher); ok {
		c.term.watch = w.TerminalOutput
	}
	started := time.Now()
	c.log.Debug("agent process started", "pid", cmd.Process.Pid, "command", filepath.Base(opts.Command), "args", logArgs(opts.Args), "env", envNames(opts.Env))
	c.conn = NewConn(stdout, stdin, Handlers{Request: c.timedServe, Notify: c.notify})
	go func() {
		<-c.conn.Done()
		_ = stdin.Close()
		_ = cmd.Wait()
		_ = c.job.Close()
		c.log.Debug("agent process ended", "pid", cmd.Process.Pid, "state", cmd.ProcessState.String(), "ran", time.Since(started).Round(time.Millisecond))
		c.term.closeAll()
		close(c.exit)
	}()
	return c, nil
}

// stopGroup uses the tracked Windows job when available, or the system's
// process group signal or tree fallback.
func stopGroup(cmd *exec.Cmd, job *proc.Job, stop func(*exec.Cmd)) {
	if job != nil {
		job.KillProcess(cmd.Process)
		return
	}
	stop(cmd)
}

// Done is closed when the agent process has exited.
func (c *Client) Done() <-chan struct{} { return c.exit }

// ExitErr describes how the agent process ended (after Done).
func (c *Client) ExitErr() error {
	<-c.exit
	if c.cmd.ProcessState != nil && !c.cmd.ProcessState.Success() {
		return fmt.Errorf("agent exited: %s", c.cmd.ProcessState)
	}
	return nil
}

// Exited reports whether the agent process has ended.
func (c *Client) Exited() bool {
	select {
	case <-c.exit:
		return true
	default:
		return false
	}
}

// ExitCode is the agent process's exit code (after Done); -1 when it did
// not exit by itself (killed by a signal) or has not been waited for.
func (c *Client) ExitCode() int {
	<-c.exit
	if c.cmd.ProcessState == nil {
		return -1
	}
	return c.cmd.ProcessState.ExitCode()
}

// Close stops the agent: SIGTERM to its process group, SIGKILL after a
// grace period.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		<-c.exit
		return nil
	}
	c.closed = true
	for _, s := range c.sessions {
		for _, cancel := range s.cancels {
			cancel()
		}
	}
	c.mu.Unlock()
	select {
	case <-c.exit:
		return nil
	default:
	}
	stopGroup(c.cmd, c.job, termGroup)
	select {
	case <-c.exit:
	case <-time.After(3 * time.Second):
		stopGroup(c.cmd, c.job, killGroup)
		<-c.exit
	}
	return nil
}

// Info is the initialize response (nil before Initialize).
func (c *Client) Info() *InitializeResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.init
}

// Initialize negotiates the protocol, advertising file and terminal
// support, boolean config options and notices.
func (c *Client) Initialize(ctx context.Context) (*InitializeResponse, error) {
	info := c.opts.ClientInfo
	if info.Name == "" {
		info = Implementation{Name: "paddock", Title: "Paddock"}
	}
	// ACP requires a version: Qwen Code 0.29 and Hermes 1.0 refuse
	// initialize without one.
	if info.Version == "" {
		info.Version = "0"
	}
	req := InitializeRequest{
		ProtocolVersion: ProtocolVersion,
		ClientCapabilities: ClientCapabilities{FS: FileSystemCapabilities{ReadTextFile: true, WriteTextFile: true}, Terminal: true,
			Session: &ClientSessionCapabilities{ConfigOptions: &ConfigOptionsCapabilities{Boolean: &struct{}{}}, Notices: &struct{}{}}},
		ClientInfo: &info,
	}
	if _, ok := c.opts.Handler.(Elicitor); ok {
		req.ClientCapabilities.Elicitation = &ElicitationCapabilities{Form: &struct{}{}, URL: &struct{}{}}
	}
	var res InitializeResponse
	if err := c.call(ctx, "initialize", req, &res); err != nil {
		return nil, err
	}
	if res.ProtocolVersion != ProtocolVersion {
		c.log.Warn("agent speaks another ACP version", "version", res.ProtocolVersion)
	}
	c.mu.Lock()
	c.init = &res
	c.mu.Unlock()
	return &res, nil
}

// Authenticate signs in with one of the agent's auth methods.
func (c *Client) Authenticate(ctx context.Context, methodID string) error {
	return c.call(ctx, "authenticate", AuthenticateRequest{MethodID: methodID}, nil)
}

// NewSession opens a session rooted at cwd (which must be absolute).
func (c *Client) NewSession(ctx context.Context, req NewSessionRequest) (*NewSessionResponse, error) {
	if req.McpServers == nil {
		req.McpServers = []McpServer{}
	}
	var res NewSessionResponse
	if err := c.call(ctx, "session/new", req, &res); err != nil {
		return nil, err
	}
	c.track(res.SessionID, req.Cwd, res.Modes, res.Models, res.ConfigOptions)
	return &res, nil
}

// CanLoad reports whether the agent can resume sessions with LoadSession.
func (c *Client) CanLoad() bool {
	i := c.Info()
	return i != nil && i.AgentCapabilities.LoadSession
}

// LoadSession resumes a session. The agent replays its history as
// session/update notifications before this returns.
func (c *Client) LoadSession(ctx context.Context, req LoadSessionRequest) (*LoadSessionResponse, error) {
	if req.McpServers == nil {
		req.McpServers = []McpServer{}
	}
	// Track first: replayed updates and requests may arrive before the
	// response.
	c.track(req.SessionID, req.Cwd, nil, nil, nil)
	var res LoadSessionResponse
	if err := c.call(ctx, "session/load", req, &res); err != nil {
		return nil, err
	}
	c.track(req.SessionID, req.Cwd, res.Modes, res.Models, res.ConfigOptions)
	return &res, nil
}

func (c *Client) track(id, root string, modes *SessionModeState, models *SessionModelState, cfg []ConfigOption) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sessions[id]
	if s == nil {
		s = &sessionState{cancels: map[int]context.CancelFunc{}}
		c.sessions[id] = s
	}
	s.root = root
	if modes != nil {
		s.modes = modes
	}
	if models != nil {
		s.models = models
	}
	if cfg != nil {
		s.config = cfg
	}
}

// Prompt runs one turn and returns when the agent ends it. Updates arrive
// through the Handler before Prompt returns. To stop a turn early call
// Cancel, or end ctx; the turn then ends with StopCancelled. Ending ctx
// stops it wherever it is: before the prompt is sent it is not sent at
// all, and after, the agent is told once the prompt is out (an agent
// ignores a cancel that comes ahead of its prompt, and the turn then ran
// on: a Stop pressed while the turn was starting was lost).
func (c *Client) Prompt(ctx context.Context, sessionID string, blocks []ContentBlock) (*PromptResponse, error) {
	c.mu.Lock()
	if s := c.sessions[sessionID]; s != nil {
		if s.prompting == 0 {
			s.cancelled = false
		}
		s.prompting++
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if s := c.sessions[sessionID]; s != nil {
			if s.prompting--; s.prompting == 0 {
				s.cancelled = false
			}
		}
		c.mu.Unlock()
	}()
	if ctx.Err() != nil {
		return &PromptResponse{StopReason: StopCancelled}, nil
	}
	stop := func() bool { return false }
	done := make(chan struct{})
	defer func() { stop(); close(done) }()
	sent := func() { stop = context.AfterFunc(ctx, func() { c.cancelTurn(sessionID, done) }) }
	var res PromptResponse
	if err := c.callThen(context.WithoutCancel(ctx), "session/prompt", PromptRequest{SessionID: sessionID, Prompt: blocks}, &res, sent); err != nil {
		return nil, err
	}
	return &res, nil
}

// CancelAgain is when a turn that goes on after its cancel is told again
// (after each wait, doubled): a prompt being out is not the agent having
// taken it, and an agent that handles requests apart from notifications
// (this package's Conn does) can see the cancel before it has a turn to
// stop, and drop it.
var CancelAgain = 500 * time.Millisecond

// cancelTurn cancels the session's turn, and again while the turn goes
// on (done is closed when it ends), a few times.
func (c *Client) cancelTurn(sessionID string, done <-chan struct{}) {
	_ = c.Cancel(sessionID)
	wait := CancelAgain
	for range 5 {
		select {
		case <-done:
			return
		case <-c.conn.Done():
			return
		case <-time.After(wait):
		}
		_ = c.Cancel(sessionID)
		wait *= 2
	}
}

// CanSteer reports whether the agent takes a message for the turn that is
// running (it advertised _meta.steering in initialize).
func (c *Client) CanSteer() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.init != nil && c.init.Meta != nil && c.init.Meta.Steering != nil && c.init.Meta.Steering.Supported
}

// Steer hands blocks to the session's running turn (_session/steering)
// and returns the outcome: SteerInjected when the turn took them,
// SteerPromptRequired when no turn could (nothing was sent: Prompt them).
// Only for agents that CanSteer; session/prompt is untouched by it.
func (c *Client) Steer(ctx context.Context, sessionID string, blocks []ContentBlock) (string, error) {
	req := SteeringRequest{SessionID: sessionID, Prompt: blocks, Meta: &SteeringMeta{}}
	req.Meta.Steering.IdleBehavior = SteerPromptRequired
	var res SteeringResponse
	if err := c.call(ctx, SteeringMethod, req, &res); err != nil {
		return "", err
	}
	return res.Outcome, nil
}

// Cancel asks the agent to stop the session's current turn and answers
// its pending permission requests with "cancelled".
func (c *Client) Cancel(sessionID string) error {
	c.mu.Lock()
	if s := c.sessions[sessionID]; s != nil {
		for _, cancel := range s.cancels {
			cancel()
		}
		if s.prompting > 0 {
			s.cancelled = true
		}
	}
	c.mu.Unlock()
	return c.conn.Notify("session/cancel", CancelNotification{SessionID: sessionID})
}

// Modes is the session's mode state, if the agent has modes.
func (c *Client) Modes(sessionID string) *SessionModeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.sessions[sessionID]; s != nil {
		return s.modes
	}
	return nil
}

// Has reports whether the agent advertises a session capability
// (additionalDirectories, systemPrompt, resume…).
func (c *Client) Has(sessionCapability string) bool {
	i := c.Info()
	if i == nil {
		return false
	}
	_, ok := i.AgentCapabilities.SessionCapabilities[sessionCapability]
	return ok
}

// ConfigOptions are the session's settings, as last reported.
func (c *Client) ConfigOptions(sessionID string) []ConfigOption {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.sessions[sessionID]; s != nil {
		return append([]ConfigOption(nil), s.config...)
	}
	return nil
}

// SetMode switches the session's mode (e.g. "plan", "acceptEdits"). An
// agent that exposes modes only as a config option is set through that.
func (c *Client) SetMode(ctx context.Context, sessionID, modeID string) error {
	if opt, ok := c.option(sessionID, "mode"); ok && c.Modes(sessionID) == nil {
		return c.SetConfigOption(ctx, sessionID, opt.ID, modeID)
	}
	if err := c.call(ctx, "session/set_mode", SetModeRequest{SessionID: sessionID, ModeID: modeID}, nil); err != nil {
		return err
	}
	c.mu.Lock()
	if s := c.sessions[sessionID]; s != nil && s.modes != nil {
		s.modes.CurrentModeID = modeID
	}
	c.mu.Unlock()
	return nil
}

// SetConfigOption sets a select option to a value id, or a boolean option
// to a bool.
func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID string, value any) error {
	req := SetConfigOptionRequest{SessionID: sessionID, ConfigID: configID, Value: value}
	if _, ok := value.(bool); ok {
		req.Type = "boolean"
	}
	var res struct {
		ConfigOptions []ConfigOption `json:"configOptions"`
	}
	if err := c.call(ctx, "session/set_config_option", req, &res); err != nil {
		return err
	}
	if res.ConfigOptions != nil {
		c.track(sessionID, c.root(sessionID), nil, nil, res.ConfigOptions)
	}
	return nil
}

func (c *Client) option(sessionID, category string) (ConfigOption, bool) {
	for _, o := range c.ConfigOptions(sessionID) {
		if o.Category == category || (o.Category == "" && o.ID == category) {
			return o, true
		}
	}
	return ConfigOption{}, false
}

// Models lists the models the session can switch to (value, name) and the
// current one.
func (c *Client) Models(sessionID string) (avail []ConfigValue, current string) {
	if o, ok := c.option(sessionID, "model"); ok {
		return o.Flat(), o.Current()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.sessions[sessionID]; s != nil && s.models != nil {
		for _, m := range s.models.AvailableModels {
			avail = append(avail, ConfigValue{Value: m.ModelID, Name: m.Name})
		}
		return avail, s.models.CurrentModelID
	}
	return nil, ""
}

// SetModel picks the session's model by value or display name (case
// insensitive), or for one of Paddock's pool models the row that runs it
// (ModelRowFor), through the model config option, or the older
// session/set_model where that is all the agent has.
func (c *Client) SetModel(ctx context.Context, sessionID, model string) error {
	avail, _ := c.Models(sessionID)
	if len(avail) == 0 {
		return fmt.Errorf("agent offers no model choice")
	}
	id, ok := c.OfferedModel(sessionID, model)
	if !ok {
		id, ok = c.ModelRowFor(sessionID, model)
	}
	if !ok {
		var names []string
		for _, m := range avail {
			names = append(names, m.Value)
		}
		return fmt.Errorf("model %q not offered; choose one of: %s", model, strings.Join(names, ", "))
	}
	return c.SetModelID(ctx, sessionID, id)
}

// OfferedModel is the value of the session's model row that model names,
// by its value or display name (case insensitive).
func (c *Client) OfferedModel(sessionID, model string) (string, bool) {
	avail, _ := c.Models(sessionID)
	for _, m := range avail {
		if m.Value == model || strings.EqualFold(m.Name, model) || strings.EqualFold(m.Value, model) {
			return m.Value, true
		}
	}
	// A listing outside ACP names a model by its display name, which the
	// session lists as "<name> (default)" for its default (Qoder CLI
	// China): taken when one row only is named so.
	found := ""
	for _, m := range avail {
		if n, ok := strings.CutSuffix(m.Name, " (default)"); ok && strings.EqualFold(n, model) {
			if found != "" {
				return "", false
			}
			found = m.Value
		}
	}
	return found, found != ""
}

// ModelRowFor is the session's own model row that runs ref, one of
// Paddock's pool models (agentcfg.ModelRowFor).
func (c *Client) ModelRowFor(sessionID, ref string) (string, bool) {
	avail, _ := c.Models(sessionID)
	values := make([]string, len(avail))
	for i, m := range avail {
		values[i] = m.Value
	}
	return agentcfg.ModelRowFor(values, ref)
}

// SetModelID picks the session's model by its exact id, offered or not:
// for an agent that takes ids beyond the ones it lists (Claude Code takes
// any model's full name).
func (c *Client) SetModelID(ctx context.Context, sessionID, id string) error {
	if o, ok := c.option(sessionID, "model"); ok {
		return c.SetConfigOption(ctx, sessionID, o.ID, id)
	}
	if err := c.call(ctx, "session/set_model", SetModelRequest{SessionID: sessionID, ModelID: id}, nil); err != nil {
		return err
	}
	c.mu.Lock()
	if s := c.sessions[sessionID]; s != nil && s.models != nil {
		s.models.CurrentModelID = id
	}
	c.mu.Unlock()
	return nil
}

// call fails fast if the agent process is gone.
func (c *Client) call(ctx context.Context, method string, params, out any) error {
	return c.callThen(ctx, method, params, out, nil)
}

// callThen is call; sent, when not nil, runs once the request is written.
func (c *Client) callThen(ctx context.Context, method string, params, out any, sent func()) error {
	start := time.Now()
	err := c.conn.call(ctx, method, params, out, sent)
	c.log.Debug("acp call", "method", method, "took", time.Since(start).Round(time.Millisecond), "err", err)
	if errors.Is(err, ErrClosed) {
		if e := c.ExitErr(); e != nil {
			return fmt.Errorf("%s: %w", method, e)
		}
	}
	return err
}

func (c *Client) root(sessionID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.sessions[sessionID]; s != nil {
		return s.root
	}
	return ""
}

// notify handles notifications from the agent.
func (c *Client) notify(method string, params json.RawMessage) {
	if method == "elicitation/complete" {
		var n ElicitationComplete
		if el, ok := c.opts.Handler.(Elicitor); ok && json.Unmarshal(params, &n) == nil {
			el.ElicitationComplete(n)
		}
		return
	}
	if method != "session/update" {
		c.log.Debug("acp: notification ignored", "method", method)
		return
	}
	var n SessionNotification
	if err := json.Unmarshal(params, &n); err != nil {
		c.log.Warn("acp: bad session/update", "err", err)
		return
	}
	c.mu.Lock()
	if s := c.sessions[n.SessionID]; s != nil {
		switch n.Update.Kind {
		case UpdateCurrentMode:
			if s.modes != nil {
				s.modes.CurrentModeID = n.Update.ModeID
			}
		case UpdateConfigOption:
			s.config = n.Update.Config
		}
	}
	c.mu.Unlock()
	c.opts.Handler.SessionUpdate(n)
}

// serve answers the agent's requests.
func (c *Client) serve(ctx context.Context, method string, params json.RawMessage) (any, error) {
	var head struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &head); err != nil {
		return nil, &RPCError{Code: CodeInvalidParams, Message: err.Error()}
	}
	root := c.root(head.SessionID)
	decode := func(v any) error {
		if err := json.Unmarshal(params, v); err != nil {
			return &RPCError{Code: CodeInvalidParams, Message: err.Error()}
		}
		return nil
	}
	switch method {
	case "session/request_permission":
		var req RequestPermissionRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		return c.permission(ctx, req)
	case "elicitation/create":
		var req ElicitationRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		return c.elicit(ctx, req)
	case RuleCheckMethod:
		var req RuleCheckRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		rc, ok := c.opts.Handler.(RuleChecker)
		if !ok {
			return nil, &RPCError{Code: CodeMethodNotFound, Message: "method not found: " + method}
		}
		return rc.RuleCheck(ctx, req)
	case "fs/read_text_file":
		var req ReadTextFileRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		s, err := readText(root, req)
		if err != nil {
			return nil, err
		}
		return ReadTextFileResponse{Content: s}, nil
	case "fs/write_text_file":
		var req WriteTextFileRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		if c.opts.ReadOnly {
			return nil, &RPCError{Code: CodeInternal, Message: "this session is read-only: it must not change files"}
		}
		if w, ok := c.opts.Handler.(WriteAsker); ok {
			if err := w.AskWrite(ctx, req); err != nil {
				return nil, err
			}
		}
		if err := writeText(root, req); err != nil {
			return nil, err
		}
		return struct{}{}, nil
	case "terminal/create":
		var req CreateTerminalRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		id, err := c.term.create(root, req)
		if err != nil {
			return nil, err
		}
		return CreateTerminalResponse{TerminalID: id}, nil
	case "terminal/output", "terminal/wait_for_exit", "terminal/kill", "terminal/release":
		var req TerminalRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		switch method {
		case "terminal/output":
			t, err := c.term.get(req.SessionID, req.TerminalID)
			if err != nil {
				return nil, err
			}
			return t.output(), nil
		case "terminal/wait_for_exit":
			st, err := c.term.wait(ctx, req.SessionID, req.TerminalID)
			if err != nil {
				return nil, err
			}
			return st, nil
		case "terminal/kill":
			return struct{}{}, c.term.kill(req.SessionID, req.TerminalID)
		default:
			return struct{}{}, c.term.release(req.SessionID, req.TerminalID)
		}
	}
	return nil, &RPCError{Code: CodeMethodNotFound, Message: "method not found: " + method}
}

// permission asks the handler, answering "cancelled" if the turn is
// cancelled first.
func (c *Client) permission(ctx context.Context, req RequestPermissionRequest) (RequestPermissionResponse, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.mu.Lock()
	s := c.sessions[req.SessionID]
	key := 0
	if s != nil {
		s.nextC++
		key = s.nextC
		s.cancels[key] = cancel
	}
	closed := c.closed || (s != nil && s.cancelled)
	c.mu.Unlock()
	if s != nil {
		defer func() {
			c.mu.Lock()
			delete(s.cancels, key)
			c.mu.Unlock()
		}()
	}
	if closed {
		return RequestPermissionResponse{Outcome: Cancelled()}, nil
	}
	out, err := c.opts.Handler.RequestPermission(ctx, req)
	if ctx.Err() != nil || (err != nil && errors.Is(err, context.Canceled)) {
		return RequestPermissionResponse{Outcome: Cancelled()}, nil
	}
	if err != nil {
		return RequestPermissionResponse{}, err
	}
	return RequestPermissionResponse{Outcome: out}, nil
}

// elicit asks the handler, answering "cancel" if the turn is cancelled or
// the handler cannot ask.
func (c *Client) elicit(ctx context.Context, req ElicitationRequest) (ElicitationResponse, error) {
	el, ok := c.opts.Handler.(Elicitor)
	if !ok {
		return ElicitationResponse{Action: "cancel"}, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.mu.Lock()
	s := c.sessions[req.SessionID]
	key := 0
	if s != nil {
		s.nextC++
		key = s.nextC
		s.cancels[key] = cancel
	}
	closed := c.closed || (s != nil && s.cancelled)
	c.mu.Unlock()
	if s != nil {
		defer func() {
			c.mu.Lock()
			delete(s.cancels, key)
			c.mu.Unlock()
		}()
	}
	if closed {
		return ElicitationResponse{Action: "cancel"}, nil
	}
	out, err := el.Elicit(ctx, req)
	if ctx.Err() != nil || (err != nil && errors.Is(err, context.Canceled)) {
		return ElicitationResponse{Action: "cancel"}, nil
	}
	if err != nil {
		return ElicitationResponse{}, err
	}
	if out.Action == "" {
		out.Action = "cancel"
	}
	return out, nil
}

// AbsDir makes dir absolute and clean, as session/new requires.
func AbsDir(dir string) (string, error) {
	if dir == "" {
		dir = "."
	}
	return filepath.Abs(dir)
}

// environ is the process environment without the named variables.
func environ(unset []string) []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(unset, k) {
			out = append(out, kv)
		}
	}
	return out
}
