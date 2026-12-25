package session

import (
	"context"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// worktreeItems are a conversation's worktree lines in the ⋯'s More
// (docs/WORKTREES.md), one line with its choices in a submenu: archive the
// folder (the branch and the conversation stay; opening it again makes the
// folder again), delete folder and branch, and pin it so no auto-clean rule
// takes it. What would lose work is asked about first.
func (cv *convo) worktreeItems(m *nui.Menu) {
	a := cv.d().Agent
	if _, ok := cv.app.Backend().Source().(client.WorktreeAPI); !ok || !a.Worktree {
		return
	}
	reload := func() { cv.app.Reload("worktree:" + a.ID); cv.reload() }
	// run tries op; refused for what it would lose, it asks and runs it
	// again confirmed.
	run := func(ok string, op func(ctx context.Context, wt client.WorktreeAPI, confirm bool) error) func() {
		return func() {
			cv.app.DoErr(func(ctx context.Context, src client.Source) error { return op(ctx, src.(client.WorktreeAPI), false) }, func(err error) {
				if err != nil && strings.Contains(err.Error(), "confirm") {
					cv.app.Ask(nui.T("This would lose work: {0}. Go on?", nui.ErrText(err)), ok, func() {
						cv.app.Do(func(ctx context.Context, src client.Source) error { return op(ctx, src.(client.WorktreeAPI), true) }, reload)
					})
					return
				}
				reload()
			})
		}
	}
	m.Submenu(nui.T("Worktree"), func(m *nui.Menu) {
		exists, pinned := true, false
		if ws := cv.worktree.Get(); ws.Ready && ws.Err == nil {
			exists, pinned = ws.Value.Exists, ws.Value.Pinned
		}
		if exists {
			archive := nui.T("Archive worktree")
			m.Item(archive).Icon("archive").Sub(nui.T("The branch and conversation stay")).OnClick(run(archive, func(ctx context.Context, wt client.WorktreeAPI, c bool) error {
				_, err := wt.ArchiveWorktree(ctx, a.ID, c)
				return err
			}))
		}
		del := nui.T("Delete worktree")
		m.Item(del).Icon("trash").Sub(nui.T("Folder and branch")).Danger().OnClick(run(del, func(ctx context.Context, wt client.WorktreeAPI, c bool) error {
			_, err := wt.DeleteWorktree(ctx, a.ID, c)
			return err
		}))
		m.Item(nui.T("Pin worktree")).Checked(pinned).Icon("pin").OnClick(func() {
			cv.app.Do(func(ctx context.Context, src client.Source) error {
				_, err := src.(client.WorktreeAPI).PinWorktree(ctx, a.ID, !pinned)
				return err
			}, reload)
		})
	}).Icon("folder")
}

// loadWorktree reads whether the conversation's worktree is there and
// pinned; nothing for one without.
func (cv *convo) loadWorktree() *nui.Loaded[client.WorktreeState] {
	return nui.LoadLatest(cv.p, func() (string, nui.Fetch[client.WorktreeState]) {
		if _, ok := cv.app.Backend().Source().(client.WorktreeAPI); !ok || !cv.ag.Get().Worktree || !cv.full {
			return "", nil
		}
		return "worktree:" + cv.id, func(ctx context.Context, src client.Source) (client.WorktreeState, error) {
			return src.(client.WorktreeAPI).SessionWorktree(ctx, cv.id)
		}
	})
}
