package team

import (
	"errors"

	"paddock/internal/store"
)

// A team whose lead never started has nothing in it: no conversation,
// no lead. Its record named the project, and a device listed it as a
// task of its own that nothing could remove (three failed starts left
// three such teams on the owner's Hub). A failed start removes its team;
// the Hub's start sweeps away those left from before.

// dropTeam removes a team with no conversations, with what it kept
// aside (its advisor's settings).
func (h *Hub) dropTeam(id string) {
	if err := h.db.DeleteTeam(id); err != nil {
		if !errors.Is(err, store.ErrTeamInUse) {
			h.log.Warn("remove a team that did not start", "team", id, "err", err)
		}
		return
	}
	_ = h.db.DeleteKV(advisorKey + id)
}

// sweepEmptyTeams removes the teams with no lead and no conversation.
func (h *Hub) sweepEmptyTeams() {
	teams, err := h.db.Teams()
	if err != nil {
		return
	}
	n := 0
	for _, t := range teams {
		if t.Lead != "" {
			continue
		}
		if ss, err := h.db.TeamSessions(t.ID); err != nil || len(ss) > 0 {
			continue
		}
		if err := h.db.DeleteTeam(t.ID); err == nil {
			_ = h.db.DeleteKV(advisorKey + t.ID)
			n++
		}
	}
	if n > 0 {
		h.log.Info("removed teams that never started", "count", n)
	}
}
