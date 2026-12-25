package reports

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// goalsOf are the goals the Secretary Bot drives (秘书总控). The ones met or
// dropped in the last day stay a while, after the active ones.
func goalsOf(w *client.Workspace) []client.SecretaryGoal {
	var out []client.SecretaryGoal
	if secretaryOn(w) {
		for _, g := range w.Secretary.Goals {
			if g.Status == client.GoalActive || time.Since(g.Updated) < 24*time.Hour {
				out = append(out, g)
			}
		}
	}
	return out
}

// newGoal gives the Bot a goal, at the end of the page's head.
func (l *list) newGoal() {
	ui.Show(nui.Pick(l.Page, func(w *client.Workspace) bool { return secretaryOn(w) && nui.Can(w, "full") }), func() {
		touch(l.Page, nui.Btn(nui.T("New goal"), "stars_2", nui.BtnDefault, nui.BtnSm)).
			Tooltip(nui.T("Give the Secretary Bot a goal: it plans the work, proposes who does it and follows it to the end.")).
			OnClick(func() { kit.OpenGoalDialog(l.App, client.GoalInput{}) })
	})
}

func secretaryOn(w *client.Workspace) bool { return w.Secretary != nil && w.Secretary.Enabled }
