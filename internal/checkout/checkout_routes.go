package checkout

import (
	"errors"
	"net/http"
	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/team"
)

// CheckoutRequest records a checkout by hand (PUT /v1/projects/{id}/checkouts/{device}).
type CheckoutRequest struct {
	Path   string `json:"path"`
	Remote string `json:"remote,omitempty"`
	// Clone clones the project's repository on the device instead (path
	// optional: where to clone).
	Clone bool `json:"clone,omitempty"`
}

func (svc *Svc) checkoutRoutes(mux *http.ServeMux) {
	h := svc.h
	mux.HandleFunc("GET /v1/checkouts", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.Store().Checkouts(r.URL.Query().Get("project"))
		team.Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/projects/{id}/checkouts", func(w http.ResponseWriter, r *http.Request) {
		if _, err := h.Store().Project(r.PathValue("id")); err != nil {
			team.Reply(w, nil, team.NotFound(err))
			return
		}
		v, err := h.Store().Checkouts(r.PathValue("id"))
		team.Reply(w, v, err)
	})
	mux.HandleFunc("PUT /v1/projects/{id}/checkouts/{device}", func(w http.ResponseWriter, r *http.Request) {
		p, err := h.Store().Project(r.PathValue("id"))
		if err != nil {
			team.Reply(w, nil, team.NotFound(err))
			return
		}
		var req CheckoutRequest
		if !team.Decode(w, r, &req) {
			return
		}
		dev := team.NormDevice(r.PathValue("device"))
		c := store.Checkout{Project: p.ID, Device: dev, Path: req.Path, Remote: req.Remote, Source: "manual"}
		if req.Clone {
			url := req.Remote
			if url == "" {
				cs, _ := h.Store().Checkouts(p.ID)
				for _, x := range cs {
					url = team.FirstNonEmpty(url, x.Remote)
				}
			}
			if url == "" {
				team.Reply(w, nil, team.BadRequest(errors.New("the project has no known remote; give remote")))
				return
			}
			node := dev
			if dev == "local" {
				node = ""
			}
			res, err := h.Manager().Clone(r.Context(), node, agentd.CloneRequest{URL: url, Dir: req.Path})
			if err != nil {
				team.Reply(w, nil, err)
				return
			}
			c.Path, c.Remote, c.Source = res.Path, url, "clone"
		}
		if c.Path == "" {
			team.Reply(w, nil, team.BadRequest(errors.New("give the path (or clone: true)")))
			return
		}
		if err := h.Store().SetCheckout(c); err != nil {
			team.Reply(w, nil, err)
			return
		}
		got, err := h.Store().Checkout(p.ID, dev)
		team.Reply(w, got, err)
	})
	mux.HandleFunc("DELETE /v1/projects/{id}/checkouts/{device}", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, map[string]bool{"ok": true}, h.Store().DeleteCheckout(r.PathValue("id"), team.NormDevice(r.PathValue("device"))))
	})
}
