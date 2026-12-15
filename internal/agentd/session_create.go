package agentd

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/worktree"
)

// CreateRequest starts a session.
type CreateRequest struct {
	Agent string `json:"agent"`
	// Dir is the project directory; default the current directory.
	Dir string `json:"dir,omitempty"`
	// Worktree gives the session its own git worktree and branch made
	// from Dir's repository: the folder is named after the session id, the
	// branch after the task (paddock/<slug>-<short id>, branchHint).
	Worktree bool `json:"worktree,omitempty"`
	// Continues is the session whose work this one carries on (a
	// hand-off): working in that session's worktree (Dir), it is of the
	// same repository, worktree and branch.
	Continues string `json:"continues,omitempty"`
	Model     string `json:"model,omitempty"`
	// Mode is a permission mode (ask, edit, plan, auto, bypass) or the agent's
	// own mode id.
	Mode string `json:"mode,omitempty"`
	// WorkMode: see Meta.WorkMode.
	WorkMode string `json:"work_mode,omitempty"`
	// Effort is the reasoning effort to select, when the agent offers it.
	// Empty model, mode and effort come from the agent's defaults
	// (defaults.json, see Defaults).
	Effort string `json:"effort,omitempty"`
	// Gateway is kept for older clients: every session goes through
	// Paddock's gateway unless Direct is set.
	Gateway bool `json:"gateway,omitempty"`
	// Direct lets the agent talk to its vendor itself (its own sign-in
	// and endpoints) instead of through Paddock's gateway.
	Direct bool `json:"direct,omitempty"`
	// Pool sends the session through the quota pool even when the
	// agent's default is Direct; Only holds it to one vendor's own
	// accounts through the gateway ("claude", "codex"; kept for older
	// clients). With none of Pool, Direct and Only the model decides
	// (fillDefaults: the program's own vendor's models direct, the rest
	// through the gateway), and the request goes on to a node with the
	// one chosen, so the node does not decide again.
	Pool bool   `json:"pool,omitempty"`
	Only string `json:"only,omitempty"`
	// Account pins a direct session to one account of its vendor
	// ("provider/account" at the gateway); empty lets Paddock choose and
	// move it when one runs out (accounts.go).
	Account string `json:"account,omitempty"`
	// Env adds environment variables for the agent.
	Env map[string]string `json:"env,omitempty"`
	// AutoApprove answers every permission request with "allow once".
	AutoApprove bool   `json:"auto_approve,omitempty"`
	Title       string `json:"title,omitempty"`
	// Prompt, if set, is queued as the first message.
	Prompt *PromptRequest `json:"prompt,omitempty"`
	// Driver is "native" for a program Paddock has a driver of (Claude
	// Code, Codex), set by the Hub: a node before 0.0.22 would otherwise
	// start their ACP adapters. A node since then runs them through
	// Paddock's drivers whatever it says.
	Driver string `json:"driver,omitempty"`
	// Base is the commit the worktree branches from (default HEAD), e.g.
	// a checkpoint when forking.
	Base string `json:"base,omitempty"`
	// LoadSession is an ACP session id of the same agent to load instead
	// of starting a new one (continues that conversation, when the agent
	// supports session/load).
	LoadSession string `json:"load_session,omitempty"`
	// Node is the machine to run on: a node's name, "auto" (the least
	// loaded machine that has the agent) or empty for this one.
	Node string `json:"node,omitempty"`
	// ID asks for this session id (the Hub picks ids for the sessions it
	// places on a node); empty makes a new one.
	ID string `json:"id,omitempty"`
	// MCP adds MCP servers to the session (kept for resumes). An empty
	// command means this executable.
	MCP []acp.McpServer `json:"mcp,omitempty"`
	// Settings are the agent's working settings (auto-compaction, limits,
	// more directories, instructions, its own options, extra environment
	// and arguments); nil takes the agent's defaults.
	Settings *agentcfg.Settings `json:"settings,omitempty"`
	// SideOf makes the session a side thread of that session (Meta.SideOf).
	SideOf string `json:"side_of,omitempty"`
	// Role is Meta.Role (RoleSecretary).
	Role string `json:"role,omitempty"`
}

// Create starts a session. It returns once the session is recorded; the
// agent starts in the background (watch the events for "ready").
func (m *Manager) Create(ctx context.Context, req CreateRequest) (Meta, error) {
	req = m.fillDefaults(req)
	if req.Direct && agentcfg.PoolRef(req.Agent, req.Model) {
		return Meta{}, errDirectPool(req.Agent, req.Model)
	}
	if !IsLocalNode(req.Node) {
		r := m.router()
		if r == nil {
			return Meta{}, errNoNodes
		}
		node, err := r.Pick(req.Node, req.Agent)
		if err != nil {
			return Meta{}, err
		}
		if node != "" {
			return r.Create(ctx, node, req)
		}
	}
	id := newID()
	if req.ID != "" {
		if !validID(req.ID) {
			return Meta{}, fmt.Errorf("bad session id %q", req.ID)
		}
		if _, err := m.store.Load(req.ID); err == nil || m.get(req.ID) != nil {
			return Meta{}, fmt.Errorf("session %s exists", req.ID)
		}
		id = req.ID
	}
	a, ok := m.reg.Get(req.Agent)
	if !ok {
		return Meta{}, fmt.Errorf("unknown agent %q", req.Agent)
	}
	if a.GatewayOnly {
		return Meta{}, badRequest(fmt.Errorf("%s runs through its own gateway: Paddock wires it to the pool, but it cannot be run as a session here; use it from its own app", a.Name))
	}
	if err := m.unwired(a, !req.Direct && req.Only == ""); err != nil {
		return Meta{}, err
	}
	if wired := m.wiredPoolModel(a, !req.Direct && req.Only == ""); wired != "" {
		req.Model = wired
	}
	dir, err := acp.AbsDir(req.Dir)
	if err != nil {
		return Meta{}, err
	}
	// Bounded: a folder macOS holds while it asks at this machine (from
	// another device nobody sees the question) fails at once with why.
	if err := CheckDirSoon(dir); err != nil {
		return Meta{}, err
	}
	now := time.Now().UTC()
	meta := Meta{ID: id, MCP: req.MCP, Agent: a.ID, AgentName: a.Name, Icon: a.Icon, Dir: dir, Model: req.Model, Mode: req.Mode, Effort: req.Effort,
		Gateway: !req.Direct, Only: req.Only, AutoApprove: req.AutoApprove, Title: req.Title, Status: StatusStarting, Created: now, Updated: now, SideOf: req.SideOf, Role: req.Role}
	meta.TitleKept = req.Title != ""
	if req.Settings != nil && !req.Settings.IsZero() {
		meta.Settings = req.Settings
	}
	if GrantsOf(meta).AsksNoOne {
		meta.AutoApprove = false // a Bot's requests are Paddock's to answer (decideGranted)
	}
	if a.Native != "" {
		meta.Driver = "native"
	}
	if !meta.Gateway {
		meta.Account = m.accountFor(a.ID, req.Model, req.Account)
	}
	if claudeCode(a) {
		meta.SignIn = m.signInNow(meta) // who the conversation will belong to
	}
	meta.WorkMode = NormalizeMode(req.WorkMode)
	if pm := normalizeFor(a, req.Mode); pm != "" {
		meta.PermissionMode, meta.Mode = pm, ""
	} else if req.Mode != "" {
		meta.PermissionMode = unifiedFor(a, req.Mode, nil)
	}
	if req.Worktree {
		top, err := worktree.Root(dir)
		if err != nil {
			return Meta{}, fmt.Errorf("worktree: %s is not in a git repository", dir)
		}
		w, err := worktree.Create(worktree.CreateOptions{Repo: top, Name: meta.ID, Dir: m.opts.WorktreeDir, Base: req.Base,
			UseHint: true, Hint: branchHint(req)})
		if err != nil {
			return Meta{}, err
		}
		meta.Repo, meta.Worktree, meta.Branch, meta.Dir = top, w.Path, w.Branch, w.Path
		meta.RepoBranch = worktree.CurrentBranch(top)
		if w.Copied > 0 {
			m.log.Info("copied .worktreeinclude files into a new worktree", "session", meta.ID, "files", w.Copied)
		}
		m.runSetup(meta.ID, top, w.Path)
		// Keep the same subdirectory inside the worktree.
		if rt, err := filepath.EvalSymlinks(top); err == nil {
			if rd, err := filepath.EvalSymlinks(dir); err == nil {
				if rel, err := filepath.Rel(rt, rd); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
					meta.Dir = filepath.Join(w.Path, rel)
				}
			}
		}
	}
	if !req.Worktree && req.Continues != "" {
		if prev, err := m.store.Load(req.Continues); err == nil && prev.Worktree != "" && within(dir, prev.Worktree) {
			meta.Repo, meta.Worktree, meta.Branch, meta.RepoBranch = prev.Repo, prev.Worktree, prev.Branch, prev.RepoBranch
		}
	}
	if main, err := worktree.MainRoot(meta.Dir); err == nil {
		meta.Checkout, meta.Remote = main, worktree.RemoteURL(main)
	}
	if err := m.store.Save(meta); err != nil {
		return Meta{}, err
	}
	s, err := newSession(m, a, meta)
	if err != nil {
		return Meta{}, err
	}
	s.envExtra = req.Env
	m.mu.Lock()
	m.live[meta.ID] = s
	m.mu.Unlock()
	s.publish(EventSession, meta)
	if req.Prompt != nil {
		if err := m.Prompt(ctx, meta.ID, *req.Prompt); err != nil {
			s.publish(EventError, map[string]string{"message": err.Error()})
		}
	}
	if req.LoadSession != "" {
		s.meta.ACPSession = req.LoadSession
	}
	m.goStart(s, req.LoadSession != "")
	return meta, nil
}

// branchHint is what a new worktree's branch is named after: the title the
// conversation was given, else its first message (worktree.BranchFor).
func branchHint(req CreateRequest) string {
	if strings.TrimSpace(req.Title) != "" {
		return req.Title
	}
	if req.Prompt != nil {
		return req.Prompt.Text
	}
	return ""
}
