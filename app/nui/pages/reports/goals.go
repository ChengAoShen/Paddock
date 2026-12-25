package reports

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The goals the Secretary Bot drives (秘书总控), before the reports: each
// with how it stands against its deadline and who works on it. The ones
// met or dropped in the last day stay a while, after the active ones.
func goalsSection(p *nui.Page) {
	goals := nui.PickList(p, func(w *client.Workspace) []client.SecretaryGoal {
		var out []client.SecretaryGoal
		if secretaryOn(w) {
			for _, g := range w.Secretary.Goals {
				if g.Status == client.GoalActive || time.Since(g.Updated) < 24*time.Hour {
					out = append(out, g)
				}
			}
		}
		return out
	})
	ui.Show(nui.Pick(p, secretaryOn), func() {
		kit.Row().Children(func() {
			nui.GroupHead(nui.T("Goals")).Style(s.Grow(1))
			ui.Show(func() bool { return nui.Can(p.Workspace(), "full") }, func() {
				nui.Btn(nui.T("New goal"), "stars_2", nui.BtnGhost, nui.BtnXs).OnClick(func() { kit.OpenGoalDialog(p.App, client.GoalInput{}) })
			})
		})
		ui.Show(func() bool { return len(goals.Get()) == 0 }, func() {
			kit.Faint(nui.T("Give the Secretary Bot a goal: it plans the work, proposes who does it and follows it to the end."))
		}, func() {
			cards(func() {
				ui.For(goals, func(g client.SecretaryGoal) string { return g.ID }, func(g client.SecretaryGoal) { kit.GoalCard(p, g, false) })
			})
		})
	})
}

func secretaryOn(w *client.Workspace) bool { return w.Secretary != nil && w.Secretary.Enabled }
