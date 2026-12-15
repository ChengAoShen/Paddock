package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Where machines join the Hub: the port; a Hub without the route is
// ErrOldHub.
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
	// a Hub without the route
	none := httptest.NewServer(http.NotFoundHandler())
	defer none.Close()
	o := NewHub(HubOptions{Name: "Old", Transport: http.DefaultTransport, Gateway: none.URL, Agentd: none.URL})
	defer o.Close()
	if _, err := o.NodeJoinPort(context.Background()); !errors.Is(err, ErrOldHub) {
		t.Fatalf("a Hub without the route: %v", err)
	}
}
