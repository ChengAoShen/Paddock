package main

import "paddock/app/client"

// trayCounts are the tray's numbers, from the one source the sidebar,
// board and Overview read (client.Counts): running and waiting are
// members (starting counts as running); the badge counts items waiting
// for the person (approvals and questions), not agents (Counts.Waiting).
func trayCounts(w *client.Workspace) (running, waiting, badge int) {
	if w == nil {
		return 0, 0, 0
	}
	return w.Counts.Busy(), w.Counts.NeedsYou, w.Counts.Waiting
}
