package main

import "paddock/app/client"

// trayCounts are the tray's numbers: running and waiting are members
// (starting counts as running), from the one source the sidebar, board
// and Overview read (client.Counts); the badge is the one "needs you"
// number (client.NeedsYouOf), as on the sidebar and the Overview.
func trayCounts(w *client.Workspace) (running, waiting, badge int) {
	if w == nil {
		return 0, 0, 0
	}
	return w.Counts.Busy(), w.Counts.NeedsYou, client.NeedsYouOf(w)
}
