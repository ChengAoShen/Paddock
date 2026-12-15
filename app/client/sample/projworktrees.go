package sample

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"paddock/app/client"
)

// The sample's project worktrees, setup commands and versions are made up
// and kept in memory.
var mockProj = struct {
	sync.Mutex
	setup map[string]string
	kept  map[string]string
}{setup: map[string]string{}, kept: map[string]string{}}

func (m *Mock) ProjectWorktrees(ctx context.Context, project string) (client.ProjectWorktrees, error) {
	now := time.Now()
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	row := func(id, name, state string, ahead, behind, changes int, ago time.Duration) client.ProjectWorktree {
		w := client.ProjectWorktree{Session: id, Name: name, Kind: "paddock", Path: "~/app/.paddock/worktrees/" + id,
			Branch: "paddock/" + slugish(name) + "-" + id, Base: "main", State: state, Exists: true,
			Ahead: ahead, Behind: behind, Changes: changes, LastActive: now.Add(-ago), Pinned: mockWorktrees.pinned[id]}
		if mockWorktrees.gone[id] {
			w.State, w.Exists, w.Changes = client.WTArchived, false, 0
		}
		return w
	}
	cc := client.ProjectWorktree{Name: "agent-a1f3", Kind: "claude", Path: "~/app/.claude/worktrees/agent-a1f3", Branch: "worktree-agent-a1f3",
		Base: "main", State: client.WTIdle, Exists: true, Ahead: 1, LastActive: now.Add(-26 * time.Hour), Pinned: mockWorktrees.pinned["~/app/.claude/worktrees/agent-a1f3"]}
	return client.ProjectWorktrees{Project: project, Repo: "~/app", Worktrees: []client.ProjectWorktree{
		row("a1b2c3", "Fix login", client.WTRunning, 3, 0, 2, 2*time.Minute),
		row("d4e5f6", "Dark mode", client.WTAsleep, 5, 1, 0, 3*time.Hour),
		row("0718ab", "Tests", client.WTAsleep, 0, 4, 0, 30*time.Hour),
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

func (m *Mock) ProjectSetup(ctx context.Context, project string) (client.ProjectSetup, error) {
	mockProj.Lock()
	defer mockProj.Unlock()
	s := client.ProjectSetup{Command: mockProj.setup[project]}
	if s.Command != "" {
		s.Last = &client.SetupRun{Session: "a1b2c3", Command: s.Command, Started: time.Now().Add(-5 * time.Minute), Took: 4200 * time.Millisecond,
			OK: true, Output: "added 214 packages in 4s\n"}
	}
	return s, nil
}

func (m *Mock) SetProjectSetup(ctx context.Context, project, command string) (client.ProjectSetup, error) {
	mockProj.Lock()
	mockProj.setup[project] = command
	mockProj.Unlock()
	return m.ProjectSetup(ctx, project)
}

func (m *Mock) Versions(ctx context.Context, team string) (client.VersionsState, error) {
	mockProj.Lock()
	kept := mockProj.kept[team]
	mockProj.Unlock()
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	v := func(id, name, agent, model, summary string, files ...client.FileChange) client.Version {
		x := client.Version{Session: id, Name: name, Agent: agent, Model: model, Branch: "paddock/" + slugish(name) + "-" + id,
			Exists: !mockWorktrees.gone[id], Status: "stopped", ReportStatus: "done", Summary: summary, Ahead: 2, Files: files, Kept: id == kept}
		return x
	}
	return client.VersionsState{Team: team, Lead: "lead01", LeadBranch: "paddock/dark-mode-lead01", Kept: kept, Versions: []client.Version{
		v("v1a2b3", "Version 1", "claude", "opus", "CSS variables, one toggle in Settings.",
			client.FileChange{Path: "web/theme.css", Added: 84, Deleted: 12}, client.FileChange{Path: "web/settings.tsx", Added: 21, Deleted: 3}),
		v("v4c5d6", "Version 2", "codex", "gpt-5", "A theme provider; follows the system setting.",
			client.FileChange{Path: "web/theme/provider.tsx", Added: 140}, client.FileChange{Path: "web/app.tsx", Added: 9, Deleted: 2},
			client.FileChange{Path: "web/theme.css", Added: 30, Deleted: 30}),
	}}, nil
}

func (m *Mock) KeepVersion(ctx context.Context, team, session string) (client.KeepResult, error) {
	vs, _ := m.Versions(ctx, team)
	res := client.KeepResult{Kept: session, Merged: true, Archived: []string{}}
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
	m.notify(client.Change{Kind: "workspace"})
	return res, nil
}
