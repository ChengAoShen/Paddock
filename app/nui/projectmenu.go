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

// projectDialog is the confirm of "Remove from list".
type projectDialog struct {
	d nodeDialog // open, busy, err
	p client.Project
}

// ProjectMenu is a project's menu.
func (a *App) ProjectMenu(p client.Project) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		m.MaxWidth(280)
		head := m.Item(p.Name).ID("head").Disabled(true)
		head.Content(func(x ui.MenuItemContent) {
			ui.Text(x.Context, p.Name).FontSize(FSXs).FontWeight(600).TextColor(x.Muted).SingleLine()
		})
		item := func(id, icon, label string, disabled bool, hint string) *ui.MenuItem {
			it := m.Item(label).ID(id).Disabled(disabled)
			if hint != "" {
				it.Tooltip(hint)
			}
			it.Content(func(x ui.MenuItemContent) {
				ui.Row(x.Context).Gap(8).Children(func() {
					Icon(x.Context, icon, 14)
					ui.Text(x.Context, label).TextColor(x.Text).SingleLine()
				})
			})
			return it
		}
		full := Can(a.Workspace(), "full")
		if item("new", "plus", T("Start agents in this project"), p.NoNewWork() || !full, ProjectMark(p)).Chosen() {
			a.OpenNew(NewAt{Project: p.ID})
		}
		if item("memory", "brain", T("Project memory…"), !a.canMemory(), ".paddock/MEMORY.md").Chosen() {
			a.OpenProjectMemory(p)
		}
		if item("worktrees", "branch", T("Worktrees…"), !a.CanProjectWorktrees(), T("Every worktree of the project, its setup command, and messages from other teams")).Chosen() {
			a.OpenProjectWorktrees(p) // projectsheet.go
		}
		if OpenGoal != nil && item("goal", "stars_2", T("Give to the Secretary Bot…"), !full || !a.secretaryOn(), a.goalHint()).Chosen() {
			OpenGoal(a, client.GoalInput{Project: p.ID})
		}
		m.Separator()
		if item("remove", "archive", T("Remove from list…"), !full, T("Archives its conversations; files on disk stay")).Chosen() {
			a.lists.proj = projectDialog{d: nodeDialog{open: true}, p: p}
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

// ProjectMenuButton is a project row's "…".
func (a *App) ProjectMenuButton(c *ui.Context, p client.Project, size float32) ui.Element {
	k := Tok(c)
	b := ui.ButtonBase(c).Size(size, size).Radius(RBtn - 2).Center().Shrink(0).TextColor(k.Text3).Label(T("More")).Tooltip(T("More"))
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() { Icon(c, "more", size*0.7) })
	b.PopoverMenuButton(a.ProjectMenu(p), MenuLook(c))
	return b
}

// projectOverlay is the confirm of "Remove from list": how many
// conversations it archives, and that the files stay.
func (a *App) projectOverlay(c *ui.Context) {
	pd := &a.lists.proj
	if !pd.d.open {
		return
	}
	k := Tok(c)
	w := a.Workspace()
	if w == nil {
		return
	}
	ids, working := client.ProjectConversations(w, pd.p.ID)
	Modal(c, &pd.d.open, T("Remove from list"), 460, func() {
		ui.Text(c, T("Remove “{0}” from the list?", pd.p.Name)).TextColor(k.Text).Wrap()
		muted := func(s string) { ui.Text(c, s).FontSize(FSSm).TextColor(k.Text2).Wrap() }
		if len(ids) == 1 {
			muted(T("Its one conversation is archived. You can restore it from Conversations."))
		} else {
			muted(T("Its {0} conversations are archived. You can restore them from Conversations.", len(ids)))
		}
		if working > 0 {
			muted(T("{0} running now will be stopped first.", working))
		}
		muted(T("Files on disk stay as they are."))
		if pd.d.err != "" {
			ErrorText(c, pd.d.err)
		}
	}, func() {
		if Btn(c, T("Cancel"), "", BtnDefault, BtnMd).Clicked() {
			pd.d.open = false
		}
		ui.Spacer(c)
		if Btn(c, T("Remove"), "", BtnPrimary, BtnMd).Disabled(pd.d.busy).Clicked() {
			id := pd.p.ID
			a.dlgRun(&pd.d, func(ctx context.Context, s client.Source) error { return client.RemoveProject(ctx, s, id) }, func() {
				if a.Router.Query("project") == id {
					a.Router.Replace("/board")
				}
			})
		}
	})
}
