package session

import (
	"context"
	"errors"
	"reflect"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// goalStatusText words a goal's state.
func goalStatusText(s string) string {
	switch s {
	case client.GoalRunning:
		return nui.T("Running")
	case client.GoalPaused:
		return nui.T("Paused")
	case client.GoalDone:
		return nui.T("Done")
	case client.GoalStopped:
		return nui.T("Stopped")
	case client.GoalFailed:
		return nui.T("Failed")
	}
	return s
}

// goalTip is the goal in full, with what it used.
func goalTip(g *client.Goal) string {
	tip := g.Objective
	if g.By == client.GoalByProgram {
		tip += "\n" + nui.T("Run by the program itself")
	} else if g.By == client.GoalByPaddock {
		tip += "\n" + nui.T("Run by Paddock")
	}
	if g.TokensUsed > 0 {
		tip += "\n" + nui.TokensText(g.TokensUsed) + " tokens"
	}
	if g.Seconds > 0 {
		tip += " · " + nui.DurationText(float64(g.Seconds))
	}
	return tip
}

// goalNow sets, pauses, resumes or stops the goal at once. An older Hub
// without the goal route gets Codex's /goal command, as a message. check is
// the set goal's optional check command.
func (cv *convo) goalNow(action, objective string, check ...string) {
	codex := cv.d().Agent.Program == "codex"
	cv.do(func(ctx context.Context, src client.Source) error {
		b, err := bgOps(src)
		if err == nil {
			err = b.ControlGoal(ctx, cv.id, action, objective, check...)
		}
		if err != nil && (errors.Is(err, client.ErrOldHub) || b == nil) && codex {
			cmd := action
			if action == client.GoalSet {
				cmd = objective
			} else if action == client.GoalStop {
				cmd = "clear"
			}
			return src.Prompt(ctx, cv.id, client.PromptInput{Text: "/" + client.CmdGoal + " " + cmd})
		}
		return err
	})
}

// goalRow is the goal in the work strip: "Goal: <objective>", Paddock's
// round, its state, and Pause or Resume, Edit and Stop (an ended goal's Stop
// takes it away); under it, quietly, who runs it and why it paused or
// failed.
func (cv *convo) goalRow() {
	k := nui.Tok()
	goal := readsList(cv, func(d *client.SessionDetail) client.Goal {
		if d.Goal == nil {
			return client.Goal{}
		}
		return *d.Goal
	})
	ui.DynamicOnFunc(goal.Get, func(g client.Goal) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			stripRow().Label(nui.T("Goal")).Children(func() {
				nui.Icon("pin", 13).Style(s.TextColor(k.AccentInk))
				ui.Text(nui.T("Goal: {0}", g.Objective)).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Tooltip(goalTip(&g))
				if g.By == client.GoalByPaddock && g.Round > 0 {
					round := nui.T("Round {0}", g.Round)
					if g.MaxRounds > 0 {
						round = nui.T("Round {0} of {1}", g.Round, g.MaxRounds)
					}
					ui.Text(round).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.SingleLine(true), s.NoShrink(true))
				}
				col := k.Text2
				switch g.Status {
				case client.GoalRunning:
					col = k.GreenFG
				case client.GoalFailed:
					col = k.RedFG
				}
				status := goalStatusText(g.Status)
				if g.Checking && g.Status == client.GoalRunning {
					status = nui.T("Checking…")
				}
				ui.Text(status).Style(s.FontSize(nui.FSXs), s.TextColor(col), s.SingleLine(true), s.NoShrink(true)).Tooltip(g.Check)
				if cv.full {
					cv.goalButtons(g)
				}
			})
			under := s.Of(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Padding(0, 12, 6, 33))
			// Who runs the goal is in the tooltip: a line for it took room.
			if g.Status == client.GoalRunning && !g.Checking && g.Checks > 0 {
				// The agent said done, the check failed: it goes on.
				ui.Text(nui.T("The check failed {0} times; the agent goes on", g.Checks)).Style(under).Tooltip(g.Check)
			}
			if g.Status == client.GoalPaused || g.Status == client.GoalFailed {
				if text := nui.GoalReasonText(&g); text != "" {
					ui.Text(text).Style(under).Tooltip(text)
				}
			}
		})
	}, func(a, b client.Goal) bool { return reflect.DeepEqual(a, b) })
}

func (cv *convo) goalButtons(g client.Goal) {
	btn := func(icon, label string, size float32, do func()) { nui.IconBtn(icon, label, size).OnClick(do) }
	switch g.Status {
	case client.GoalRunning:
		btn("pause", nui.T("Pause the goal"), 13, func() { cv.goalNow(client.GoalPause, "") })
	case client.GoalPaused, client.GoalFailed:
		btn("play", nui.T("Resume the goal"), 13, func() { cv.goalNow(client.GoalResume, "") })
	}
	btn("rename", nui.T("Edit the goal"), 13, cv.openGoal)
	stop := nui.T("Stop the goal")
	if !g.Active() {
		stop = nui.T("Remove the goal")
	}
	btn("xmark", stop, 12, func() { cv.goalNow(client.GoalStop, "") })
}

// openGoal asks for the goal's objective: a new one, or the one there
// edited.
func (cv *convo) openGoal() {
	title, text, check := nui.T("Set a goal"), ui.NewSignal(""), ui.NewSignal("")
	if g := cv.d().Goal; g != nil {
		title = nui.T("Edit the goal")
		text.Set(g.Objective)
		check.Set(g.Check)
	}
	some := func() bool { return strings.TrimSpace(text.Get()) != "" }
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		k := nui.Tok()
		nui.Modal(open, title, 460, func(func()) {
			nui.Faint(nui.T("The agent keeps working toward it until it is done, paused or stopped."))
			nui.TextAreaBox(text, nui.T("What should be true when the agent is done?")).Lines(3, 8).Style(s.Width(s.Fill)).AutoFocus().Label(nui.T("Objective"))
			ui.Text(nui.T("Check command (optional)")).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text2))
			nui.TextBox(check, nui.T("Check command (optional)")).Style(s.Width(s.Fill), s.Font(nui.Mono)).Label(nui.T("Check command (optional)"))
			nui.Faint(nui.T("Run in this folder; the goal is met only when it exits 0."))
		}, nui.DialogFoot(nui.T("Set goal"), nui.BtnPrimary, func() bool { return !some() }, func() {
			open.Set(false)
			cv.goalNow(client.GoalSet, strings.TrimSpace(text.Peek()), check.Peek())
		}), nui.Busy(some))
	})
}
