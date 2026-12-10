package graph

// Background tasks on the Graph (client.BackgroundAgents): what an agent
// put in the background (a command waiting on CI, a background
// sub-agent) is a small card under it while it runs, saying for how long
// and its last line of output (all of it on hover); its menu stops it.
// Ended ones stay a couple of minutes, faint, then go.

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// bgLine is a background task's line: how long it has run (or that it
// ended) and its last line of output.
func bgLine(a *client.Agent, now time.Time) string {
	head := ""
	switch {
	case a.Ended:
		head = stateWord(string(a.Status))
	case !a.Started.IsZero():
		head = nui.T("Running for {0}", shortDur(now.Sub(a.Started)))
	}
	switch {
	case a.Activity == "":
		return head
	case head == "":
		return a.Activity
	}
	return head + " · " + a.Activity
}

// shortDur is a duration in its largest unit: 45s, 12m, 3h.
func shortDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return itoa(max(0, int(d.Seconds()))) + "s"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m"
	}
	return itoa(int(d.Hours())) + "h"
}

// bgTaskMenu is a background task's menu: its agent's conversation, and
// Stop while it runs.
func (g *gview) bgTaskMenu(m *ui.Menu, a *client.Agent) {
	if m.Item(nui.T("Open conversation")).Chosen() {
		g.act("open", a.ParentID)
	}
	if a.BgCanStop && g.canFull && m.Item(nui.T("Stop")).Chosen() {
		sid, tid := client.BgTaskOf(a.ID)
		g.p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.BackgroundOps)
			if !ok {
				return errUnsupported
			}
			return ops.StopBackground(ctx, sid, tid)
		}, nil)
	}
}
