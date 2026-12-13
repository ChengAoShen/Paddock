package nui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Cleaning a team's member worktrees ("Clean up finished members'
// copies…", internal/team reclaim.go): each member's worktree with what
// removing it would lose. Only a clean, merged one is ticked; the others
// say why and are removed only when the person ticks them.

// asleepTip says what an asleep member is.
const asleepTip = "Its program was stopped after it sat idle, to free the machine. Its conversation stays; a message wakes it."

// AsleepText is an asleep member's state: done and asleep when its last
// report finished it, else asleep.
func AsleepText(ag client.Agent) string {
	if ag.ReportStatus == "done" || ag.ReportStatus == "failed" {
		return T("Done · asleep")
	}
	return T("Asleep")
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

// AgentDot is an agent's status dot: an asleep member's is the quiet
// filled dot of finished work, not the ring of a stopped one.
func AgentDot(c *ui.Context, ag client.Agent, size float32) ui.Element {
	if ag.Asleep {
		return Dot(c, Tok(c).Gray, size).Tooltip(AsleepText(ag) + ". " + T(asleepTip))
	}
	if ag.Background {
		return StatusDot(c, client.StatusRunning, size).Tooltip(T("Running in the background"))
	}
	return StatusDot(c, ag.Shown(), size)
}

// cleanState is the App's state of the clean dialog.
type cleanState struct {
	open    bool
	task    string
	title   string
	loading bool
	busy    bool
	err     string
	items   []client.MemberWorktree
	ticked  []bool
}

// CanCleanWorktrees: the source can clean a team's member worktrees.
func (a *App) CanCleanWorktrees() bool {
	_, ok := a.b.Source().(client.TeamAPI)
	return ok
}

// OpenCleanWorktrees opens the clean dialog of a task (a team) and
// checks its member worktrees.
func (a *App) OpenCleanWorktrees(task, title string) {
	a.clean = cleanState{open: true, task: task, title: title, loading: true}
	a.cleanRun(true, nil)
}

// cleanRun lists (dry) or removes the named worktrees.
func (a *App) cleanRun(dry bool, remove []string) {
	d := &a.clean
	task := d.task
	src := a.b.Source()
	d.busy, d.err = !dry, ""
	exec := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		var items []client.MemberWorktree
		err := client.ErrUnsupported
		if cl, ok := src.(client.TeamAPI); ok {
			items, err = cl.CleanWorktrees(ctx, task, dry, remove)
		}
		cancel()
		a.Update(func() {
			if a.clean.task != task || !a.clean.open {
				return
			}
			d.loading, d.busy = false, false
			if err != nil {
				d.err = failText(err)
				return
			}
			if !dry {
				n, failed := 0, ""
				for _, w := range items {
					if w.Removed {
						n++
					} else if w.Error != "" && slices.Contains(remove, w.Session) {
						failed = w.Name + ": " + w.Error
					}
				}
				if failed != "" {
					d.err = failed
					a.cleanRun(true, nil)
					return
				}
				d.open = false
				a.Toast(copies(n, "Removed 1 copy", "Removed {0} copies"))
				a.reloadWorkspace()
				return
			}
			d.items, d.ticked = items, make([]bool, len(items))
			for i, w := range items {
				d.ticked[i] = w.Safe
			}
		})
	}
	if a.opts.Sync {
		exec()
		return
	}
	go exec()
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

// cleanOverlay builds the clean dialog over the frame.
func (a *App) cleanOverlay(c *ui.Context) {
	d := &a.clean
	if !d.open {
		return
	}
	k := Tok(c)
	n := 0
	var remove []string
	for i, on := range d.ticked {
		if on && i < len(d.items) {
			n++
			remove = append(remove, d.items[i].Session)
		}
	}
	title := T("Clean up finished members' copies")
	SheetDialog(c, &d.open, title, 560, func() {
		ui.Column(c).Gap(10).Children(func() { a.cleanBody(c, k, d) })
	}, func() {
		a.cleanFoot(c, d, n, remove)
	}, Busy(d.busy))
}

func (a *App) cleanBody(c *ui.Context, k *Tokens, d *cleanState) {
	ui.Text(c, T("Each member works in its own copy of the project (a git worktree). Removing a copy keeps its conversation.")).
		FontSize(FSSm).TextColor(k.Text2).Wrap()
	switch {
	case d.loading:
		ui.Text(c, T("Checking the copies…")).FontSize(FSSm).TextColor(k.Text3)
	case len(d.items) == 0 && d.err == "":
		ui.Text(c, T("No member has a copy on this machine.")).FontSize(FSSm).TextColor(k.Text3)
	}
	ui.Column(c).Gap(2).Children(func() {
		for i := range d.items {
			a.cleanRow(c, k, d, i)
		}
	})
	if d.err != "" {
		ErrorText(c, d.err)
	}
}

func (a *App) cleanFoot(c *ui.Context, d *cleanState, n int, remove []string) {
	if Btn(c, T("Cancel"), "", BtnDefault, BtnMd).Clicked() {
		d.open = false
	}
	ui.Spacer(c)
	label := T("Remove copies")
	if n > 0 {
		label = copies(n, "Remove 1 copy", "Remove {0} copies")
	}
	if Btn(c, label, "", BtnPrimary, BtnMd).Disabled(d.busy || d.loading || n == 0).Clicked() {
		a.cleanRun(false, remove)
	}
}

func (a *App) cleanRow(c *ui.Context, k *Tokens, d *cleanState, i int) {
	w := d.items[i]
	why := cleanWhy(w)
	ui.Row(c.Key("wt:"+w.Session)).Gap(10).Padding(8, 4).AlignItems(ui.Start).MinWidth(0).Children(func() {
		box := CheckBox(c, &d.ticked[i], T("Remove the copy of {0}", w.Name)).Margin(2, 0, 0, 0)
		if w.Blocked != "" {
			box.Disabled(true)
		}
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				ui.Text(c, w.Name).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
				if w.Branch != "" {
					ui.Text(c, w.Branch).FontSize(FSXs).TextColor(k.Text3).SingleLine().MinWidth(0).Tooltip(w.Branch)
				}
			})
			ui.Text(c, w.Path).FontSize(FSXs).TextColor(k.Text3).SingleLine().MinWidth(0).Tooltip(w.Path)
			switch {
			case why == "":
				ui.Text(c, T("Clean and merged")).FontSize(FSSm).TextColor(k.Text2)
			case w.Blocked != "":
				ui.Text(c, why).FontSize(FSSm).TextColor(k.Text2).Wrap()
			default:
				ui.Text(c, why).FontSize(FSSm).TextColor(k.OrangeFG).Wrap()
			}
			if d.ticked[i] && w.Blocked == "" && !w.Safe {
				warn := T("Its branch and commits stay; only the copy goes.")
				if w.Changes > 0 {
					warn = T("The uncommitted changes will be lost.")
				}
				ui.Text(c, warn).FontSize(FSSm).TextColor(k.RedFG).Wrap()
			}
		})
	})
}

func (a *App) CanReclaimMembers() bool {
	_, ok := a.Backend().Source().(client.TeamAPI)
	return ok
}

// ReclaimMembers closes a team's idle members (session ""), or one of
// them. Closing the idle ones always answers: how many it closed, that
// there were none to close, or why it failed (DoErr's toast) — a button
// that did its work in silence looked dead, most of all with no idle
// member to close.
func (a *App) ReclaimMembers(team, session string) {
	closed := -1 // unknown: a Hub that does not say
	a.DoErr(func(ctx context.Context, s client.Source) error {
		reclaimer, ok := s.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		if session != "" {
			return reclaimer.DismissMember(ctx, team, session)
		}
		if counter, ok := s.(client.TeamAPI); ok {
			n, err := counter.CloseIdle(ctx, team)
			closed = n
			return err
		}
		return reclaimer.CloseIdleMembers(ctx, team)
	}, func(err error) {
		if err != nil || session != "" {
			return
		}
		a.Toast(ClosedIdleText(closed))
	})
}

// SleepAllIdle puts all idle reclaimable team members across every project to
// sleep at once, falling back to per-team CloseIdle on older Hubs.
func (a *App) SleepAllIdle() {
	closed := -1
	var teamIDs []string
	if w := a.Workspace(); w != nil {
		for _, t := range w.Tasks {
			if t.Lead != "" && !slices.Contains(teamIDs, t.ID) {
				teamIDs = append(teamIDs, t.ID)
			}
		}
	}
	a.DoErr(func(ctx context.Context, s client.Source) error {
		if all, ok := s.(client.AllIdleCloser); ok {
			n, err := all.CloseAllIdle(ctx)
			if !errors.Is(err, client.ErrOldHub) && !errors.Is(err, client.ErrUnsupported) {
				closed = n
				return err
			}
		}
		reclaimer, ok := s.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		total := 0
		for _, tid := range teamIDs {
			n, err := reclaimer.CloseIdle(ctx, tid)
			if err != nil {
				return err
			}
			total += n
		}
		closed = total
		return nil
	}, func(err error) {
		if err != nil {
			return
		}
		a.Toast(ClosedIdleText(closed))
	})
}

// IdleSleepableCount counts idle team members that SleepAllIdle can put to
// sleep right now (non-lead, non-subagent, non-advisor, idle, online).
func IdleSleepableCount(w *client.Workspace) int {
	if w == nil {
		return 0
	}
	n := 0
	for _, ag := range w.Agents {
		if ag.TaskID == "" || ag.ParentID == "" || ag.Offline || ag.Background {
			continue
		}
		if ag.Role == client.RoleLead || ag.Role == client.RoleSubagent || ag.Role == client.RoleAdvisor || ag.Role == client.RoleSecretary || ag.Role == client.RoleHistory {
			continue
		}
		if ag.Status == client.StatusIdle {
			n++
		}
	}
	return n
}

// ClosedIdleText is the answer to "Close all idle": n members closed (0:
// none to close; under 0: the Hub did not say how many).
func ClosedIdleText(n int) string {
	switch {
	case n == 0:
		return T("No idle members to close")
	case n == 1:
		return T("Closed 1 idle member")
	case n > 1:
		return T("Closed {0} idle members", n)
	}
	return T("Closed the idle members")
}
