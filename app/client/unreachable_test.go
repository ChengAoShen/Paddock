package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A paired Hub that does not answer is one line naming it, not the
// gateway's and agentd's addresses with the commands to start them here.
func TestUnreachableHubNotice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing answers there now
	l := NewLive(LiveOptions{Kind: "hub", Name: "Studio", Gateway: url, Agentd: url, HTTP: &http.Client{Timeout: time.Second}})
	defer l.Close()
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Notices) != 1 || !strings.Contains(w.Notices[0], "Cannot reach") || strings.Contains(w.Notices[0], "paddock agentd") {
		t.Fatalf("notices: %q", w.Notices)
	}
}
