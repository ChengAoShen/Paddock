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

// A Hub that stops answering leaves what it last said on the pages (its
// conversations, its machines), with the line that names it and its own
// machine offline, not an empty workspace.
func TestUnreachableHubKeepsLastSeen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"claude","name":"Claude Code","installed":true}]`))
		case "/v1/sessions":
			w.Write([]byte(`[{"id":"s1","agent":"claude","status":"running","dir":"/tmp/app","title":"Fix the build"}]`))
		case "/v1/approvals", "/v1/nodes":
			w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	l := NewLive(LiveOptions{Kind: "hub", Name: "Studio", Gateway: srv.URL, Agentd: srv.URL, HTTP: &http.Client{Timeout: time.Second}})
	defer l.Close()
	w, err := l.Workspace(context.Background())
	if err != nil || !w.Hub.Online || len(w.Agents) != 1 {
		t.Fatalf("while it answers: %v %+v", err, w)
	}
	srv.Close()
	w, err = l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w.Hub.Online || len(w.Notices) != 1 || !strings.Contains(w.Notices[0], "Cannot reach Studio") {
		t.Fatalf("hub %+v notices %q", w.Hub, w.Notices)
	}
	if len(w.Agents) != 1 || w.Agents[0].ID != "s1" {
		t.Fatalf("the conversations it last said are gone: %+v", w.Agents)
	}
	for _, d := range w.Devices {
		if d.Kind == "hub" && d.Online {
			t.Fatalf("the Hub's machine is online: %+v", d)
		}
	}
}
