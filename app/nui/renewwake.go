package nui

import (
	"time"

	"paddock/app/client"
)

// An account's rest ends, or its used-up window renews, with no event: the
// pages would say "Resting" with a time already past until something else
// changed. The workspace is read again at that moment, and once more a
// little later, when the gateway has read the account's usage again
// (internal/gateway untilRenewal).

// renewReread is how long after the renewal the second read comes.
const renewReread = 15 * time.Second

func init() {
	workspaceWatchers = append(workspaceWatchers, func(a *App, w *client.Workspace) {
		if a.renewWake != nil {
			a.renewWake.Stop()
			a.renewWake = nil
		}
		if w.Source == "mock" {
			return
		}
		at := NextRenewal(w, time.Now())
		if at.IsZero() {
			return
		}
		d := time.Until(at) + time.Second
		a.renewWake = time.AfterFunc(d, func() {
			a.Update(a.reloadWorkspace)
			time.AfterFunc(renewReread, func() { a.Update(a.reloadWorkspace) })
		})
	})
}

// NextRenewal is the soonest moment after now at which an account the
// workspace shows stops resting or a used-up window of one renews; zero
// when none waits.
func NextRenewal(w *client.Workspace, now time.Time) time.Time {
	var next time.Time
	soonest := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	for _, a := range w.Accounts {
		soonest(a.RestUntil)
		for _, q := range a.Windows {
			if q.UsedPercent >= 100 {
				soonest(q.ResetAt)
			}
		}
	}
	return next
}
