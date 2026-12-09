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
func goalNow(p *nui.Page, d *client.SessionDetail, action, objective string) {
	id := d.Agent.ID
	p.App.Do(func(ctx context.Context, s client.Source) error {
		b, err := bgOps(s)
		if err == nil {
			err = b.ControlGoal(ctx, id, action, objective)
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

// goalReason says why a goal paused or failed.
func goalReason(g *client.Goal) string {
	var s string
	switch g.Reason {
	case client.GoalReasonRounds:
		s = nui.T("Its rounds ran out; Resume gives as many again")
	case client.GoalReasonCancelled:
		s = nui.T("Its turn was stopped")
	case client.GoalReasonBlocked:
		s = nui.T("The agent cannot go on")
	case client.GoalReasonError:
		s = nui.T("Its turn failed")
	case client.GoalReasonRestart:
		s = nui.T("Paddock or the agent restarted")
	case client.GoalReasonLimited:
		s = nui.T("The program's usage limit was reached")
	}
	if g.Note != "" {
		if s == "" {
			return g.Note
		}
		return s + ": " + g.Note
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
			ui.Text(c, goalStatusText(g.Status)).FontSize(nui.FSXs).TextColor(col).SingleLine().Shrink(0)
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
				st.bg.goal = &goalAsk{text: g.Objective, edit: true, open: true}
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
		var why []string
		if g.Status == client.GoalPaused || g.Status == client.GoalFailed {
			if r := goalReason(g); r != "" {
				why = append(why, r)
			}
		}
		if len(why) > 0 {
			text := why[0]
			for _, s := range why[1:] {
				text += " · " + s
			}
			ui.Text(c, text).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Padding(0, 12, 6, 33).Tooltip(text)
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
