package nui

import (
	"context"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Cleaning a team's member worktrees ("Clean up finished members'
// copies…", internal/team reclaim.go): each member's worktree with what
// removing it would lose. Only a clean, merged one is ticked; the others
// say why and are removed only when the person ticks them.

// AsleepText is the state of an agent the Hub put to sleep (its program
// stopped after it sat idle, to free the machine): idle, or done when its
// last report finished it. Sleep is the Hub's housekeeping, not a state
// the person acts on: a message brings it back, so it reads as idle.
func AsleepText(ag client.Agent) string {
	if ag.ReportStatus == "done" || ag.ReportStatus == "failed" {
		return T("Done")
	}
	return T("Idle")
}

// mergeWord follows an asleep member's state with what became of its
// branch (" · merged", " · waiting to merge"); "" when nothing.
func mergeWord(ag client.Agent) string {
	switch {
	case ag.Merge == nil:
		return ""
	case ag.Merge.State == client.MergeMerged:
		return " · " + T("merged")
	}
	return " · " + T("waiting to merge")
}

// MergeText says what became of a finished member's branch (the hover
// card's line): merged into its lead's, or waiting and why; "" when
// Paddock has not tried.
func MergeText(ag client.Agent) string {
	switch {
	case ag.Merge == nil:
		return ""
	case ag.Merge.State == client.MergeMerged:
		return T("Merged into {0}", ag.Merge.IntoBranch)
	case len(ag.Merge.Conflicts) > 0:
		return T("Waiting to merge: conflicts in {0}", strings.Join(ag.Merge.Conflicts, ", "))
	}
	return T("Waiting to merge")
}

// CanCleanWorktrees: the source can clean a team's member worktrees.
func (a *App) CanCleanWorktrees() bool {
	_, ok := a.b.Source().(client.TeamAPI)
	return ok
}

// OpenCleanWorktrees opens the clean dialog of a task (a team) and
// checks its member worktrees.
func (a *App) OpenCleanWorktrees(task, title string) {
	items := ui.NewSignalFunc([]client.MemberWorktree(nil), nil)
	ticked := ui.NewSignalFunc(map[string]bool{}, maps.Equal[map[string]bool])
	check, remove := NewAction(a), NewAction(a)
	clean := func(act *Action, dry bool, sessions []string, then func(items []client.MemberWorktree)) {
		var out []client.MemberWorktree
		act.Run(func(ctx context.Context, src client.Source) (err error) {
			cl, ok := src.(client.TeamAPI)
			if !ok {
				return client.ErrUnsupported
			}
			out, err = cl.CleanWorktrees(ctx, task, dry, sessions)
			return err
		}, func() { then(out) })
	}
	list := func() {
		clean(check, true, nil, func(out []client.MemberWorktree) {
			on := map[string]bool{}
			for _, w := range out {
				on[w.Session] = w.Safe // only a clean, merged one is ticked
			}
			items.Set(out)
			ticked.Set(on)
		})
	}
	chosen := func() []string {
		var out []string
		for _, w := range items.Get() {
			if ticked.Get()[w.Session] {
				out = append(out, w.Session)
			}
		}
		return out
	}
	a.OpenDialog(func(open *ui.Signal[bool]) {
		k := Tok()
		Modal(open, T("Clean up finished members' copies"), 560, func(func()) {
			ui.Column().Style(s.Gap(10)).Children(func() {
				Note(T("Each member works in its own copy of the project (a git worktree). Removing a copy keeps its conversation."))
				line := func(text string) { ui.Text(text).Style(s.FontSize(FSSm), s.TextColor(k.Text3)) }
				ui.Show(check.Busy, func() { line(T("Checking the copies…")) }, func() {
					ui.Show(func() bool { return len(items.Get()) == 0 && check.Err.Get() == "" }, func() { line(T("No member has a copy on this machine.")) })
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.For(items, func(w client.MemberWorktree) string { return w.Session }, func(w client.MemberWorktree) { cleanRow(w, ticked) })
				})
				check.ErrorLine()
				remove.ErrorLine()
			})
		}, func(done func()) {
			Btn(T("Cancel"), "", BtnDefault, BtnMd).OnClick(done)
			Btn(func() string {
				if n := len(chosen()); n > 0 {
					return copies(n, "Remove 1 copy", "Remove {0} copies")
				}
				return T("Remove copies")
			}, "", BtnDestroy, BtnMd).Disabled(func() bool { return remove.Busy.Get() || check.Busy.Get() || len(chosen()) == 0 }).OnClick(func() {
				asked := chosen()
				clean(remove, false, asked, func(out []client.MemberWorktree) {
					n := 0
					for _, w := range out {
						if w.Removed {
							n++
						} else if w.Error != "" && slices.Contains(asked, w.Session) {
							remove.Err.Set(w.Name + ": " + w.Error)
							list()
							return
						}
					}
					done()
					a.Toast(copies(n, "Removed 1 copy", "Removed {0} copies"))
				})
			})
		}, Busy(remove.Busy))
	})
	list()
}

// copies says n copies in one of two forms (English has a singular).
func copies(n int, one, many string) string {
	if n == 1 {
		return T(one)
	}
	return T(many, n)
}

// cleanWhy is what removing w would lose, in a few words ("" when nothing).
func cleanWhy(w client.MemberWorktree) string {
	switch {
	case w.Blocked == "running":
		return T("Still working")
	case w.Blocked != "":
		return T("Cannot check it: {0}", w.Error)
	case w.Changes > 0 && w.Unmerged > 0:
		return T("Has uncommitted changes") + " · " + T("{0} commits not merged", w.Unmerged)
	case w.Changes > 0:
		return T("Has uncommitted changes")
	case w.Unmerged > 0:
		return T("{0} commits not merged", w.Unmerged)
	}
	return ""
}

func cleanRow(w client.MemberWorktree, ticked *ui.Signal[map[string]bool]) {
	k := Tok()
	on := func() bool { return ticked.Get()[w.Session] }
	ui.Row().Style(s.Gap(10), s.Padding(8, 4), s.Align(s.Start), s.MinWidth(0)).Children(func() {
		CheckBox(on, T("Remove the copy of {0}", w.Name), func(on bool) {
			m := maps.Clone(ticked.Peek())
			m[w.Session] = on
			ticked.Set(m)
		}).Style(s.Margin(2, 0, 0, 0)).Disabled(w.Blocked != "")
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
				ui.Text(w.Name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
				if w.Branch != "" {
					ui.Text(w.Branch).Style(s.FontSize(FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.MinWidth(0)).Tooltip(w.Branch)
				}
			})
			ui.Text(w.Path).Style(s.FontSize(FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.MinWidth(0)).Tooltip(w.Path)
			switch why := cleanWhy(w); {
			case why == "":
				Note(T("Clean and merged"))
			case w.Blocked != "":
				Note(why)
			default:
				Note(why).Style(s.TextColor(k.OrangeFG))
			}
			if w.Blocked == "" && !w.Safe {
				warn := T("Its branch and commits stay; only the copy goes.")
				if w.Changes > 0 {
					warn = T("The uncommitted changes will be lost.")
				}
				ui.Show(on, func() { Note(warn).Style(s.TextColor(k.RedFG)) })
			}
		})
	})
}
