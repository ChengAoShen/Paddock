package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Reclaiming what a team's finished members hold (internal/team
// reclaim.go): their worktrees are removed only when the person confirms.

// MemberWorktree is one member's worktree in the clean dialog.
type MemberWorktree struct {
	Session  string `json:"session"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Branch   string `json:"branch,omitempty"`
	Changes  int    `json:"changes"`  // files with uncommitted changes
	Unmerged int    `json:"unmerged"` // commits on none of the team's branches
	// Safe: clean and merged (ticked by default). Blocked: "running" (its
	// agent is at work) or "error" (it could not be checked: Error); it
	// cannot be removed then.
	Safe    bool   `json:"safe"`
	Blocked string `json:"blocked,omitempty"`
	Error   string `json:"error,omitempty"`
	Removed bool   `json:"removed,omitempty"`
}

// WorktreeCleaner is a source that can clean a team's member worktrees.
type WorktreeCleaner interface {
	// CleanWorktrees lists the task's member worktrees (dryRun) or removes
	// those of the sessions in remove.
	CleanWorktrees(ctx context.Context, taskID string, dryRun bool, remove []string) ([]MemberWorktree, error)
}

// CleanWorktrees is POST /v1/teams/{id}/worktrees/clean.
func (a *Agentd) CleanWorktrees(ctx context.Context, team string, dryRun bool, remove []string) ([]MemberWorktree, error) {
	var out struct {
		Worktrees []MemberWorktree `json:"worktrees"`
	}
	body := map[string]any{"dry_run": dryRun}
	if !dryRun {
		body["remove"] = append([]string{}, remove...) // named: never "the safe ones" by omission
	}
	err := a.do(ctx, http.MethodPost, "/v1/teams/"+url.PathEscape(team)+"/worktrees/clean", body, &out)
	return out.Worktrees, err
}

func (l *Live) CleanWorktrees(ctx context.Context, taskID string, dryRun bool, remove []string) ([]MemberWorktree, error) {
	out, err := l.agentd.CleanWorktrees(ctx, taskID, dryRun, remove)
	err = oldHub(err)
	if err == nil && !dryRun {
		l.notify(Change{Kind: "workspace"})
	}
	return out, err
}

// IdleMinutes is the Hub's idle stop: a finished team member idle this
// long is stopped (0: never).
func (a *Agentd) IdleMinutes(ctx context.Context) (int, error) {
	var out struct {
		IdleMinutes *int `json:"idle_minutes"`
	}
	if err := a.do(ctx, http.MethodGet, "/v1/reclaim", nil, &out); err != nil {
		return 0, err
	}
	if out.IdleMinutes == nil {
		return 30, nil
	}
	return *out.IdleMinutes, nil
}

// SetIdleMinutes sets the Hub's idle stop.
func (a *Agentd) SetIdleMinutes(ctx context.Context, n int) error {
	return a.do(ctx, http.MethodPut, "/v1/reclaim", map[string]int{"idle_minutes": n}, nil)
}

// IdleStopper is a source whose Hub stops idle team members.
type IdleStopper interface {
	IdleMinutes(ctx context.Context) (int, error)
	SetIdleMinutes(ctx context.Context, n int) error
}

// A Hub from before these routes (0.0.6) says ErrOldHub, not
// "agentd: GET /v1/reclaim: 404 Not Found".
func (l *Live) IdleMinutes(ctx context.Context) (int, error) {
	n, err := l.agentd.IdleMinutes(ctx)
	return n, oldHub(err)
}
func (l *Live) SetIdleMinutes(ctx context.Context, n int) error {
	return oldHub(l.agentd.SetIdleMinutes(ctx, n))
}

// The sample's idle stop: the Hub's default until changed.
func (m *Mock) IdleMinutes(ctx context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.idle == nil {
		return 30, nil
	}
	return *m.idle, nil
}

func (m *Mock) SetIdleMinutes(ctx context.Context, n int) error {
	if n < 0 || n > 10080 {
		return fmt.Errorf("idle_minutes: 0 (never) to 10080 (a week)")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.idle = &n
	return nil
}

// The sample's worktrees: one per finished worker of the task, the first
// clean and merged, the next with uncommitted changes, the rest with
// commits not merged.
func (m *Mock) CleanWorktrees(ctx context.Context, taskID string, dryRun bool, remove []string) ([]MemberWorktree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MemberWorktree
	i := 0
	for _, a := range m.st.ws.Agents {
		if a.TaskID != taskID || a.Role == RoleLead || a.Role == RoleSubagent || a.Role == RoleAdvisor || a.Branch == "" {
			continue
		}
		w := MemberWorktree{Session: a.ID, Name: a.Name, Branch: a.Branch,
			Path: "~/code/" + strings.ReplaceAll(strings.ToLower(taskID), " ", "-") + "/.paddock/worktrees/" + a.ID}
		switch {
		case a.Status == StatusRunning || a.Status == StatusWaiting:
			w.Blocked = "running"
		case i%3 == 0:
			w.Safe = true
		case i%3 == 1:
			w.Changes = 2
		default:
			w.Unmerged = 3
		}
		i++
		if !dryRun && w.Blocked == "" && slices.Contains(remove, a.ID) {
			w.Removed = true
		}
		out = append(out, w)
	}
	return out, nil
}

// TaskAccepter marks a finished task accepted (验收), or takes it back.
type TaskAccepter interface {
	AcceptTask(ctx context.Context, taskID string, on bool) error
}

func (l *Live) AcceptTask(ctx context.Context, taskID string, on bool) error {
	err := oldHub(l.agentd.AcceptTask(ctx, taskID, on))
	if err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return err
}

type MemberReclaimer interface {
	CloseIdleMembers(ctx context.Context, team string) error
	DismissMember(ctx context.Context, team, session string) error
}

// IdleCloser is a MemberReclaimer that says how many members it closed,
// for the answer the person gets ("Closed 2 idle members", or that there
// were none: a button that says nothing looks broken).
type IdleCloser interface {
	CloseIdle(ctx context.Context, team string) (int, error)
}

func (a *Agentd) CloseIdleMembers(ctx context.Context, team string) error {
	_, err := a.CloseIdle(ctx, team)
	return err
}

func (a *Agentd) CloseIdle(ctx context.Context, team string) (int, error) {
	var out struct {
		Sessions []string `json:"sessions"`
	}
	err := a.do(ctx, http.MethodPost, "/v1/teams/"+url.PathEscape(team)+"/sleep-idle", struct{}{}, &out)
	return len(out.Sessions), err
}

func (a *Agentd) DismissMember(ctx context.Context, team, session string) error {
	return a.do(ctx, http.MethodPost, "/v1/teams/"+url.PathEscape(team)+"/members/"+url.PathEscape(session)+"/dismiss", struct{}{}, nil)
}

func (l *Live) CloseIdleMembers(ctx context.Context, team string) error {
	_, err := l.CloseIdle(ctx, team)
	return err
}

func (l *Live) CloseIdle(ctx context.Context, team string) (int, error) {
	n, err := l.agentd.CloseIdle(ctx, team)
	if err = oldHub(err); err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return n, err
}

func (l *Live) DismissMember(ctx context.Context, team, session string) error {
	err := l.agentd.DismissMember(ctx, team, session)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return err
}

// The sample's: idle members are put to sleep (stopped, asleep), their
// conversations kept, as the Hub's dismiss does.
func (m *Mock) CloseIdleMembers(ctx context.Context, team string) error {
	_, err := m.sleepMembers(team, "")
	return err
}

func (m *Mock) CloseIdle(ctx context.Context, team string) (int, error) {
	return m.sleepMembers(team, "")
}

func (m *Mock) DismissMember(ctx context.Context, team, session string) error {
	_, err := m.sleepMembers(team, session)
	return err
}

func (m *Mock) sleepMembers(team, session string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for i := range m.st.ws.Agents {
		a := &m.st.ws.Agents[i]
		if a.TaskID != team || a.Role == RoleLead || a.Role == RoleSubagent || a.Role == RoleAdvisor || a.ParentID == "" {
			continue
		}
		if session != "" && a.ID != session || session == "" && a.Status != StatusIdle {
			continue
		}
		a.Status, a.Asleep = StatusStopped, true
		if d := m.st.sessions[a.ID]; d != nil {
			d.Busy = false
		}
		n++
	}
	if session != "" && n == 0 {
		return 0, fmt.Errorf("no member %s in this team", session)
	}
	m.recomputeTasksLocked()
	m.notify(Change{Kind: "workspace"})
	return n, nil
}
