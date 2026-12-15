// Package codex is an ACP agent that drives the Codex CLI through its own
// protocol, `codex app-server` (JSON-RPC 2.0 over stdio, v2 thread/turn
// API). agentd launches it over stdio for every Codex session (the only
// way since 0.0.22, docs/AGENTS.md; before, codex-acp was the default).
//
// Each ACP session runs its own app-server child, started on session/new
// or session/load and stopped when the ACP connection ends. One child per
// session lets the session's MCP servers (and Paddock's gateway, from
// $PADDOCK_CODEX_BASE_URL) go on the child's command line as -c config
// overrides, so Codex's config files are never written. The session id is
// the Codex thread id, so session/load is thread/resume.
//
// Modes map to Codex's approval policy and sandbox:
//
//	read-only    untrusted (asks before any command that is not a safe
//	             read: on-request let a small model run a write in the
//	             sandbox and say it was denied), read-only sandbox
//	auto         on-request, workspace-write sandbox (default)
//	agent        auto with Codex's own reviewer agent answering what it
//	             asks (approvalsReviewer auto_review): Paddock's Auto
//	full-access  never ask, no sandbox
//
// The model and the reasoning effort are config options, their choices
// read from the app-server's model/list, and so is Codex's collaboration
// mode (default or plan: Paddock's plan mode); a change goes with the next
// turn/start. What a session starts with beyond its directory comes in
// session/new's _meta.paddock (see Launch). Codex's own commands (/compact,
// /review and its kin, /goal) and its skills are slash commands of the
// prompt, announced as commands (commands.go); the commands it leaves
// running past a turn are background tasks (tasks.go).
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"paddock/internal/acp"
)

// Environment variables read by the agent.
const (
	// BinEnv names the codex executable; default "codex" on PATH.
	BinEnv = "PADDOCK_CODEX_BIN"
	// BaseURLEnv, when set, becomes Codex's openai_base_url.
	BaseURLEnv = "PADDOCK_CODEX_BASE_URL"
)

// Options configure Serve.
type Options struct {
	// Bin is the codex executable; default $PADDOCK_CODEX_BIN, else "codex".
	Bin string
	// Env is added to the child's environment.
	Env []string
	// Stderr receives the child's stderr; default os.Stderr.
	Stderr io.Writer
}

func (o Options) bin() string {
	if o.Bin != "" {
		return o.Bin
	}
	if b := os.Getenv(BinEnv); b != "" {
		return b
	}
	return "codex"
}

// Main serves ACP on stdin/stdout until stdin closes.
func Main() error { return Serve(os.Stdin, os.Stdout, Options{}) }

// Serve serves ACP on r/w until r ends, then stops every session's child.
func Serve(r io.Reader, w io.Writer, opts Options) error {
	a := &agent{opts: opts, sessions: map[string]*session{}}
	ready := make(chan struct{}) // handlers wait for a.conn to be set
	a.conn = acp.NewConn(r, w, acp.Handlers{
		Request: func(ctx context.Context, method string, params json.RawMessage) (any, error) {
			<-ready
			return a.request(ctx, method, params)
		},
		Notify: func(method string, params json.RawMessage) {
			<-ready
			a.notify(method, params)
		},
	})
	close(ready)
	<-a.conn.Done()
	a.mu.Lock()
	ss := make([]*session, 0, len(a.sessions))
	for _, s := range a.sessions {
		ss = append(ss, s)
	}
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range ss {
		wg.Add(1)
		go func() { defer wg.Done(); s.server().close() }()
	}
	wg.Wait()
	if err := a.conn.Err(); err != nil && !errors.Is(err, acp.ErrClosed) {
		return err
	}
	return nil
}

// agent is the ACP side of one connection.
type agent struct {
	opts Options
	conn *acp.Conn

	mu       sync.Mutex
	caps     acp.ClientCapabilities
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
	bad := func(err error) error { return &acp.RPCError{Code: acp.CodeInvalidParams, Message: err.Error()} }
	switch method {
	case "initialize":
		var req acp.InitializeRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		a.mu.Lock()
		a.caps = req.ClientCapabilities
		a.mu.Unlock()
		return acp.InitializeResponse{
			ProtocolVersion: acp.ProtocolVersion,
			AgentCapabilities: acp.AgentCapabilities{
				LoadSession:        true,
				PromptCapabilities: acp.PromptCapabilities{Image: true, EmbeddedContext: true},
				McpCapabilities:    acp.McpCapabilities{HTTP: true},
			},
			AgentInfo: &acp.Implementation{Name: "paddock-codex", Title: "Codex (native)", Version: "0.1.0"},
			// turn/steer adds input to the turn that runs.
			Meta: &acp.InitializeMeta{Steering: &acp.SteeringCapability{Supported: true}},
		}, nil
	case "authenticate":
		return map[string]any{}, nil
	case "session/new", "session/load":
		var req acp.LoadSessionRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		if method == "session/load" && req.SessionID == "" {
			return nil, bad(errors.New("sessionId is required"))
		}
		s, err := a.open(ctx, req)
		if err != nil {
			return nil, err
		}
		modes := s.modeState()
		if method == "session/new" {
			return acp.NewSessionResponse{SessionID: s.id, Modes: modes, ConfigOptions: s.configOptions()}, nil
		}
		return acp.LoadSessionResponse{Modes: modes, ConfigOptions: s.configOptions()}, nil
	case "session/prompt":
		var req acp.PromptRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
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
		return s.steer(ctx, req.Prompt)
	case acp.AsyncTaskStopMethod:
		var req acp.AsyncTaskStopRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		stopped, err := s.stopTerm(ctx, req.AsyncTaskID)
		if err != nil {
			return nil, err
		}
		return acp.AsyncTaskStopResponse{Stopped: stopped}, nil
	case acp.GoalMethod:
		var req acp.GoalRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		return map[string]any{}, s.controlGoal(ctx, req.Action, req.Objective)
	case "session/set_mode":
		var req acp.SetModeRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		if err := s.setMode(req.ModeID); err != nil {
			return nil, bad(err)
		}
		return map[string]any{}, nil
	case "session/set_config_option":
		var req struct {
			SessionID string `json:"sessionId"`
			ConfigID  string `json:"configId"`
			Value     any    `json:"value"` // a string, or a boolean option's true or false
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, bad(err)
		}
		s, err := a.session(req.SessionID)
		if err != nil {
			return nil, err
		}
		value := ""
		if req.Value != nil {
			value = fmt.Sprint(req.Value)
		}
		if err := s.setConfig(req.ConfigID, value); err != nil {
			return nil, bad(err)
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
		if err := s.setConfig(modelOption, req.ModelID); err != nil {
			return nil, bad(err)
		}
		return map[string]any{}, nil
	}
	return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: "method not found: " + method}
}

// open starts a child and a thread for session/new, or resumes the thread
// for session/load (replaying its history first).
func (a *agent) open(ctx context.Context, req acp.LoadSessionRequest) (*session, error) {
	cwd := req.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	l := launchOf(req.Meta)
	s := &session{agent: a, cwd: cwd, mode: defaultMode, items: map[string]*acp.ToolCall{}, threads: map[string]string{}}
	args, env := appServerArgs(os.Getenv(BaseURLEnv), req.McpServers)
	args = append(args, l.Args...)
	proc, err := startAppServer(ctx, a.opts, cwd, args, env, acp.Handlers{Request: s.serverRequest, Notify: s.serverNotify})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	m := modes[defaultMode]
	params := map[string]any{"cwd": cwd, "approvalPolicy": m.approval, "sandbox": m.sandbox}
	s.models = listModels(ctx, proc)
	l.Model = s.listed(l.Model)
	if l.Model != "" {
		params["model"] = l.Model
	}
	if len(l.Config) > 0 {
		params["config"] = l.Config
		s.reviewer, _ = l.Config["approvals_reviewer"].(string)
	}
	if l.Instructions != "" {
		params["developerInstructions"] = l.Instructions
	}
	var res struct {
		Thread thread `json:"thread"`
		Model  string `json:"model"`
		Effort string `json:"reasoningEffort"`
	}
	method := "thread/start"
	if req.SessionID != "" {
		method = "thread/resume"
		params["threadId"] = req.SessionID
	}
	if err := proc.call(ctx, method, params, &res); err != nil {
		proc.close()
		return nil, err
	}
	if res.Thread.ID == "" {
		proc.close()
		return nil, &acp.RPCError{Code: acp.CodeInternal, Message: method + ": no thread id"}
	}
	s.id = res.Thread.ID
	s.skills = listSkills(ctx, proc, cwd)
	var goal struct {
		Goal *acp.Goal `json:"goal"`
	}
	if proc.call(ctx, "thread/goal/get", map[string]any{"threadId": s.id}, &goal) == nil {
		s.goal = goal.Goal
	}
	s.mu.Lock()
	s.model, s.effort = res.Model, res.Effort
	if l.Model != "" {
		s.model, s.modelSet = l.Model, true
	}
	if l.Effort != "" {
		s.effort, s.effortSet = l.Effort, true
	}
	s.mu.Unlock()
	a.mu.Lock()
	old := a.sessions[s.id]
	a.sessions[s.id] = s
	a.mu.Unlock()
	if old != nil { // loaded again: the new child replaces the old one
		go old.server().close()
	}
	if req.SessionID != "" {
		s.replay(res.Thread)
	}
	return s, nil
}

// elicitation reports whether the client renders elicitation/create forms.
func (a *agent) elicitation() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.caps.Elicitation != nil && a.caps.Elicitation.Form != nil
}
