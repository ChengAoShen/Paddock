package kit

import (
	"cmp"
	"context"

	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Secretary Bot's goals (秘书总控): a goal the person gave it, which it
// drives (plans the work, proposes teams and agents, follows their
// reports). GoalCard is one goal, on the report page and, compact, in
// the Overview's Secretary widget; GoalDialog is where the person gives
// one (the widget's 新目标, 交给秘书 on a task).

// GoalPill is how a goal stands: its risk, else its status.
func GoalPill(g client.SecretaryGoal) {
	switch {
	case g.Status == client.GoalDone:
		Pill(nui.T("Met"), Done)
	case g.Status == client.GoalDropped:
		Pill(nui.T("Dropped"), Idle)
	case g.Risk == client.GoalLate:
		Pill(nui.T("Past its deadline"), Err)
	case g.Risk == client.GoalSoon:
		Pill(nui.T("At risk"), Wait)
	case len(g.Work) == 0:
		Pill(nui.T("Being planned"), Idle)
	default:
		Pill(nui.T("In progress"), Run)
	}
}

// goalDue is a goal's deadline in words: "Due in 3h · Tue 18:00".
func goalDue(g client.SecretaryGoal) string {
	if g.Deadline.IsZero() {
		return ""
	}
	left := time.Until(g.Deadline)
	when := g.Deadline.Local().Format("01-02 15:04")
	if left <= 0 {
		return nui.T("Was due {0}", when)
	}
	return nui.T("Due in {0} · {1}", leftText(left), when)
}

// leftText is the time left, rounded: days, hours or minutes.
func leftText(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return nui.T("{0} days", int(d.Hours()/24))
	case d >= time.Hour:
		return nui.T("{0} hours", int(d.Hours()))
	}
	return nui.T("{0} min", max(int(d.Minutes()), 1))
}

// workLine is one team or agent on a goal: its name, its state, its last
// report.
func workLine(p *nui.Page, w client.GoalWork, compact bool) {
	k := nui.Tok()
	Row().Children(func() {
		icon, tone := "schedule", nui.ToneGray
		switch w.Report {
		case "done":
			icon, tone = "task_alt", nui.ToneOK
		case "failed":
			icon, tone = "close", nui.ToneError
		case "blocked":
			icon, tone = "pause_circle", nui.ToneWarn
		default:
			if w.Status == "running" {
				icon, tone = "sync", nui.ToneOK
			}
		}
		nui.Icon(icon, 14).Style(style.TextColor(nui.ToneFG(tone)), style.NoShrink(true))
		ui.Text(cmp.Or(w.Name, w.Session)).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(160))
		if w.Summary != "" && !compact {
			ui.Text(nui.FirstLine(w.Summary)).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(w.Summary)
		} else {
			Faint(workState(w)).Style(style.Grow(1))
		}
		if !compact && w.Session != "" {
			nui.Btn(nui.T("Open"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() { p.Go("/session/" + w.Session) })
		}
	})
}

// workState says a team's or an agent's state in a word.
func workState(w client.GoalWork) string {
	switch w.Report {
	case "done":
		return nui.T("Done")
	case "failed":
		return nui.T("Failed")
	case "blocked":
		return nui.T("Stuck")
	}
	if w.Status == "running" {
		return nui.T("Working")
	}
	return nui.T("Waiting")
}

// GoalCard is one goal: its title and how it stands, its deadline and
// check, the Secretary's last word on it, the teams and agents on it;
// compact (the widget) leaves out the check, the word and the buttons. It
// shows g as it is: rows of goals are keyed by their id (ui.For).
func GoalCard(p *nui.Page, g client.SecretaryGoal, compact bool) {
	k := nui.Tok()
	Card().Style(style.Gap(7)).Children(func() {
		Row().Children(func() {
			nui.Icon("stars_2", 15).Style(style.TextColor(k.Text2), style.NoShrink(true))
			ui.Text(g.Title).Style(style.FontSize(nui.FSSm), style.FontWeight(650), style.TextColor(k.Text), style.MaxLines(2), style.Grow(1), style.MinWidth(0))
			GoalPill(g)
		})
		meta := []string{}
		if d := goalDue(g); d != "" {
			meta = append(meta, d)
		}
		if g.ProjectName != "" {
			meta = append(meta, g.ProjectName)
		}
		if len(meta) > 0 {
			Faint(strings.Join(meta, " · "))
		}
		if !compact && g.Check != "" {
			Row().Style(style.Align(style.Start)).Children(func() {
				nui.Icon("task_alt", 13).Style(style.TextColor(k.Text3), style.NoShrink(true))
				Muted(nui.T("Met when: {0}", g.Check)).Style(style.Wrap(true), style.Grow(1))
			})
		}
		if !compact && g.Update != "" {
			Row().Style(style.Align(style.Start)).Children(func() {
				SecretaryAvatar(16)
				ui.Text(g.Update).Style(style.FontSize(nui.FSSm), style.LineHeight(1.45), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
			})
		}
		if len(g.Work) == 0 {
			if !compact {
				Faint(nui.T("No one works on it yet: the Secretary Bot is planning it."))
			}
		} else {
			ui.Column().Style(style.Gap(4), style.MinWidth(0)).Children(func() {
				for i, x := range g.Work {
					if compact && i == 2 {
						Faint(nui.T("{0} more", len(g.Work)-2))
						break
					}
					workLine(p, x, compact)
				}
			})
		}
		if compact {
			return
		}
		may := nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "full") })
		ui.Show(may, func() { goalButtons(p, g) })
	})
}

// goalButtons are what the person does with a goal.
func goalButtons(p *nui.Page, g client.SecretaryGoal) {
	Row().Children(func() {
		Faint(nui.T("Updated {0}", nui.AgoText(g.Updated))).Style(style.Grow(1))
		set := func(status string) {
			p.App.Do(func(ctx context.Context, s client.Source) error {
				a, ok := s.(client.WorkspaceAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return a.PatchGoal(ctx, g.ID, client.GoalPatch{Status: status})
			}, nil)
		}
		if g.Status == client.GoalActive {
			nui.Btn(nui.T("Mark met"), "check", nui.BtnDefault, nui.BtnXs).OnClick(func() {
				set(client.GoalDone)
			})
			nui.Btn(nui.T("Drop"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() {
				set(client.GoalDropped)
			})
		} else {
			nui.Btn(nui.T("Reopen"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() { set(client.GoalActive) })
		}
	})
}

const goalDT = "2006-01-02 15:04"

func init() { nui.OpenGoal = OpenGoalDialog }

// OpenGoalDialog opens the dialog that gives the Secretary Bot a goal (what
// it is, how to tell it is met, a deadline), from in: a task's or a
// conversation's (交给秘书), else empty.
func OpenGoalDialog(a *nui.App, in client.GoalInput) {
	a.OpenDialog(func(open *ui.Signal[bool]) {
		title, check, deadline := ui.NewSignal(in.Title), ui.NewSignal(in.Check), ui.NewSignal("")
		if !in.Deadline.IsZero() {
			deadline = ui.NewSignal(in.Deadline.Local().Format(goalDT))
		}
		act := nui.NewAction(a)
		nui.Modal(open, nui.T("Give the Secretary Bot a goal"), 520, func(func()) {
			nui.Faint(nui.T("It plans the work, proposes who does it, follows their reports and tells you how it stands. Whatever it would start waits for you to confirm."))
			nui.FieldRow(nui.T("Goal"), func() {
				nui.TextBox(title, nui.T("Such as: the login page ships by Friday")).Style(style.Grow(1)).Disabled(act.Busy)
			})
			nui.FieldRow(nui.T("Met when"), func() {
				nui.TextBox(check, nui.T("Optional: a test that passes, a page that works")).Style(style.Grow(1)).Disabled(act.Busy)
			})
			nui.FieldRow(nui.T("Deadline"), func() {
				nui.TextBox(deadline, "YYYY-MM-DD HH:MM").Style(style.Font(nui.Mono), style.Width(160)).Disabled(act.Busy)
				preset := func(label string, at func(now time.Time) time.Time) {
					nui.Btn(label, "", nui.BtnDefault, nui.BtnXs).Disabled(act.Busy).OnClick(func() { deadline.Set(at(time.Now()).Format(goalDT)) })
				}
				preset(nui.T("+4h"), func(now time.Time) time.Time { return now.Add(4 * time.Hour) })
				preset(nui.T("Tomorrow 18:00"), func(now time.Time) time.Time {
					d := now.AddDate(0, 0, 1)
					return time.Date(d.Year(), d.Month(), d.Day(), 18, 0, 0, 0, time.Local)
				})
			})
			act.ErrorLine()
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Give it the goal"), "stars_2", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return act.Busy.Get() || strings.TrimSpace(title.Get()) == "" }).OnClick(func() {
				in := in
				in.Title, in.Check, in.Deadline = strings.TrimSpace(title.Peek()), strings.TrimSpace(check.Peek()), time.Time{}
				if s := strings.TrimSpace(deadline.Peek()); s != "" {
					t, err := time.ParseInLocation(goalDT, s, time.Local)
					if err != nil {
						act.Err.Set(nui.T("The deadline is YYYY-MM-DD HH:MM"))
						return
					}
					in.Deadline = t
				}
				act.Run(func(ctx context.Context, s client.Source) error {
					api, ok := s.(client.WorkspaceAPI)
					if !ok {
						return client.ErrUnsupported
					}
					_, err := api.AddGoal(ctx, in)
					return err
				}, func() {
					done()
					a.Toast(nui.T("The Secretary Bot has the goal"))
				})
			})
		}, nui.Busy(act.Busy))
	})
}

// GoalRow is a goal in one line (the Overview's Secretary widget): its
// title, how it stands, its deadline; a click opens the report page.
func GoalRow(p *nui.Page, g client.SecretaryGoal) {
	k := nui.Tok()
	b := ui.ButtonBase().Style(style.Gap(7), style.Justify(style.Start), style.MinWidth(0), style.Padding(3, 6), style.Margin(0, -6), style.Radius(nui.RItem), style.Hover(style.Background(k.Hover))).
		Label(g.Title).OnClick(func() { p.Go("/reports") })
	b.Children(func() {
		nui.Icon("stars_2", 13).Style(style.TextColor(k.Text2), style.NoShrink(true))
		ui.Text(g.Title).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		ui.Spacer()
		if left := time.Until(g.Deadline); !g.Deadline.IsZero() && left > 0 {
			Faint(nui.T("{0} left", leftText(left))).Style(style.SingleLine(true), style.NoShrink(true))
		}
		GoalPill(g)
	}).Tooltip(cmp.Or(g.Update, goalDue(g)))
}

// GoalsStrip is the active goals as GoalRows, at most n, with "and N
// more", and a way to give a new one.
func GoalsStrip(p *nui.Page, n int) {
	goals := nui.PickList(p, func(w *client.Workspace) []client.SecretaryGoal { return w.Secretary.ActiveGoals() })
	may := nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "full") })
	more := func() int { return len(goals.Get()) - n }
	ui.Column().Style(style.Gap(2), style.MinWidth(0), style.NoShrink(true)).Children(func() {
		ui.For(func() []client.SecretaryGoal { l := goals.Get(); return l[:min(len(l), n)] }, func(g client.SecretaryGoal) string { return g.ID },
			func(g client.SecretaryGoal) { GoalRow(p, g) })
		Row().Children(func() {
			ui.Show(func() bool { return more() > 0 }, func() { Faint(func() string { return nui.T("{0} more", more()) }) })
			ui.Spacer()
			ui.Show(func() bool { return len(goals.Get()) > 0 }, func() {
				nui.Btn(nui.T("All goals"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() { p.Go("/reports") })
			})
			ui.Show(may, func() {
				nui.Btn(nui.T("New goal"), "stars_2", nui.BtnGhost, nui.BtnXs).OnClick(func() { OpenGoalDialog(p.App, client.GoalInput{}) })
			})
		})
	})
}
