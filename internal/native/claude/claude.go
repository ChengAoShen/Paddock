// Package claude is an ACP agent that drives the Claude Code CLI through
// its own protocol: `claude -p --input-format stream-json --output-format
// stream-json`, with permission prompts sent back over stdio as
// control_request can_use_tool, the protocol the Claude Agent SDK speaks.
// agentd launches it over stdio for every Claude Code session (the only
// way since 0.0.22, docs/AGENTS.md). It follows the mapping of Claude's
// messages to ACP of the ACP adapter (@agentclientprotocol/claude-agent-acp)
// where that is sensible, so a session recorded through the adapter reads
// the same.
//
// Each ACP session runs its own claude child in the session's directory,
// started on session/new (with --session-id, so the ACP session id is
// Claude's) or session/load (with --resume), and stopped when the ACP
// connection ends. A child that exits is started again with --resume on
// the next prompt. The environment passes through unchanged, so agentd's
// ANTHROPIC_BASE_URL and friends reach Claude Code.
//
// Modes are Claude Code's permission modes: default, acceptEdits, plan, auto
// and bypassPermissions.
//
// What a session starts with beyond its directory comes in session/new's
// _meta.paddock (see Launch): the effort, the model and more arguments for
// the claude command line (--add-dir, --max-turns, --settings…), which are
// given again whenever the child is started.
package claude

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"paddock/internal/acp"
)

// BinEnv names the claude executable, as the Agent SDK reads it; default
// "claude" on PATH.
const BinEnv = "CLAUDE_CODE_EXECUTABLE"

// Options configure Serve.
type Options struct {
	// Bin is the claude executable; default $CLAUDE_CODE_EXECUTABLE, else
	// "claude".
	Bin string
	// Args go before Claude Code's own arguments (a test binary standing
	// in for claude takes its flags there).
	Args []string
	// Env is added to the child's environment.
	Env []string
	// Stderr receives the child's stderr; default os.Stderr.
	Stderr io.Writer
	// Grace is how long a cancelled turn waits for Claude's result after
	// the interrupt; default 5s.
	Grace time.Duration
	// RunMode, when set, is every session's (RunSave, RunCompat), whatever
	// its launch says; StateFile is where Save mode's failures are kept
	// (default BackoffFile).
	RunMode   string
	StateFile string
}

func (o Options) bin() string {
	if o.Bin != "" {
		return o.Bin
	}
	if b := os.Getenv(BinEnv); b != "" {
		return b
	}
	return "claude"
}

func (o Options) grace() time.Duration {
	if o.Grace > 0 {
		return o.Grace
	}
	return 5 * time.Second
}

// Main serves ACP on stdin/stdout until stdin closes.
func Main() error {
	return Serve(os.Stdin, os.Stdout, Options{RunMode: os.Getenv(RunModeEnv)})
}

// RunModeEnv, set to RunSave or RunCompat in agentd's environment, runs
// every Claude Code session that way, whatever its settings say: for
// measuring the two (tools/measure/claude-modes.sh). An API key's session
// still runs Compatible mode.
const RunModeEnv = "PADDOCK_CLAUDE_RUN_MODE"

// Serve serves ACP on r/w until r ends, then stops the sessions' children.
func Serve(r io.Reader, w io.Writer, opts Options) error {
	a := &agent{opts: opts, sessions: map[string]*session{}, ready: make(chan struct{})}
	a.conn = acp.NewConn(r, w, acp.Handlers{Request: a.request, Notify: a.notify})
	close(a.ready)
	<-a.conn.Done()
	a.mu.Lock()
	all := make([]*session, 0, len(a.sessions))
	for _, s := range a.sessions {
		all = append(all, s)
	}
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Add(1)
		go func() { defer wg.Done(); s.close() }()
	}
	wg.Wait()
	if err := a.conn.Err(); err != nil && !errors.Is(err, acp.ErrClosed) {
		return err
	}
	return nil
}

type agent struct {
	opts Options
	conn *acp.Conn
	// sink takes the session updates in place of conn: a transcript read
	// (transcript.go) maps its lines with a session of its own.
	sink     func(u any)
	ready    chan struct{} // closed once conn is set
	mu       sync.Mutex
	sessions map[string]*session
}

func (a *agent) session(id string) (*session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[id]; s != nil {
		return s, nil
	}
	return nil, &acp.RPCError{Code: acp.CodeNotFound, Message: "unknown session " + id}
}

func (a *agent) notify(method string, params json.RawMessage) {
	if method != "session/cancel" {
		return
	}
	var p acp.CancelNotification
	_ = json.Unmarshal(params, &p)
	if s, err := a.session(p.SessionID); err == nil {
		s.cancel()
	}
}

func (a *agent) request(ctx context.Context, method string, params json.RawMessage) (any, error) {
	<-a.ready
	bad := func(err error) error { return &acp.RPCError{Code: acp.CodeInvalidParams, Message: err.Error()} }
	switch method {
	case "initialize":
		return acp.InitializeResponse{
			ProtocolVersion: acp.ProtocolVersion,
			AgentCapabilities: acp.AgentCapabilities{
				LoadSession:        true,
				PromptCapabilities: acp.PromptCapabilities{Image: true, EmbeddedContext: true},
				McpCapabilities:    acp.McpCapabilities{HTTP: true, SSE: true},
			},
			AgentInfo: &acp.Implementation{Name: "paddock-claude", Title: "Claude Code (native)"},
			// Claude Code reads a user message written while it works.
			Meta: &acp.InitializeMeta{Steering: &acp.SteeringCapability{Supported: true}},
		}, nil
	case "authenticate":
		return map[string]any{}, nil
	case "session/new":
		var req acp.NewSessionRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.open(ctx, newUUID(), req.Cwd, req.McpServers, false, launchOf(req.Meta))
		if err != nil {
			return nil, err
		}
		return acp.NewSessionResponse{SessionID: s.id, Modes: s.modeState(), ConfigOptions: s.configOptions()}, nil
	case "session/load":
		var req acp.LoadSessionRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		if req.SessionID == "" {
			return nil, bad(errors.New("sessionId is required"))
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			if s, err = a.open(ctx, req.SessionID, req.Cwd, req.McpServers, true, launchOf(req.Meta)); err != nil {
				return nil, err
			}
		}
		return acp.LoadSessionResponse{Modes: s.modeState(), ConfigOptions: s.configOptions()}, nil
	case "session/prompt":
		var req acp.PromptRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		s.flushCatchUp()
		return s.prompt(ctx, req.Prompt)
	case acp.SteeringMethod:
		var req acp.SteeringRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		priority := ""
		if req.Meta != nil {
			priority = req.Meta.Steering.Priority
		}
		s.flushCatchUp()
		return s.steer(req.Prompt, priority), nil
	case acp.AsyncTaskStopMethod:
		var req acp.AsyncTaskStopRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		s.flushCatchUp()
		stopped, err := s.stopTask(ctx, req.AsyncTaskID)
		if err != nil {
			return nil, err
		}
		return acp.AsyncTaskStopResponse{Stopped: stopped}, nil
	case "session/set_mode":
		var req acp.SetModeRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		s.flushCatchUp()
		return map[string]any{}, s.setMode(ctx, req.ModeID)
	case "session/set_config_option":
		var req struct {
			SessionID string `json:"sessionId"`
			ConfigID  string `json:"configId"`
			Value     string `json:"value"`
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		s.flushCatchUp()
		switch req.ConfigID {
		case "model":
			if err := s.setModel(ctx, req.Value); err != nil {
				return nil, err
			}
		case "effort":
			if err := s.setEffort(ctx, req.Value); err != nil {
				return nil, err
			}
		default:
			return nil, bad(fmt.Errorf("unknown config option %q", req.ConfigID))
		}
		return map[string]any{"configOptions": s.configOptions()}, nil
	case "session/set_model":
		var req acp.SetModelRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		s.flushCatchUp()
		return map[string]any{}, s.setModel(ctx, req.ModelID)
	}
	return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: "method not found: " + method}
}

// Launch is what session/new and session/load take in _meta.paddock: how
// the session's claude is started, besides what ACP itself carries.
type Launch struct {
	// Effort is --effort (low, medium, high, xhigh, max); empty leaves
	// Claude Code's own.
	Effort string `json:"effort,omitempty"`
	// Model is --model: an alias or a model's full name.
	Model string `json:"model,omitempty"`
	// Args are more arguments for claude, as they are.
	Args []string `json:"args,omitempty"`
	// RunMode is how Claude Code runs (RunSave, RunCompat); "" decides by
	// the account (runmode.go).
	RunMode string `json:"runMode,omitempty"`
	// Fork, on session/new, is the id of a Claude Code conversation the
	// new session starts as a copy of (--resume <it> --fork-session
	// --session-id <new>).
	Fork string `json:"fork,omitempty"`
	// ResumeAt rewinds: the conversation (the loaded one, or Fork's) is
	// resumed cut after the message with this uuid (--resume-session-at).
	// Later messages stay in the transcript, off the new branch. Fork and
	// ResumeAt hold until the first prompt, and run in Compatible mode.
	ResumeAt string `json:"resumeAt,omitempty"`
}

// launchOf reads _meta.paddock.
func launchOf(meta json.RawMessage) Launch {
	var m struct {
		Paddock Launch `json:"paddock"`
	}
	_ = json.Unmarshal(meta, &m)
	return m.Paddock
}

// open starts a session's child and registers the session.
func (a *agent) open(ctx context.Context, id, cwd string, mcp []acp.McpServer, resume bool, l Launch) (*session, error) {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	s := newSession(a, id, cwd, mcp)
	s.prompted = resume
	s.extra = l.Args
	s.runMode = l.RunMode
	if !resume {
		s.fork = l.Fork
	}
	if resume || l.Fork != "" {
		s.resumeAt = l.ResumeAt
	}
	s.seenFile = s.seenPath()
	if resume && l.ResumeAt == "" {
		// read before the child starts, so nothing it writes is in it
		s.prepareCatchUp()
	}
	if validEffort(l.Effort) {
		s.effort = l.Effort
	}
	if l.Model != "" {
		s.model = l.Model
	}
	if err := s.launch(ctx); err != nil {
		s.dropMCPConfig()
		return nil, err
	}
	a.mu.Lock()
	a.sessions[id] = s
	a.mu.Unlock()
	time.AfterFunc(catchUpDelay, s.flushCatchUp)
	return s, nil
}

// update sends a session/update notification.
func (a *agent) update(sid string, u any) {
	if a.sink != nil {
		a.sink(u)
		return
	}
	_ = a.conn.Notify("session/update", map[string]any{"sessionId": sid, "update": u})
}

// newUUID is a random (v4) UUID, Claude Code's session id format.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
