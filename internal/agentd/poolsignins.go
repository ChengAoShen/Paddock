package agentd

import (
	"net/http"

	"paddock/internal/signinimport"
)

// signInRoutes: the agent sign-ins of this machine (internal/signinimport).
//
//	GET  /v1/signins          [signinimport.Found]: who, never a token
//	POST /v1/signins/export   {kind, key} -> signinimport.Bundle: that one sign-in's files
//
// The export is for the Hub only: it asks a node for one when someone
// with full permission adds it to the pool, over the nodes link, and a
// joined desktop's app reads its own machine's. No paired device may
// reach it (remote.AgentdPolicy).
func (m *Manager) signInRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/signins", func(w http.ResponseWriter, r *http.Request) {
		reply(w, signinimport.Recent(), nil)
	})
	mux.HandleFunc("POST /v1/signins/export", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Kind string `json:"kind"`
			Key  string `json:"key"`
		}
		if !decode(w, r, &req) {
			return
		}
		b, err := signinimport.Export(req.Kind, req.Key)
		if err == signinimport.ErrNotFound {
			err = notFound(err)
		}
		reply(w, b, err)
	})
}
