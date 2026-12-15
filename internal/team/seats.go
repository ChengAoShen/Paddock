package team

import (
	"net/http"
)

// Seats (位置, store.Seat): a place on a team kept across hand-offs. Who
// sits in it now is Current; its sleep policy, whether it may delegate and
// the review rule on it stay with it.
//
//	GET /v1/teams/{id}/seats    a team's seats
//	GET /v1/seats/{id}          one seat ({id} may also be a session in it)
func (h *Hub) seatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/teams/{id}/seats", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.db.TeamSeats(r.PathValue("id"))
		Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/seats/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		st, err := h.db.Seat(id)
		if err != nil {
			st, err = h.db.SeatOf(id)
		}
		if err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		Reply(w, st, nil)
	})
}
