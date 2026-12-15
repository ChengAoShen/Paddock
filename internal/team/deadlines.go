package team

import "paddock/internal/store"

// A deadline (store.Deadline) bound to a team's task (one given in New
// conversation, or one the plan fired) follows the task: when the lead
// reports the task done, or the person accepts it, the deadline is done;
// when the lead reports it failed, it has failed. A deadline
// already over (done, failed, canceled) stays as it is.

// finishTeamDeadlines moves the team's open deadlines to status.
func (h *Hub) finishTeamDeadlines(team, status, why string) {
	if team == "" {
		return
	}
	t, err := h.db.Team(team)
	if err != nil {
		return
	}
	evs, err := h.db.Deadlines(store.DeadlineFilter{})
	if err != nil {
		return
	}
	bound := h.db.DeadlineIDOfTeam(t.ID)
	for _, ev := range evs {
		if ev.ID != bound && !eventOfTeam(ev, t) {
			continue
		}
		switch ev.Status {
		case store.DeadlineRunning, store.DeadlineReview, store.DeadlineAtRisk:
		default:
			continue
		}
		_, _ = h.db.FinishDeadline(ev.ID, status, "", why)
	}
}

// eventOfTeam tells whether ev is bound to t: by its team, or by the
// team's task (the board's task id is the team's). The event the team
// was started for (teams.event_id) is bound too.
func eventOfTeam(ev store.Deadline, t store.Team) bool {
	switch {
	case ev.TeamID != "" && ev.TeamID == t.ID:
		return true
	case ev.TaskID != "" && (ev.TaskID == t.ID || ev.TaskID == t.Task):
		return true
	}
	return false
}
