package settings

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const (
	wtPreviewKey = "worktree-preview"
	wtHistoryKey = "worktree-history"
)

// ruleTitle is an auto-clean condition's name in Settings.
func ruleTitle(rule string) string {
	switch rule {
	case client.CleanupMemberMerged:
		return nui.T("A teammate finished and its branch merged cleanly")
	case client.CleanupMerged:
		return nui.T("All its commits are merged")
	case client.CleanupUnchanged:
		return nui.T("Unchanged for a day")
	case client.CleanupInactive:
		return nui.T("Inactive for 30 days")
	}
	return rule
}

// blockerText is why a worktree folder is kept, in words.
func blockerText(b client.WorktreeBlocker) string {
	switch b.Code {
	case "agent_running":
		return nui.T("Its agent is running")
	case "terminal_open":
		return nui.T("A terminal is open")
	case "uncommitted":
		return nui.T("Uncommitted changes")
	case "unmerged":
		return nui.T("Commits not merged")
	case "ignored_files":
		return nui.T("Ignored files only it has: {0}", strings.Join(b.Files, ", "))
	case "in_use":
		return nui.T("Another conversation uses it")
	case "unsaved_deliverables":
		return nui.T("Unsaved deliverable changes")
	case "pinned":
		return nui.T("Pinned by you")
	case "locked":
		return nui.T("Locked by a running process")
	case "team_worktrees":
		return nui.T("Its team's other folders are left")
	}
	return nui.T("Git state unknown")
}

// worktreeSection is Settings' "Worktree folders": the cleanup conditions,
// what they would remove now and what keeps the rest, and the last runs
// (GET /v1/housekeeping/worktrees/preview, /history; PUT /v1/reclaim).
// Only with full permission, on a source whose Hub has them.
func worktreeSection(c *ui.Context, p *nui.Page) {
	if !nui.Can(p.Workspace(), "full") {
		return
	}
	if _, ok := p.App.Backend().Source().(client.WorktreeAPI); !ok {
		return
	}
	pv := nui.Load(p.App, wtPreviewKey, func(ctx context.Context, s client.Source) (client.WorktreePreview, error) {
		w, ok := s.(client.WorktreeAPI)
		if !ok {
			return client.WorktreePreview{}, client.ErrUnsupported
		}
		return w.WorktreePreview(ctx)
	})
	if !pv.Ready || pv.Err != nil {
		return
	}
	reload := func() {
		p.App.Reload(wtPreviewKey)
		p.App.Reload(wtHistoryKey)
		p.App.Reload(switchesKey)
	}
	group(c, nui.T("Worktree folders"), func() {
		tipRow(c, nui.T("Clean up worktree folders automatically"), nui.T("Off, none of the conditions below applies."), func() {
			on := nui.Chosen(p.App, wtPreviewKey+":auto", pv.Value.AutoClean)
			if nui.Toggle(c, &on).Label(nui.T("Clean up worktree folders automatically")).Changed() {
				done := nui.Choose(p.App, wtPreviewKey+":auto", !on, on)
				p.App.DoErr(func(ctx context.Context, s client.Source) error {
					am, ok := s.(client.SettingsAPI)
					if !ok {
						return client.ErrUnsupported
					}
					return am.SetHubSwitches(ctx, nil, &on)
				}, func(err error) { done(err); reload() })
			}
		})
		for _, rule := range client.CleanupOrder {
			title := ruleTitle(rule)
			tipRow(c, title, nui.T("Waits an hour after the last activity; anything that would lose work keeps it."), func() {
				on := nui.Chosen(p.App, wtPreviewKey+":"+rule, pv.Value.Cleanup[rule])
				if nui.Toggle(c, &on).Label(title).Changed() {
					done := nui.Choose(p.App, wtPreviewKey+":"+rule, !on, on)
					p.App.DoErr(func(ctx context.Context, s client.Source) error {
						w, ok := s.(client.WorktreeAPI)
						if !ok {
							return client.ErrUnsupported
						}
						return w.SetCleanupCondition(ctx, rule, on)
					}, func(err error) { done(err); reload() })
				}
			})
		}
	})
	var gone, kept []client.WorktreeCheck
	for _, w := range pv.Value.Worktrees {
		switch {
		case w.Removable():
			gone = append(gone, w)
		case w.Condition != "" || len(w.Blockers) > 0:
			kept = append(kept, w)
		}
	}
	group(c, nui.T("Preview"), func() {
		if len(gone) == 0 && len(kept) == 0 {
			nui.SettingRow(c, nui.T("Nothing to clean up"), "", nil)
		}
		for _, w := range gone {
			nui.SettingRow(c, w.Name, w.Branch, func() { nui.Faint(c, nui.T("Would go: {0}", ruleTitle(w.Condition))) })
		}
		for _, w := range kept {
			var why []string
			for _, b := range w.Blockers {
				why = append(why, blockerText(b))
			}
			nui.SettingRow(c, w.Name, strings.Join(why, " · "), func() { nui.Faint(c, nui.T("Kept")) })
		}
	})
	history(c, p)
}

// history is the last auto-clean runs that did or kept something.
func history(c *ui.Context, p *nui.Page) {
	d := nui.Load(p.App, wtHistoryKey, func(ctx context.Context, s client.Source) ([]client.WorktreeRun, error) {
		w, ok := s.(client.WorktreeAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return w.WorktreeHistory(ctx)
	})
	if !d.Ready || d.Err != nil || len(d.Value) == 0 {
		return
	}
	runs := d.Value
	if len(runs) > 10 {
		runs = runs[:10]
	}
	group(c, nui.T("History"), func() {
		for _, r := range runs {
			var names []string
			for _, w := range r.Removed {
				names = append(names, w.Name)
			}
			title := nui.T("Removed {0}, kept {1}", fmt.Sprint(len(r.Removed)), fmt.Sprint(len(r.Blocked)))
			nui.SettingRow(c, title, strings.Join(names, ", "), func() { nui.Faint(c, nui.AgoText(r.Time)) })
		}
	})
}
