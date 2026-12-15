package nui

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A team grows with its work (no shape chosen up front): on any agent,
// the Graph's card menu and the conversation's ⋯ offer "Make more
// versions" (this file) and "Add an advisor…". A version is the agent's
// task done again by another agent from the files it started with, in a
// worktree of its own (a fork at its first message: client.ForkInput
// Start); it reports to the team's lead like any teammate, and the person
// keeps the best (merge it, close the others).

// maxMoreVersions is the most versions one choice makes.
const maxMoreVersions = 3

// CanMoreVersions says whether ag's menus offer "Make more versions": an
// agent with a task of its own, on a source that forks, for a device with
// full rights.
func (a *App) CanMoreVersions(w *client.Workspace, ag client.Agent) bool {
	if w == nil || !Can(w, "full") || ag.Draft || ag.Planned || IsHistory(ag) {
		return false
	}
	switch ag.Role {
	case client.RoleSubagent, client.RoleAdvisor, client.RoleSecretary:
		return false
	}
	_, ok := a.Backend().Source().(client.TeamAPI)
	return ok
}

// MoreVersionsMenu is "Make more versions" with its counts, in m.
func (a *App) MoreVersionsMenu(m *ui.Menu, ag client.Agent) {
	MenuLine(m.Submenu(T("Make more versions"), func(m *ui.Menu) {
		for n := 1; n <= maxMoreVersions; n++ {
			label := T("{0} more versions", n)
			if n == 1 {
				label = T("1 more version")
			}
			if m.Item(label).Chosen() {
				a.MoreVersions(ag, n)
			}
		}
	}), "branch", T("Make more versions"), "")
}

// MoreVersions starts n versions of ag's task, named after it.
func (a *App) MoreVersions(ag client.Agent, n int) {
	name := RoleName(ag)
	made := 0
	a.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		for i := range n {
			if _, err := ops.Fork(ctx, ag.ID, client.ForkInput{Start: true, Role: "version", Name: T("{0} · version {1}", name, i+2)}); err != nil {
				return err
			}
			made++
		}
		return nil
	}, func() {
		if made > 0 {
			a.Toast(T("Versions started: {0}. Each reports to the team's lead.", made))
		}
	})
}
