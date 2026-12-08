package nodes

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// AddRequest adds a node (POST /v1/nodes).
type AddRequest struct {
	Kind  string `json:"kind"` // ssh (dial-in nodes join with an invite)
	Host  string `json:"host"`
	Name  string `json:"name,omitempty"`
	Trust string `json:"trust,omitempty"` // host key fingerprint the user accepted
	// Password, for a host that refused every key: used once to install
	// the Hub's key there, never stored.
	Password string `json:"password,omitempty"`
}

// routes are the Hub's node endpoints:
//
//	GET    /v1/nodes                    [Status], this machine first (kind "hub")
//	POST   /v1/nodes                    AddRequest -> Status; 409 {error, host, fingerprint} for an unknown host key
//	POST   /v1/nodes/invite             {name?} -> {code, expires, fingerprint, listen}
//	GET    /v1/nodes/{name}             Status
//	DELETE /v1/nodes/{name}?stop=1      forget the node (stop: shut its agentd down)
//	POST   /v1/nodes/{name}/reconnect   reconnect (and redeploy when needed)
//	GET    /v1/nodes/{name}/logs?lines= the node's agentd.log (text)
func (h *Hub) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/nodes", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, h.Statuses(), nil) })
	mux.HandleFunc("POST /v1/nodes", func(w http.ResponseWriter, r *http.Request) {
		var req AddRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		switch req.Kind {
		case "", KindSSH:
		default:
			writeJSON(w, nil, errors.New(`kind must be "ssh"; dial-in nodes join with a code from POST /v1/nodes/invite`))
			return
		}
		st, err := h.AddSSHPassword(r.Context(), req.Host, req.Name, req.Trust, req.Password)
		var ae *AuthError
		if errors.As(err, &ae) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": ae.Error(), "host": ae.Host, "needs_password": true, "password_refused": ae.Tried})
			return
		}
		var uh *UnknownHostError
		if errors.As(err, &uh) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": uh.Error(), "host": uh.Host, "fingerprint": uh.Fingerprint})
			return
		}
		writeJSON(w, st, err)
	})
	mux.HandleFunc("POST /v1/nodes/invite", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		code, exp, err := h.Invite(req.Name)
		listen := ""
		h.mu.Lock()
		if h.ln != nil {
			listen = h.ln.Addr().String()
		}
		h.mu.Unlock()
		writeJSON(w, map[string]any{"code": code, "expires": exp.UTC().Format(time.RFC3339), "fingerprint": h.HubFingerprint(), "listen": listen}, err)
	})
	mux.HandleFunc("GET /v1/nodes/{name}", func(w http.ResponseWriter, r *http.Request) {
		n := h.node(r.PathValue("name"))
		if n == nil {
			writeJSON(w, nil, errors.New("no session: no node "+r.PathValue("name")))
			return
		}
		writeJSON(w, n.status(), nil)
	})
	mux.HandleFunc("DELETE /v1/nodes/{name}", func(w http.ResponseWriter, r *http.Request) {
		stop, _ := strconv.ParseBool(r.URL.Query().Get("stop"))
		writeJSON(w, map[string]bool{"ok": true}, h.Remove(r.Context(), r.PathValue("name"), stop))
	})
	mux.HandleFunc("POST /v1/nodes/{name}/reconnect", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true}, h.Reconnect(r.PathValue("name")))
	})
	mux.HandleFunc("GET /v1/nodes/{name}/logs", func(w http.ResponseWriter, r *http.Request) {
		lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		s, err := h.Logs(r.Context(), r.PathValue("name"), lines)
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, s)
	})
}
