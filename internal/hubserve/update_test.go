package hubserve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The agents an update stops: those running here, not on other machines,
// nor finished ones.
func TestRunningAgents(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`[{"status":"running"},{"status":"idle"},{"status":"waiting"},{"status":"starting"},
			{"status":"running","node":"gpu"},{"status":"exited"},{"status":"error"}]`))
	}))
	defer s.Close()
	n, err := RunningAgents(context.Background(), strings.TrimPrefix(s.URL, "http://"))
	if err != nil || n != 4 {
		t.Fatalf("%d %v", n, err)
	}
	s.Close()
	if _, err := RunningAgents(context.Background(), strings.TrimPrefix(s.URL, "http://")); err == nil {
		t.Fatal("no agentd, no error")
	}
}
