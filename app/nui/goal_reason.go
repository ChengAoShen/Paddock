package nui

import "paddock/app/client"

// GoalReasonText says why a goal paused or failed (its Reason), with the
// agent's or the error's own words (its Note) after it; "" when it has no
// reason.
func GoalReasonText(g *client.Goal) string {
	if g == nil {
		return ""
	}
	var s string
	switch g.Reason {
	case client.GoalReasonRounds:
		s = T("Its rounds ran out")
	case client.GoalReasonCancelled:
		s = T("Its turn was stopped")
	case client.GoalReasonBlocked:
		s = T("The agent says it cannot go on")
	case client.GoalReasonError:
		s = T("Its turn failed")
	case client.GoalReasonRestart:
		s = T("Paddock or the agent restarted")
	case client.GoalReasonLimited:
		s = T("The program's usage limit was reached")
	case client.GoalReasonUnconfirmed:
		s = T("The agent stopped without saying the goal was met")
	case client.GoalReasonCheck:
		s = T("The check failed after the agent said it was done")
	default:
		return g.Note
	}
	if g.Note != "" {
		s = T("{0}: {1}", s, g.Note)
	}
	return s
}
