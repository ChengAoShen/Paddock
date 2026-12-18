package team

import (
	"fmt"
	"net/http"
	"sync"

	"paddock/internal/store"
)

// There is no acceptance (验收) since 0.0.23: a person not happy with a
// result says so in the conversation. The team's accepted column
// (store.Team.Accepted) stays as 0.0.22 left it, unread, so 0.0.22 still
// reads it after a downgrade.

// TeamOfTask takes the board's task id: a team's id, or the id of the
// task record a team was made with before 0.0.22.
func (h *Hub) TeamOfTask(id string) (string, error) {
	t, err := h.db.TeamOfTask(id)
	if err != nil {
		return "", fmt.Errorf("no task %s: %w", id, store.ErrNotFound)
	}
	return t.ID, nil
}

// acceptRoutes: a 0.0.22 phone App still sends these. They answer as
// before and change nothing.
//
//	POST /v1/tasks/{id}/accept        (was: the person accepts the finished task)
//	POST /v1/tasks/{id}/accept/undo   (was: and takes it back)
func (h *Hub) acceptRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/tasks/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, map[string]bool{"accepted": true}, nil)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/accept/undo", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, map[string]bool{"accepted": false}, nil)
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
