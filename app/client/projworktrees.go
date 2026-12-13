package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// A project's worktrees and setup command (internal/team projwt.go), and a
// versions team's versions (internal/team versions.go).

// Worktree states (ProjectWorktree.State).
const (
	WTRunning  = "running"
	WTAsleep   = "asleep"
	WTArchived = "archived"
	WTGone     = "gone"
	WTIdle     = "idle" // Claude Code's: nobody works in it
	WTBusy     = "busy" // Claude Code's: a process works in it
)

// ProjectWorktree is one worktree of a project.
type ProjectWorktree struct {
	Session    string    `json:"session,omitempty"` // "" for Claude Code's own
	Name       string    `json:"name"`
	Kind       string    `json:"kind"` // paddock | claude
	Path       string    `json:"path"`
	Branch     string    `json:"branch,omitempty"`
	Base       string    `json:"base,omitempty"`
	State      string    `json:"state"`
	Exists     bool      `json:"exists"`
	Pinned     bool      `json:"pinned"`
	Locked     bool      `json:"locked,omitempty"`
	Ahead      int       `json:"ahead"`
	Behind     int       `json:"behind"`
	Changes    int       `json:"changes"`
	LastActive time.Time `json:"last_active,omitzero"`
	Error      string    `json:"error,omitempty"`
}

// ProjectWorktrees are a project's worktrees.
type ProjectWorktrees struct {
	Project   string            `json:"project"`
	Repo      string            `json:"repo"`
	Worktrees []ProjectWorktree `json:"worktrees"`
}

// SetupRun is the last run of a project's setup command.
type SetupRun struct {
	Session string        `json:"session"`
	Dir     string        `json:"dir"`
	Command string        `json:"command"`
	Started time.Time     `json:"started"`
	Took    time.Duration `json:"took"`
	Running bool          `json:"running,omitempty"`
	OK      bool          `json:"ok"`
	Error   string        `json:"error,omitempty"`
	Output  string        `json:"output,omitempty"`
}

// ProjectSetup is a project's setup command and its last run.
type ProjectSetup struct {
	Command string    `json:"command"`
	Last    *SetupRun `json:"last,omitempty"`
}

// FileChange is one file a version's branch changes.
type FileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary,omitempty"`
}

// Version is one version of a versions team.
type Version struct {
	Session      string       `json:"session"`
	Name         string       `json:"name"`
	Agent        string       `json:"agent,omitempty"`
	Model        string       `json:"model,omitempty"`
	Branch       string       `json:"branch,omitempty"`
	Exists       bool         `json:"exists"`
	Status       string       `json:"status,omitempty"`
	ReportStatus string       `json:"report_status,omitempty"`
	Summary      string       `json:"summary,omitempty"`
	Ahead        int          `json:"ahead"`
	Changes      int          `json:"changes"`
	Files        []FileChange `json:"files,omitempty"`
	Kept         bool         `json:"kept,omitempty"`
	Error        string       `json:"error,omitempty"`
}

// Lines are the lines a version adds and deletes.
func (v Version) Lines() (added, deleted int) {
	for _, f := range v.Files {
		added += f.Added
		deleted += f.Deleted
	}
	return added, deleted
}

// VersionsState is a versions team's versions.
type VersionsState struct {
	Team       string    `json:"team"`
	Lead       string    `json:"lead"`
	LeadBranch string    `json:"lead_branch,omitempty"`
	Kept       string    `json:"kept,omitempty"`
	Versions   []Version `json:"versions"`
}

// KeepResult is what keeping a version did.
type KeepResult struct {
	Kept     string            `json:"kept"`
	Merged   bool              `json:"merged"`
	Commit   string            `json:"commit,omitempty"`
	Archived []string          `json:"archived"`
	Left     map[string]string `json:"left,omitempty"`
}

// ProjectWorktreeAPI is a source whose Hub lists a project's worktrees,
// keeps its setup command and compares versions.
type ProjectWorktreeAPI interface {
	ProjectWorktrees(ctx context.Context, project string) (ProjectWorktrees, error)
	// PinWorktreePath pins a worktree that has no conversation (Claude
	// Code's own).
	PinWorktreePath(ctx context.Context, path string, on bool) error
	ProjectSetup(ctx context.Context, project string) (ProjectSetup, error)
	SetProjectSetup(ctx context.Context, project, command string) (ProjectSetup, error)
	Versions(ctx context.Context, team string) (VersionsState, error)
	KeepVersion(ctx context.Context, team, session string) (KeepResult, error)
}

var (
	_ ProjectWorktreeAPI = (*Live)(nil)
	_ ProjectWorktreeAPI = (*Mock)(nil)
)

func (a *Agentd) ProjectWorktrees(ctx context.Context, project string) (ProjectWorktrees, error) {
	var out ProjectWorktrees
	err := a.do(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(project)+"/worktrees", nil, &out)
	return out, err
}

func (a *Agentd) PinWorktreePath(ctx context.Context, path string, on bool) error {
	return a.do(ctx, http.MethodPut, "/v1/housekeeping/worktrees/pin", map[string]any{"path": path, "pinned": on}, nil)
}

func (a *Agentd) ProjectSetup(ctx context.Context, project string) (ProjectSetup, error) {
	var out ProjectSetup
	err := a.do(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(project)+"/setup", nil, &out)
	return out, err
}

func (a *Agentd) SetProjectSetup(ctx context.Context, project, command string) (ProjectSetup, error) {
	var out ProjectSetup
	err := a.do(ctx, http.MethodPut, "/v1/projects/"+url.PathEscape(project)+"/setup", map[string]string{"command": command}, &out)
	return out, err
}

func (a *Agentd) Versions(ctx context.Context, team string) (VersionsState, error) {
	var out VersionsState
	err := a.do(ctx, http.MethodGet, "/v1/teams/"+url.PathEscape(team)+"/versions", nil, &out)
	return out, err
}

func (a *Agentd) KeepVersion(ctx context.Context, team, session string) (KeepResult, error) {
	var out KeepResult
	err := a.do(ctx, http.MethodPost, "/v1/teams/"+url.PathEscape(team)+"/versions/keep", map[string]string{"session": session}, &out)
	return out, err
}

func (l *Live) ProjectWorktrees(ctx context.Context, project string) (ProjectWorktrees, error) {
	v, err := l.agentd.ProjectWorktrees(ctx, project)
	return v, oldHub(err)
}

func (l *Live) PinWorktreePath(ctx context.Context, path string, on bool) error {
	return oldHub(l.agentd.PinWorktreePath(ctx, path, on))
}

func (l *Live) ProjectSetup(ctx context.Context, project string) (ProjectSetup, error) {
	v, err := l.agentd.ProjectSetup(ctx, project)
	return v, oldHub(err)
}

func (l *Live) SetProjectSetup(ctx context.Context, project, command string) (ProjectSetup, error) {
	v, err := l.agentd.SetProjectSetup(ctx, project, command)
	return v, oldHub(err)
}

func (l *Live) Versions(ctx context.Context, team string) (VersionsState, error) {
	v, err := l.agentd.Versions(ctx, team)
	return v, oldHub(err)
}

// KeepVersion keeps a version; the team (its members' folders) changed.
func (l *Live) KeepVersion(ctx context.Context, team, session string) (KeepResult, error) {
	v, err := l.agentd.KeepVersion(ctx, team, session)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return v, oldHub(err)
}

// The sample's project worktrees, setup commands and versions are made up
// and kept in memory.
var mockProj = struct {
	sync.Mutex
	setup map[string]string
	kept  map[string]string
}{setup: map[string]string{}, kept: map[string]string{}}

func (m *Mock) ProjectWorktrees(ctx context.Context, project string) (ProjectWorktrees, error) {
	now := time.Now()
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	row := func(id, name, state string, ahead, behind, changes int, ago time.Duration) ProjectWorktree {
		w := ProjectWorktree{Session: id, Name: name, Kind: "paddock", Path: "~/app/.paddock/worktrees/" + id,
			Branch: "paddock/" + slugish(name) + "-" + id, Base: "main", State: state, Exists: true,
			Ahead: ahead, Behind: behind, Changes: changes, LastActive: now.Add(-ago), Pinned: mockWorktrees.pinned[id]}
		if mockWorktrees.gone[id] {
			w.State, w.Exists, w.Changes = WTArchived, false, 0
		}
		return w
	}
	cc := ProjectWorktree{Name: "agent-a1f3", Kind: "claude", Path: "~/app/.claude/worktrees/agent-a1f3", Branch: "worktree-agent-a1f3",
		Base: "main", State: WTIdle, Exists: true, Ahead: 1, LastActive: now.Add(-26 * time.Hour), Pinned: mockWorktrees.pinned["~/app/.claude/worktrees/agent-a1f3"]}
	return ProjectWorktrees{Project: project, Repo: "~/app", Worktrees: []ProjectWorktree{
		row("a1b2c3", "Fix login", WTRunning, 3, 0, 2, 2*time.Minute),
		row("d4e5f6", "Dark mode", WTAsleep, 5, 1, 0, 3*time.Hour),
		row("0718ab", "Tests", WTAsleep, 0, 4, 0, 30*time.Hour),
		cc,
	}}, nil
}

// slugish is the sample's branch slug (lower case, '-' for spaces).
func slugish(s string) string {
	b := []byte{}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b = append(b, byte(r))
		case r >= 'A' && r <= 'Z':
			b = append(b, byte(r-'A'+'a'))
		case len(b) > 0 && b[len(b)-1] != '-':
			b = append(b, '-')
		}
	}
	return string(b)
}

func (m *Mock) PinWorktreePath(ctx context.Context, path string, on bool) error {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.pinned[path] = on
	return nil
}

func (m *Mock) ProjectSetup(ctx context.Context, project string) (ProjectSetup, error) {
	mockProj.Lock()
	defer mockProj.Unlock()
	s := ProjectSetup{Command: mockProj.setup[project]}
	if s.Command != "" {
		s.Last = &SetupRun{Session: "a1b2c3", Command: s.Command, Started: time.Now().Add(-5 * time.Minute), Took: 4200 * time.Millisecond,
			OK: true, Output: "added 214 packages in 4s\n"}
	}
	return s, nil
}

func (m *Mock) SetProjectSetup(ctx context.Context, project, command string) (ProjectSetup, error) {
	mockProj.Lock()
	mockProj.setup[project] = command
	mockProj.Unlock()
	return m.ProjectSetup(ctx, project)
}

func (m *Mock) Versions(ctx context.Context, team string) (VersionsState, error) {
	mockProj.Lock()
	kept := mockProj.kept[team]
	mockProj.Unlock()
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	v := func(id, name, agent, model, summary string, files ...FileChange) Version {
		x := Version{Session: id, Name: name, Agent: agent, Model: model, Branch: "paddock/" + slugish(name) + "-" + id,
			Exists: !mockWorktrees.gone[id], Status: "stopped", ReportStatus: "done", Summary: summary, Ahead: 2, Files: files, Kept: id == kept}
		return x
	}
	return VersionsState{Team: team, Lead: "lead01", LeadBranch: "paddock/dark-mode-lead01", Kept: kept, Versions: []Version{
		v("v1a2b3", "Version 1", "claude", "opus", "CSS variables, one toggle in Settings.",
			FileChange{Path: "web/theme.css", Added: 84, Deleted: 12}, FileChange{Path: "web/settings.tsx", Added: 21, Deleted: 3}),
		v("v4c5d6", "Version 2", "codex", "gpt-5", "A theme provider; follows the system setting.",
			FileChange{Path: "web/theme/provider.tsx", Added: 140}, FileChange{Path: "web/app.tsx", Added: 9, Deleted: 2},
			FileChange{Path: "web/theme.css", Added: 30, Deleted: 30}),
	}}, nil
}

func (m *Mock) KeepVersion(ctx context.Context, team, session string) (KeepResult, error) {
	vs, _ := m.Versions(ctx, team)
	res := KeepResult{Kept: session, Merged: true, Archived: []string{}}
	found := false
	for _, v := range vs.Versions {
		if v.Session == session {
			found = true
		}
	}
	if !found {
		return res, fmt.Errorf("%s is not a version of this team: %w", session, errors.ErrUnsupported)
	}
	mockProj.Lock()
	mockProj.kept[team] = session
	mockProj.Unlock()
	mockWorktrees.Lock()
	for _, v := range vs.Versions {
		if v.Session != session && v.Exists {
			mockWorktrees.gone[v.Session] = true
			res.Archived = append(res.Archived, v.Session)
		}
	}
	mockWorktrees.Unlock()
	m.notify(Change{Kind: "workspace"})
	return res, nil
}
