package reports

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The goals the Secretary Bot drives (秘书总控), before the reports: each
// with how it stands against its deadline and who works on it. The ones
// met or dropped in the last day stay a while, after the active ones.
func goalsSection(c *ui.Context, p *nui.Page, w *client.Workspace) {
	s := w.Secretary
	if s == nil || !s.Enabled {
		return
	}
	var shown []client.SecretaryGoal
	for _, g := range s.Goals {
		if g.Status == client.GoalActive || time.Since(g.Updated) < 24*time.Hour {
			shown = append(shown, g)
		}
	}
	kit.Row(c).Children(func() {
		nui.GroupHead(c, nui.T("Goals")).Grow(1)
		if nui.Can(w, "full") && nui.Btn(c, nui.T("New goal"), "stars_2", nui.BtnGhost, nui.BtnXs).Clicked() {
			kit.OpenGoalDialog(p.App, client.GoalInput{})
		}
	})
	if len(shown) == 0 {
		kit.Faint(c, nui.T("Give the Secretary Bot a goal: it plans the work, proposes who does it and follows it to the end."))
		return
	}
	ui.Column(c).Gap(10).MinWidth(0).Children(func() {
		for _, g := range shown {
			kit.GoalCard(c.Key("g:"+g.ID), p, w, g, false)
		}
	})
}
