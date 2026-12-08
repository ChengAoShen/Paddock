package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Where machines join the Hub: the port, and an older Hub, which reads
// the path as a node named "invite".
func TestLiveNodeJoinPort(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/nodes/invite", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"listen":"studio.local:3538","port":3538}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	h := NewHub(HubOptions{Name: "Studio", Transport: http.DefaultTransport, Gateway: srv.URL, Agentd: srv.URL})
	defer h.Close()
	if p, err := h.NodeJoinPort(context.Background()); err != nil || p != 3538 {
		t.Fatalf("port %d %v", p, err)
	}
	old := http.NewServeMux()
	old.HandleFunc("GET /v1/nodes/{name}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"no session: no node `+r.PathValue("name")+`"}`)
	})
	osrv := httptest.NewServer(old)
	defer osrv.Close()
	o := NewHub(HubOptions{Name: "Old", Transport: http.DefaultTransport, Gateway: osrv.URL, Agentd: osrv.URL})
	defer o.Close()
	if _, err := o.NodeJoinPort(context.Background()); !errors.Is(err, ErrOldHub) {
		t.Fatalf("an older hub: %v", err)
	}
}
