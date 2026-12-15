package advisor

import (
	"net/http"
	"sync"
	"time"

	"paddock/internal/team"
)

// Svc is the advisor and review part of the team layer (team.Part,
// team.Advising): the advisor's session and its consultations, the done
// gate, and reviews by an agent or a reviewer of its own. What the team's
// settings keep of them (team.AdvisorConfig, team.ReviewRule) and what the
// agents are told is the core's (advising.go).
type Svc struct {
	h *team.Hub
	// adv serializes the consultations of each team's advisor (team id →
	// *sync.Mutex).
	adv sync.Map
	// consultSync is how long an agent's consult or done report waits for
	// the advisor before it goes on without (the answer comes later).
	consultSync time.Duration
}

// New is the advisor part, for team.Options.Parts.
func New() *Svc { return &Svc{consultSync: defaultConsultSync} }

// Of is the advisor part installed on h (nil when none is).
func Of(h *team.Hub) *Svc { return team.PartOf[*Svc](h) }

// Attach installs the part: the core's advising and the endpoints.
func (svc *Svc) Attach(h *team.Hub) error {
	svc.h = h
	h.HandleAdvising(svc)
	h.HandleRoutes(func(mux *http.ServeMux) {
		svc.advisorRoutes(mux)
		svc.routes(mux) // review.go
	})
	return nil
}
