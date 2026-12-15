package sample

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"paddock/app/client"
)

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
func (m *Mock) CleanWorktrees(ctx context.Context, taskID string, dryRun bool, remove []string) ([]client.MemberWorktree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []client.MemberWorktree
	i := 0
	for _, a := range m.st.ws.Agents {
		if a.TaskID != taskID || a.Role == client.RoleLead || a.NotInTeamStatus() || a.Branch == "" {
			continue
		}
		w := client.MemberWorktree{Session: a.ID, Name: a.Name, Branch: a.Branch,
			Path: "~/code/" + strings.ReplaceAll(strings.ToLower(taskID), " ", "-") + "/.paddock/worktrees/" + a.ID}
		switch {
		case a.Status == client.StatusRunning || a.Status == client.StatusWaiting:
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

// The sample's: idle members are put to sleep (stopped, asleep), their
// conversations kept, as the Hub's dismiss does.
func (m *Mock) CloseIdleMembers(ctx context.Context, team string) error {
	_, err := m.sleepMembers(team, "")
	return err
}

func (m *Mock) CloseAllIdle(ctx context.Context) (int, error) {
	return m.sleepMembers("", "")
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
		if (team != "" && a.TaskID != team) || a.Role == client.RoleLead || a.NotInTeamStatus() || a.ParentID == "" {
			continue
		}
		if session != "" && a.ID != session || session == "" && a.Status != client.StatusIdle {
			continue
		}
		a.Status, a.Asleep = client.StatusStopped, true
		if d := m.st.sessions[a.ID]; d != nil {
			d.Busy = false
		}
		n++
	}
	if session != "" && n == 0 {
		return 0, fmt.Errorf("no member %s in this team", session)
	}
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	return n, nil
}
