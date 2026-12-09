package session

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A session's goal, one shape for every program (client.Goal): the
// program's own (Claude Code, Codex) or Paddock's rounds for the others.
// It is a line of the work strip over the composer (dock.go), set from
// the header's ⋯ (goalDialog).

// canGoal: every session takes a goal; Codex's through an older Hub as
// its /goal command.
func canGoal(d *client.SessionDetail) bool { return true }

// goalNow sets, pauses, resumes or stops the goal at once. An older Hub
// without the goal route gets Codex's /goal command, as a message.
// check is the set goal's optional check command.
func goalNow(p *nui.Page, d *client.SessionDetail, action, objective string, check ...string) {
	id := d.Agent.ID
	p.App.Do(func(ctx context.Context, s client.Source) error {
		b, err := bgOps(s)
		if err == nil {
			err = b.ControlGoal(ctx, id, action, objective, check...)
		}
		if err != nil && (errors.Is(err, client.ErrOldHub) || b == nil) && d.Agent.Program == "codex" {
			cmd := action
			if action == client.GoalSet {
				cmd = objective
			} else if action == client.GoalStop {
				cmd = "clear"
			}
			return s.Prompt(ctx, id, client.PromptInput{Text: "/" + client.CmdGoal + " " + cmd})
		}
		return err
	}, func() { p.App.Reload("session:" + id) })
}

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

// goalRow is the goal in the work strip: "Goal: <objective>", Paddock's
// round, its state, and Pause or Resume, Edit and Stop (an ended goal's
// Stop takes it away); under it, quietly, who runs it and why it paused
// or failed.
func goalRow(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, full bool) {
	g := d.Goal
	if g == nil {
		return
	}
	k := nui.Tok(c)
	ui.Column(c).FillWidth().Children(func() {
		stripRow(c).Label(nui.T("Goal")).Children(func() {
			nui.Icon(c, "pin", 13).TextColor(k.AccentInk)
			ui.Text(c, nui.T("Goal: {0}", g.Objective)).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(goalTip(g))
			if g.By == client.GoalByPaddock && g.Round > 0 {
				round := nui.T("Round {0}", g.Round)
				if g.MaxRounds > 0 {
					round = nui.T("Round {0} of {1}", g.Round, g.MaxRounds)
				}
				ui.Text(c, round).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Shrink(0)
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
			ui.Text(c, status).FontSize(nui.FSXs).TextColor(col).SingleLine().Shrink(0).Tooltip(g.Check)
			if !full {
				return
			}
			switch g.Status {
			case client.GoalRunning:
				if nui.IconBtn(c, "pause", nui.T("Pause the goal"), 13).Clicked() {
					goalNow(p, d, client.GoalPause, "")
				}
			case client.GoalPaused, client.GoalFailed:
				if nui.IconBtn(c, "play", nui.T("Resume the goal"), 13).Clicked() {
					goalNow(p, d, client.GoalResume, "")
				}
			}
			if nui.IconBtn(c, "rename", nui.T("Edit the goal"), 13).Clicked() {
				st.bg.goal = &goalAsk{text: g.Objective, check: g.Check, edit: true, open: true}
			}
			stop := nui.T("Stop the goal")
			if !g.Active() {
				stop = nui.T("Remove the goal")
			}
			if nui.IconBtn(c, "xmark", stop, 12).Clicked() {
				goalNow(p, d, client.GoalStop, "")
			}
		})
		// Who runs the goal is in the tooltip: a line for it took room.
		if g.Status == client.GoalRunning && !g.Checking && g.Checks > 0 {
			// The agent said done, the check failed: it goes on.
			text := nui.T("The check failed {0} times; the agent goes on", g.Checks)
			ui.Text(c, text).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Padding(0, 12, 6, 33).Tooltip(g.Check)
		}
		if g.Status == client.GoalPaused || g.Status == client.GoalFailed {
			if text := nui.GoalReasonText(g); text != "" {
				ui.Text(c, text).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Padding(0, 12, 6, 33).Tooltip(text)
			}
		}
	})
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
