package team

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"paddock/internal/store"
)

// Accepted (验收): the person looked at a finished task's work and took
// it. A light flag per team, kept in the store's kv ("accepted/<team>" →
// when); the board's "To accept" column empties as tasks are accepted.
// New work in the team (a prompt to any of its sessions) reopens it.

const acceptKey = "accepted/" // + team

// acceptedAt is when the team's task was accepted; zero when it is not.
func (h *Hub) acceptedAt(team string) time.Time {
	v, err := h.db.GetKV(acceptKey + team)
	if err != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, v)
	return t
}

// Accept marks the team's task accepted (on) or not (off).
func (h *Hub) Accept(id string, on bool) error {
	team, err := h.teamOfTask(id)
	if err != nil {
		return err
	}
	if !on {
		h.reopen(team)
		return nil
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := h.db.PutKV(acceptKey+team, now.Format(time.RFC3339)); err != nil {
		return err
	}
	h.teamEvent(team, "accepted", map[string]any{"accepted": true, "time": now})
	return nil
}

// reopen clears the flag (new work, or the person's undo).
func (h *Hub) reopen(team string) {
	if team == "" || h.acceptedAt(team).IsZero() {
		return
	}
	_ = h.db.DeleteKV(acceptKey + team)
	h.teamEvent(team, "accepted", map[string]any{"accepted": false})
}

// teamOfTask takes the board's task id (a team's id) or a store task's.
func (h *Hub) teamOfTask(id string) (string, error) {
	if t, err := h.db.Team(id); err == nil {
		return t.ID, nil
	}
	teams, _ := h.db.Teams()
	for _, t := range teams {
		if t.Task == id {
			return t.ID, nil
		}
	}
	return "", fmt.Errorf("no task %s: %w", id, store.ErrNotFound)
}

// acceptRoutes:
//
//	POST /v1/tasks/{id}/accept        the person accepts the finished task
//	POST /v1/tasks/{id}/accept/undo   and takes it back
func (h *Hub) acceptRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/tasks/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"accepted": true}, notFound(h.Accept(r.PathValue("id"), true)))
	})
	mux.HandleFunc("POST /v1/tasks/{id}/accept/undo", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"accepted": false}, notFound(h.Accept(r.PathValue("id"), false)))
	})
}

// stepNow is each session's latest tool call title, by busKey (the
// board's "current step"): in memory, one short line a session.
var stepNow sync.Map

func (h *Hub) stepOf(id string) string {
	v, _ := stepNow.Load(busKey{h, id})
	s, _ := v.(string)
	return s
}

// planNow is each session's latest plan (an ACP "plan" update) as
// [entries completed, entries], by busKey: in memory, like stepNow.
var planNow sync.Map

// planProgress is a session's plan progress; ok false before any plan.
func (h *Hub) planProgress(id string) (done, of int, ok bool) {
	v, ok := planNow.Load(busKey{h, id})
	if !ok {
		return 0, 0, false
	}
	p := v.([2]int)
	return p[0], p[1], true
}

// SetProgress gives the Hub where each team's live workflow run is: its
// stage or round, of how many (workflow.Install sets the engine's).
func (h *Hub) SetProgress(f func() map[string][2]int) { h.progress.Store(&f) }

// workflowProgress is the live runs' place by team; nil without an engine.
func (h *Hub) workflowProgress() map[string][2]int {
	if f := h.progress.Load(); f != nil && *f != nil {
		return (*f)()
	}
	return nil
}
