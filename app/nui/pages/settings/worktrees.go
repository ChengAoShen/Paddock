package settings

import (
	"context"
	"reflect"
	"strings"
	"time"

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

// worktrees is "Worktree folders": the cleanup conditions, what they would
// remove now and what keeps the rest, and the last runs (GET
// /v1/housekeeping/worktrees/preview, /history; PUT /v1/reclaim). Only
// with full permission, on a source whose Hub has them.
func (p *page) worktrees() {
	if !has[client.WorktreeAPI](p) {
		return
	}
	d := load(p, wtPreviewKey, func(ctx context.Context, api client.WorktreeAPI) (client.WorktreePreview, error) {
		return api.WorktreePreview(ctx)
	})
	runs := load(p, wtHistoryKey, func(ctx context.Context, api client.WorktreeAPI) ([]client.WorktreeRun, error) {
		return api.WorktreeHistory(ctx)
	})
	ui.Show(func() bool { return nui.Can(p.Workspace(), "full") && good(d)() }, func() {
		group(nui.T("Worktree folders"), func() {
			auto := choice[bool]{p, wtPreviewKey + ":auto", func() bool { return d.Value().AutoClean }}
			label := nui.T("Clean up worktree folders automatically")
			tipRow(label, nui.T("Off, none of the conditions below applies."), func() {
				nui.Toggle(auto.get, func(on bool) {
					put(auto, on, func(ctx context.Context, api client.SettingsAPI) error { return api.SetHubSwitches(ctx, nil, &on) }, wtPreviewKey, wtHistoryKey, switchesKey)
				}).Label(label)
			})
			for _, rule := range client.CleanupOrder {
				at := choice[bool]{p, wtPreviewKey + ":" + rule, func() bool { return d.Value().Cleanup[rule] }}
				tipRow(ruleTitle(rule), nui.T("Waits an hour after the last activity; anything that would lose work keeps it."), func() {
					nui.Toggle(at.get, func(on bool) {
						put(at, on, func(ctx context.Context, api client.WorktreeAPI) error { return api.SetCleanupCondition(ctx, rule, on) }, wtPreviewKey, wtHistoryKey, switchesKey)
					}).Label(ruleTitle(rule))
				})
			}
		})
		folders := func() []line { return folderLines(d.Value().Worktrees) }
		group(nui.T("Preview"), func() {
			ui.Show(func() bool { return len(folders()) == 0 }, func() { nui.SettingRow(nui.T("Nothing to clean up"), "", nil) })
			lines(folders)
		})
		// The last auto-clean runs that did or kept something.
		history := func() []line { return p.runLines(runs.Value()) }
		ui.Show(func() bool { return len(history()) > 0 }, func() { group(nui.T("History"), func() { lines(history) }) })
	})
}

// line is a row that only says something.
type line struct{ key, title, sub, end string }

func lines(list func() []line) {
	rows := ui.NewMemoFunc(list, func(x, y []line) bool { return reflect.DeepEqual(x, y) })
	ui.For(rows, func(l line) string { return l.key }, func(l line) {
		nui.SettingRow(l.title, l.sub, func() { nui.Faint(l.end) })
	})
}

// folderLines are the worktree folders: those that would go, then those
// kept and why.
func folderLines(list []client.WorktreeCheck) []line {
	var gone, kept []line
	for _, w := range list {
		switch {
		case w.Removable():
			gone = append(gone, line{w.Path, w.Name, w.Branch, nui.T("Would go: {0}", ruleTitle(w.Condition))})
		case w.Condition != "" || len(w.Blockers) > 0:
			var why []string
			for _, b := range w.Blockers {
				why = append(why, blockerText(b))
			}
			kept = append(kept, line{w.Path, w.Name, strings.Join(why, " · "), nui.T("Kept")})
		}
	}
	return append(gone, kept...)
}

// runLines are the newest runs, ten at most.
func (p *page) runLines(runs []client.WorktreeRun) []line {
	p.Workspace() // their times move on with it
	var out []line
	for _, r := range runs[:min(len(runs), 10)] {
		var names []string
		for _, w := range r.Removed {
			names = append(names, w.Name)
		}
		out = append(out, line{r.Time.Format(time.RFC3339Nano), nui.T("Removed {0}, kept {1}", len(r.Removed), len(r.Blocked)), strings.Join(names, ", "), nui.AgoText(r.Time)})
	}
	return out
}
