package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The Library page lists what the Hub's library has, with the programs
// each item reached (it showed "empty" on every real Hub before).
func TestAgentdLibrary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/library" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"dir":"/x","instructions":12,"instructions_in":["claude"],
			"mcp":[{"name":"probe","runs":"python3 echo.py","server":{"command":"python3"},"agents":["claude","codex"]}],
			"skills":[{"name":"review","description":"Reviews.","agents":["claude"],"source":{"kind":"folder","imported":"2026-12-01T10:00:00Z"}}]}`))
	}))
	defer srv.Close()
	got := (&Agentd{Base: srv.URL, HTTP: srv.Client()}).Library(context.Background())
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if got[0].Kind != "instructions" || got[1].Name != "probe" || strings.Join(got[1].Targets, ",") != "claude,codex" ||
		got[2].Description != "Reviews." || got[2].Updated.IsZero() {
		t.Fatalf("%+v", got)
	}
	// An agentd without the route: no list, not an empty one.
	if l := (&Agentd{Base: srv.URL + "/none", HTTP: srv.Client()}).Library(context.Background()); l != nil {
		t.Fatalf("%+v", l)
	}
}
