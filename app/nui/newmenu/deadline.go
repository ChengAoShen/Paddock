package newmenu

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// New conversation's optional 截止时间: a deadline the work is due by. It
// becomes a plan event bound to the task started (its team and task), so
// it shows on the plan page and on the timeline, and the plan warns when
// it is at risk. Typed as on the plan page (YYYY-MM-DD HH:MM, in 我的时区),
// or picked from the same quick times.

const deadlineLayout = "2006-01-02 15:04"

// deadlineField is the row: the time typed, the quick times, a way to
// clear it.
func deadlineField(p *nui.Page, due *ui.Signal[string]) {
	zone := func() string { return client.ZoneOr(p.Workspace(), "") }
	set := func() bool { return strings.TrimSpace(due.Get()) != "" }
	label(nui.T("Deadline (optional)"), nui.T("When it is due. It goes on the plan, and the timeline shows it."))
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		nui.TextBox(due, "YYYY-MM-DD HH:MM").Style(s.Font(nui.Mono), s.Grow(1), s.MinWidth(0)).Label(nui.T("Deadline (optional)"))
		ui.Show(set, func() {
			nui.IconBtn("xmark", nui.T("No deadline"), 12).OnClick(func() { due.Set("") })
		})
	})
	ui.Show(func() bool { _, err := parseDue(due.Get(), zone()); return err != nil }, func() {
		ui.Text(nui.T("Enter a deadline as YYYY-MM-DD HH:MM.")).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().RedFG))
	})
	ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
		for _, q := range []struct {
			label string
			at    func(now time.Time) time.Time
		}{
			{nui.T("+4h"), func(now time.Time) time.Time { return now.Add(4 * time.Hour) }},
			{nui.T("Tomorrow 14:00"), func(now time.Time) time.Time {
				return time.Date(now.Year(), now.Month(), now.Day()+1, 14, 0, 0, 0, now.Location())
			}},
			{nui.T("Friday 18:00"), nextFriday},
		} {
			nui.Btn(q.label, "", nui.BtnDefault, nui.BtnXs).OnClick(func() {
				due.Set(q.at(time.Now().In(nui.ZoneLoc(zone()))).Format(deadlineLayout))
			})
		}
	})
}

// parseDue reads a deadline typed in zone ("" none).
func parseDue(text, zone string) (time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, nil
	}
	return time.ParseInLocation(deadlineLayout, text, nui.ZoneLoc(zone))
}

// nextFriday is the next Friday at 18:00 (today's, before then).
func nextFriday(now time.Time) time.Time {
	d := (int(time.Friday) - int(now.Weekday()) + 7) % 7
	t := time.Date(now.Year(), now.Month(), now.Day()+d, 18, 0, 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 7)
	}
	return t
}

// deadlineEvent is the plan event of a deadline, before it is bound: its
// title (the prompt's first line, else the project's name), project and
// time. Bound once the task is there (bindDeadline).
func deadlineEvent(w *client.Workspace, dir, prompt string, at time.Time) *client.Deadline {
	ev := &client.Deadline{DeadlineAt: at.UTC(), StartPolicy: "now", Status: "running"}
	if pr := projectByPath(w, dir); pr != nil {
		ev.ProjectID = pr.ID
		ev.Title = pr.Name
	}
	if line, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n"); line != "" {
		ev.Title = line
	}
	if r := []rune(ev.Title); len(r) > 60 {
		ev.Title = string(r[:59]) + "…"
	}
	if ev.Title == "" {
		ev.Title = nui.T("New task")
	}
	return ev
}

// bindDeadline makes the deadline's plan event for the task started (its
// lead the agent it goes to). It is running already: the plan does not
// start anything for it, it follows it.
func bindDeadline(ctx context.Context, src client.Source, ev client.Deadline, taskID, lead string) error {
	api, ok := src.(client.WorkspaceAPI)
	if !ok {
		return client.ErrUnsupported
	}
	ev.TeamID, ev.TaskID, ev.SessionID = taskID, taskID, lead
	_, err := api.CreateDeadline(ctx, ev)
	return err
}
