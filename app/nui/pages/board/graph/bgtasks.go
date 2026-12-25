package graph

// Background tasks on the Graph (client.BackgroundAgents): what an agent
// put in the background (a command waiting on CI, a background
// sub-agent) is a small card under it while it runs, saying for how long
// and its last line of output (all of it on hover); its menu stops it.
// Ended ones stay a couple of minutes, faint, then go.

import (
	"context"
	"strings"
	"time"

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
	unit := func(n int, en, zh string) string {
		if nui.Lang() == "zh" {
			return itoa(n) + " " + zh
		}
		return itoa(n) + en
	}
	switch {
	case d < time.Minute:
		return unit(max(0, int(d.Seconds())), "s", "秒")
	case d < time.Hour:
		return unit(int(d.Minutes()), "m", "分钟")
	}
	return unit(int(d.Hours()), "h", "小时")
}

// bgTaskMenu is a background task's menu: its agent's conversation, and
// Stop while it runs.
func (g *gview) bgTaskMenu(m *nui.Menu, a *client.Agent) {
	m.Item(nui.T("Open conversation")).OnClick(func() {
		g.act("open", a.ParentID)
	})
	if a.BgCanStop && g.full() {
		sid, tid := client.BgTaskOf(a.ID)
		m.Item(nui.T("Stop")).OnClick(func() { g.stopTask(sid, tid) })
	}
}

// stopTask stops a background task of session sid.
func (g *gview) stopTask(sid, id string) {
	g.session(func(ctx context.Context, ops client.SessionAPI) error { return ops.StopBackground(ctx, sid, id) })
}

// subTask is the running background task of a sub-agent sent to the
// background, when it can be stopped: the sub-agent is drawn as itself
// (its row in the Hub's store), its task only gives it Stop.
func subTask(w *client.Workspace, a *client.Agent) (client.BackgroundTask, bool) {
	if w == nil || a.Role != client.RoleSubagent || a.ParentID == "" {
		return client.BackgroundTask{}, false
	}
	call := strings.TrimPrefix(a.ID, a.ParentID+":")
	for _, t := range w.BgTasks[a.ParentID] {
		if t.ToolCall == call && t.Running() && t.CanStop {
			return t, true
		}
	}
	return client.BackgroundTask{}, false
}
