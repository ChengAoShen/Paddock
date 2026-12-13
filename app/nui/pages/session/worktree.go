package session

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// worktreeItems are a conversation's worktree lines in the ⋯'s More
// (docs/WORKTREES.md): archive the folder (the branch and the
// conversation stay; opening it again makes the folder again), delete
// folder and branch, and pin it so no auto-clean rule takes it. What
// would lose work is asked about first.
func worktreeItems(m *ui.Menu, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	a := d.Agent
	if !a.Worktree || !nui.Can(w, "full") {
		return
	}
	if _, ok := p.App.Backend().Source().(client.WorktreeAPI); !ok {
		return
	}
	ws := nui.Load(p.App, "worktree:"+a.ID, func(ctx context.Context, s client.Source) (client.WorktreeState, error) {
		return s.(client.WorktreeAPI).SessionWorktree(ctx, a.ID)
	})
	reload := func() { p.App.Reload("worktree:" + a.ID); p.App.Reload("session:" + a.ID) }
	// run tries op; refused for what it would lose, it asks and runs it
	// again confirmed.
	run := func(op func(ctx context.Context, wt client.WorktreeAPI, confirm bool) error, ok string) {
		p.App.DoErr(func(ctx context.Context, s client.Source) error {
			return op(ctx, s.(client.WorktreeAPI), false)
		}, func(err error) {
			if err != nil && strings.Contains(err.Error(), "confirm") {
				ask(st, nui.T("This would lose work: {0}. Go on?", nui.ErrText(err)), ok, func() {
					p.App.Do(func(ctx context.Context, s client.Source) error {
						return op(ctx, s.(client.WorktreeAPI), true)
					}, reload)
				})
				return
			}
			reload()
		})
	}
	exists, pinned := true, false
	if ws.Ready && ws.Err == nil {
		exists, pinned = ws.Value.Exists, ws.Value.Pinned
	}
	// One line in More, its three choices a submenu: the ⋯ keeps about
	// twelve lines (SPEC §4).
	label := nui.T("Worktree")
	nui.MenuLine(m.Submenu(label, func(m *ui.Menu) { worktreeChoices(m, p, st, a, run, reload, exists, pinned) }), "folder", label, "")
}

// worktreeChoices are the worktree submenu's lines: archive, delete, pin.
func worktreeChoices(m *ui.Menu, p *nui.Page, st *state, a client.Agent, run func(func(context.Context, client.WorktreeAPI, bool) error, string), reload func(), exists, pinned bool) {
	if exists {
		archive := nui.T("Archive worktree")
		if nui.MenuLine(m.Item(archive), "archive", archive, nui.T("The branch and conversation stay")).Chosen() {
			run(func(ctx context.Context, wt client.WorktreeAPI, c bool) error {
				_, err := wt.ArchiveWorktree(ctx, a.ID, c)
				return err
			}, archive)
		}
	}
	del := nui.T("Delete worktree")
	if nui.MenuLine(m.Item(del).Danger(), "trash", del, nui.T("Folder and branch")).Chosen() {
		run(func(ctx context.Context, wt client.WorktreeAPI, c bool) error {
			_, err := wt.DeleteWorktree(ctx, a.ID, c)
			return err
		}, del)
	}
	pin := nui.T("Pin worktree")
	if nui.MenuLine(m.Item(pin).Checked(pinned), "pin", pin, "").Chosen() {
		p.App.Do(func(ctx context.Context, s client.Source) error {
			_, err := s.(client.WorktreeAPI).PinWorktree(ctx, a.ID, !pinned)
			return err
		}, reload)
	}
}
