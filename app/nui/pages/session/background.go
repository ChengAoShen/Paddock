package session

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func bgOps(s client.Source) (client.SessionAPI, error) {
	if b, ok := s.(client.SessionAPI); ok {
		return b, nil
	}
	return nil, client.ErrUnsupported
}

// ── the Background chip and its panel ────────────────────────

// runningTasks counts the tasks that go on.
func runningTasks(d *client.SessionDetail) int {
	n := 0
	for _, t := range d.Tasks {
		if t.Running() {
			n++
		}
	}
	return n
}

// taskStatusText words a task's status.
func taskStatusText(s string) string {
	switch s {
	case client.TaskPaused:
		return nui.T("Paused")
	case client.TaskDone:
		return nui.T("Done")
	case client.TaskFailed:
		return nui.T("Failed")
	case client.TaskStopped:
		return nui.T("Stopped")
	}
	return nui.T("Running")
}

// taskElapsed is how long a task has run, or ran.
func taskElapsed(t client.BackgroundTask) string {
	end := t.Ended
	if end.IsZero() {
		end = time.Now()
	}
	if t.Started.IsZero() || end.Before(t.Started) {
		return ""
	}
	return nui.DurationText(end.Sub(t.Started).Round(time.Second).Seconds())
}

// lastLines is the end of a task's output, n lines at most.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// ── Codex: reviews and the goal ──────────────────────────────

// nativeCodex: the session runs Codex through Paddock's own driver, which
// takes Codex's commands whether it has listed them yet or not.
func nativeCodex(d *client.SessionDetail) bool {
	return d.Agent.Program == "codex" && d.Agent.Driver == "native"
}

// bgChip is the header's Background chip, while tasks run: "Background 2"
// (a terminal's icon and 2 where there is no room). It opens the panel by
// it, and stays while that is open.
func (cv *convo) bgChip(words *ui.Memo[bool]) {
	k, open := nui.Tok(), cv.bgOpen
	n := func() int { return runningTasks(cv.d()) }
	short := func() bool { return !words.Get() }
	count := func() string { return fmt.Sprint(n()) }
	ui.Show(func() bool { return n() > 0 || open.Get() }, func() {
		// A dot and a number alone would read as an unread count.
		b := nui.Btn("", "", nui.BtnDefault, nui.BtnSm).Label(func() string { return nui.T("Background") + " · " + count() }).Tooltip(func() string {
			return nui.T("{0} running in the background", n())
		}).Style(s.NoShrink(true), s.When(open, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			ui.Show(short, func() { nui.Icon("terminal", 13).Style(s.TextColor(k.Text)) })
			ui.Text(func() string {
				if short() {
					return count()
				}
				return nui.T("Background") + " " + count()
			}).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.SingleLine(true))
		})
		nui.Popover(b, open, nui.PopoverOpts{Align: s.End, Width: 400, Title: nui.T("Background tasks")}, func(func()) { cv.taskList() })
	})
}

// tasksOver is the panel where the header has no room for the chip: opened
// from its ⋯, it shows over the conversation.
func (cv *convo) tasksOver() {
	ui.Show(func() bool { return cv.narrow.Get() }, func() {
		panelOver(cv.p, cv.bgOpen, nui.T("Background tasks"), 400, func(done func()) {
			panelHead("terminal", nui.T("Background tasks"), nui.T("Tasks still running after the turn"), nui.T("Close"), done, nil)
			nui.Scroll().Style(s.Grow(1), s.MinHeight(0)).Children(func() { ui.Column().Style(s.Padding(8, 12, 12, 12)).Children(cv.taskList) })
		})
	})
}

// endedShown is how many tasks the list has before it leaves out ended
// ones: the conversation has a line for each that ended.
const endedShown = 5

// taskList lists the session's background tasks, running ones first, then
// the last ended.
func (cv *convo) taskList() {
	tasks := readsList(cv, func(d *client.SessionDetail) []client.BackgroundTask {
		var order []client.BackgroundTask
		for _, t := range d.Tasks {
			if t.Running() {
				order = append(order, t)
			}
		}
		for i := len(d.Tasks) - 1; i >= 0 && len(order) < endedShown; i-- {
			if !d.Tasks[i].Running() {
				order = append(order, d.Tasks[i])
			}
		}
		return order
	})
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.For(tasks, func(t client.BackgroundTask) string { return t.ID }, cv.taskRow)
	})
}

// taskRow is one task, a line: its state, what it is and how long it ran;
// Stop while it runs. A click shows its command and last lines.
func (cv *convo) taskRow(t client.BackgroundTask) {
	k, key := nui.Tok(), "bg:"+t.ID
	title := nui.FirstLine(cmp.Or(strings.TrimSpace(t.Title), t.Command))
	col := k.Text3
	switch {
	case t.Running():
		col = k.Green
	case t.Status == client.TaskFailed:
		col = k.RedFG
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.ButtonBase().Style(s.MinHeight(36), s.Padding(0, 8), s.Gap(8), s.Radius(nui.RTile), s.Justify(s.Start), s.Align(s.Center), s.Width(s.Fill), s.Hover(s.Background(k.Hover))).Label(title).
			OnClick(func() { cv.st.open.Toggle(key) }).Children(func() {
			nui.Dot(col, 7)
			ui.Text(title).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			ui.Text(func() string {
				cv.w()
				if t.Running() {
					return taskElapsed(t)
				}
				return taskStatusText(t.Status)
			}).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
			if t.Running() && t.CanStop && cv.full {
				nui.Btn(nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnXs).Label(nui.T("Stop {0}", title)).Tooltip(nui.T("Stop this task. The agent goes on.")).OnClick(func() {
					cv.session(func(ctx context.Context, api client.SessionAPI) error { return api.StopBackground(ctx, cv.id, t.ID) })
				})
			}
		})
		ui.Show(func() bool { return cv.st.open.Has(key) }, func() {
			text := lastLines(t.Output, 6)
			if t.Command != "" {
				text = "$ " + cutRunes(t.Command, 300) + "\n" + text
			}
			kit.Well(ui.Text(strings.TrimSpace(text)).Style(s.Font(nui.Mono), s.FontSize(10.5), s.TextColor(k.Text2), s.Padding(6, 8)), 6).Style(s.Width(s.Fill))
		})
	})
}
