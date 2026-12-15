package kit

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Secretary Bot's goals (秘书总控): a goal the person gave it, which it
// drives (plans the work, proposes teams and agents, follows their
// reports). GoalCard is one goal, on the report page and, compact, in
// the Overview's Secretary widget; GoalDialog is where the person gives
// one (the widget's 新目标, 交给秘书 on a task).

// goalPill is how a goal stands: its risk, else its status.
func goalPill(c *ui.Context, g client.SecretaryGoal) {
	switch {
	case g.Status == client.GoalDone:
		Pill(c, nui.T("Met"), Done)
	case g.Status == client.GoalDropped:
		Pill(c, nui.T("Dropped"), Idle)
	case g.Risk == client.GoalLate:
		Pill(c, nui.T("Past its deadline"), Err)
	case g.Risk == client.GoalSoon:
		Pill(c, nui.T("At risk"), Wait)
	case len(g.Work) == 0:
		Pill(c, nui.T("Being planned"), Idle)
	default:
		Pill(c, nui.T("In progress"), Run)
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
func workLine(c *ui.Context, p *nui.Page, w client.GoalWork, compact bool) {
	k := nui.Tok(c)
	Row(c).Children(func() {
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
		nui.Icon(c, icon, 14).TextColor(nui.ToneFG(c, tone)).Shrink(0)
		ui.Text(c, cmp.Or(w.Name, w.Session)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0).MaxWidth(160)
		if w.Summary != "" && !compact {
			ui.Text(c, firstLine(w.Summary)).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).MinWidth(0).Tooltip(w.Summary)
		} else {
			Faint(c, workState(w)).Grow(1)
		}
		if !compact && w.Session != "" && nui.Btn(c, nui.T("Open"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
			p.Go("/session/" + w.Session)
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

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// GoalCard is one goal: its title and how it stands, its deadline and
// check, the Secretary's last word on it, the teams and agents on it;
// compact (the widget) leaves out the check, the word and the buttons.
func GoalCard(c *ui.Context, p *nui.Page, w *client.Workspace, g client.SecretaryGoal, compact bool) {
	k := nui.Tok(c)
	Card(c).Gap(7).Children(func() {
		Row(c).Children(func() {
			nui.Icon(c, "stars_2", 15).TextColor(k.Text2).Shrink(0)
			ui.Text(c, g.Title).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).MaxLines(2).Wrap().Grow(1).MinWidth(0)
			goalPill(c, g)
		})
		meta := []string{}
		if d := goalDue(g); d != "" {
			meta = append(meta, d)
		}
		if g.ProjectName != "" {
			meta = append(meta, g.ProjectName)
		}
		if len(meta) > 0 {
			Faint(c, strings.Join(meta, " · "))
		}
		if !compact && g.Check != "" {
			Row(c).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "task_alt", 13).TextColor(k.Text3).Shrink(0)
				Muted(c, nui.T("Met when: {0}", g.Check)).Wrap().Grow(1)
			})
		}
		if !compact && g.Update != "" {
			Row(c).AlignItems(ui.Start).Children(func() {
				SecretaryAvatar(c, 16)
				ui.Text(c, g.Update).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text).Wrap().Grow(1).MinWidth(0)
			})
		}
		if len(g.Work) == 0 {
			if !compact {
				Faint(c, nui.T("No one works on it yet: the Secretary Bot is planning it."))
			}
		} else {
			ui.Column(c).Gap(4).MinWidth(0).Children(func() {
				for i, x := range g.Work {
					if compact && i == 2 {
						Faint(c, nui.T("{0} more", len(g.Work)-2))
						break
					}
					workLine(c.Key(fmt.Sprint(i)), p, x, compact)
				}
			})
		}
		if compact || !nui.Can(w, "full") {
			return
		}
		Row(c).Children(func() {
			Faint(c, nui.T("Updated {0}", nui.AgoText(g.Updated))).Grow(1)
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
				if nui.Btn(c, nui.T("Mark met"), "check", nui.BtnDefault, nui.BtnXs).Clicked() {
					set(client.GoalDone)
				}
				if nui.Btn(c, nui.T("Drop"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
					set(client.GoalDropped)
				}
			} else if nui.Btn(c, nui.T("Reopen"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				set(client.GoalActive)
			}
		})
	})
}

// goalDialog is GoalDialog's state, one per app.
type goalDialog struct {
	open                   bool
	title, check, deadline string
	in                     client.GoalInput
	busy                   bool
	err                    string
}

const goalDT = "2006-01-02 15:04"

func goalDialogOf(a *nui.App) *goalDialog {
	return nui.StateOf[goalDialog](a, "kit.goal-dialog", func() *goalDialog { return &goalDialog{} })
}

// OpenGoalDialog opens the dialog that gives the Secretary Bot a goal,
// from in: a task's or a conversation's (交给秘书), else empty.
func OpenGoalDialog(a *nui.App, in client.GoalInput) {
	d := goalDialogOf(a)
	*d = goalDialog{open: true, title: in.Title, check: in.Check, in: in}
	if !in.Deadline.IsZero() {
		d.deadline = in.Deadline.Local().Format(goalDT)
	}
}

func init() {
	nui.OpenGoal = OpenGoalDialog
	nui.GoalOverlay = GoalDialog
}

// GoalDialog is the dialog OpenGoalDialog opened, drawn over the frame
// (nui.GoalOverlay): what the goal is, how to tell it is met, a deadline.
func GoalDialog(c *ui.Context, app *nui.App) {
	d := goalDialogOf(app)
	if !d.open {
		return
	}
	nui.Modal(c, &d.open, nui.T("Give the Secretary Bot a goal"), 520, func() {
		Faint(c, nui.T("It plans the work, proposes who does it, follows their reports and tells you how it stands. Whatever it would start waits for you to confirm."))
		nui.FieldRow(c, nui.T("Goal"), func() {
			nui.TextBox(c, &d.title, nui.T("Such as: the login page ships by Friday")).Grow(1).Disabled(d.busy)
		})
		nui.FieldRow(c, nui.T("Met when"), func() {
			nui.TextBox(c, &d.check, nui.T("Optional: a test that passes, a page that works")).Grow(1).Disabled(d.busy)
		})
		nui.FieldRow(c, nui.T("Deadline"), func() {
			nui.TextBox(c, &d.deadline, "YYYY-MM-DD HH:MM").Font(nui.Mono).Width(160).Disabled(d.busy)
			now := time.Now()
			tomorrow := now.AddDate(0, 0, 1)
			for _, preset := range []struct {
				label string
				value time.Time
			}{
				{nui.T("+4h"), now.Add(4 * time.Hour)},
				{nui.T("Tomorrow 18:00"), time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 18, 0, 0, 0, time.Local)},
			} {
				if nui.Btn(c.Key(preset.label), preset.label, "", nui.BtnDefault, nui.BtnXs).Disabled(d.busy).Clicked() {
					d.deadline = preset.value.Format(goalDT)
				}
			}
		})
		if d.err != "" {
			nui.ErrorText(c, d.err)
		}
	}, func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			d.open = false
		}
		if nui.Btn(c, nui.T("Give it the goal"), "stars_2", nui.BtnPrimary, nui.BtnMd).Disabled(d.busy || strings.TrimSpace(d.title) == "").Clicked() {
			in := d.in
			in.Title, in.Check, in.Deadline = strings.TrimSpace(d.title), strings.TrimSpace(d.check), time.Time{}
			if s := strings.TrimSpace(d.deadline); s != "" {
				t, err := time.ParseInLocation(goalDT, s, time.Local)
				if err != nil {
					d.err = nui.T("The deadline is YYYY-MM-DD HH:MM")
					return
				}
				in.Deadline = t
			}
			d.busy, d.err = true, ""
			app.DoErr(func(ctx context.Context, s client.Source) error {
				a, ok := s.(client.WorkspaceAPI)
				if !ok {
					return client.ErrUnsupported
				}
				_, err := a.AddGoal(ctx, in)
				return err
			}, func(err error) {
				d.busy = false
				if err != nil {
					d.err = err.Error()
					return
				}
				d.open = false
				app.Toast(nui.T("The Secretary Bot has the goal"))
			})
		}
	}, nui.Busy(d.busy))
}

// GoalRow is a goal in one line (the Overview's Secretary widget): its
// title, how it stands, its deadline; a click opens the report page.
func GoalRow(c *ui.Context, p *nui.Page, g client.SecretaryGoal) {
	k := nui.Tok(c)
	b := ui.Row(c).Gap(7).AlignItems(ui.Center).MinWidth(0).Padding(3, 0)
	b.Children(func() {
		nui.Icon(c, "stars_2", 13).TextColor(k.Text2).Shrink(0)
		ui.Text(c, g.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		if left := time.Until(g.Deadline); !g.Deadline.IsZero() && left > 0 {
			Faint(c, nui.T("{0} left", leftText(left))).SingleLine().Shrink(0)
		}
		goalPill(c, g)
	}).Tooltip(cmp.Or(g.Update, goalDue(g)))
}

// GoalsStrip is the active goals as GoalRows, at most n, with "and N
// more", and a way to give a new one.
func GoalsStrip(c *ui.Context, p *nui.Page, w *client.Workspace, n int) {
	gs := w.Secretary.ActiveGoals()
	ui.Column(c).Gap(2).MinWidth(0).Shrink(0).Children(func() {
		for i, g := range gs {
			if i == n {
				break
			}
			GoalRow(c.Key(g.ID), p, g)
		}
		Row(c).Children(func() {
			if len(gs) > n {
				Faint(c, nui.T("{0} more", len(gs)-n))
			}
			ui.Spacer(c)
			if len(gs) > 0 && nui.Btn(c, nui.T("All goals"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				p.Go("/reports")
			}
			if nui.Can(w, "full") && nui.Btn(c, nui.T("New goal"), "stars_2", nui.BtnGhost, nui.BtnXs).Clicked() {
				OpenGoalDialog(p.App, client.GoalInput{})
			}
		})
	})
}
