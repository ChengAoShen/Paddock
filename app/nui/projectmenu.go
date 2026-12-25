package nui

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A project's menu in the sidebar (its "…" and a right-click): start
// agents in it, or take it off the lists. Projects are not a list anyone
// edits (client/projects.go): removing one archives its conversations
// on the Hub, so every device drops it, and touches nothing on the disk.

// ProjectMenu is a project's menu.
func (a *App) ProjectMenu(p client.Project) func(m *Menu) {
	return func(m *Menu) {
		full := Can(a.Workspace(), "full")
		m.MaxWidth(280).Head(p.Name).ID("head")
		m.Item(T("Start agents in this project")).ID("new").Icon("plus").Tooltip(ProjectMark(p)).
			Disabled(p.NoNewWork() || !full).OnClick(func() { a.OpenNew(NewAt{Project: p.ID, Anchor: m.From()}) })
		m.Item(T("Project memory…")).ID("memory").Icon("brain").Tooltip(".paddock/MEMORY.md").
			Disabled(!a.canMemory()).OnClick(func() { a.OpenProjectMemory(p) })
		m.Item(T("Worktrees…")).ID("worktrees").Icon("branch").Tooltip(T("Every worktree of the project, its setup command, and messages from other teams")).
			Disabled(!a.CanProjectWorktrees()).OnClick(func() { a.OpenProjectWorktrees(p) }) // projectsheet.go
		if OpenGoal != nil {
			m.Item(T("Give to the Secretary Bot…")).ID("goal").Icon("stars_2").Tooltip(a.goalHint()).
				Disabled(!full || !a.secretaryOn()).OnClick(func() { OpenGoal(a, client.GoalInput{Project: p.ID}) })
		}
		m.Separator()
		m.Item(T("Remove from list…")).ID("remove").Icon("archive").Tooltip(T("Archives its conversations; files on disk stay")).
			Disabled(!full).OnClick(func() { a.askRemoveProject(p) })
	}
}

// projectMenuOf is ProjectMenu of project id as it is when the menu opens.
func (a *App) projectMenuOf(id string) func(m *Menu) {
	return func(m *Menu) {
		if w := a.Workspace(); w != nil {
			for _, p := range w.Projects {
				if p.ID == id {
					a.ProjectMenu(p)(m)
				}
			}
		}
	}
}

// ProjectMark is the one line under a project whose folder is not there:
// deleted, or on a disk that is not connected now ("" when it is there).
func ProjectMark(p client.Project) string {
	switch {
	case p.Gone:
		return T("Folder no longer exists")
	case p.Away:
		return T("Disk not connected")
	}
	return ""
}

// askRemoveProject confirms "Remove from list": how many conversations it
// archives, and that the files stay.
func (a *App) askRemoveProject(p client.Project) {
	a.OpenDialog(func(open *ui.Signal[bool]) {
		act := NewAction(a)
		type count struct{ all, working int }
		n := Pick(a, func(w *client.Workspace) count {
			ids, working := client.ProjectConversations(w, p.ID)
			return count{len(ids), working}
		})
		Modal(open, T("Remove from list"), 460, func(func()) {
			Para(T("Remove “{0}” from the list?", p.Name))
			Note(func() string {
				if n.Get().all == 1 {
					return T("Its one conversation is archived. You can restore it from Conversations.")
				}
				return T("Its {0} conversations are archived. You can restore them from Conversations.", n.Get().all)
			})
			ui.Show(func() bool { return n.Get().working > 0 }, func() {
				Note(func() string { return T("{0} running now will be stopped first.", n.Get().working) })
			})
			Note(T("Files on disk stay as they are."))
			act.ErrorLine()
		}, dialogFoot(T("Remove"), BtnDestroy, act, nil, func() {
			act.Run(func(ctx context.Context, s client.Source) error { return client.RemoveProject(ctx, s, p.ID) }, func() {
				open.Set(false)
				if a.Router.Query("project") == p.ID {
					a.Router.Replace("/board")
				}
			})
		}))
	})
}
