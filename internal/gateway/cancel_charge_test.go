package gateway

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/config"
)

// An agent that goes away after the upstream said what the prompt used,
// before any content, is still charged for it: the route, the ledger
// (with its cache read and write) and the cost.
func TestCanceledRequestCharged(t *testing.T) {
	started := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":300,"cache_creation_input_tokens":50}}}`+"\n\n")
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer up.Close()
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"claude-sonnet-4"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	gw := httptest.NewServer(g.Handler())
	defer gw.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", gw.URL+"/v1/messages",
		strings.NewReader(`{"model":"an/claude-sonnet-4","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("x-paddock-session", "s1")
	done := make(chan struct{})
	go func() {
		defer close(done)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	<-started
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	var e *RouteEntry
	for i := 0; i < 100 && e == nil; i++ {
		for _, r := range g.Routes() {
			if r.Canceled {
				e = &r
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e == nil || e.InputTokens != 360 || e.CacheReadTokens != 300 || e.CacheWriteTokens != 50 || e.OutputTokens != 1 || e.CostUSD <= 0 {
		t.Fatalf("cancelled route: %+v", e)
	}
	us := g.SessionsUsage("s1")
	if len(us) != 1 || len(us[0].Accounts) != 1 {
		t.Fatalf("ledger: %+v", us)
	}
	if a := us[0].Accounts[0]; a.InputTokens != 360 || a.CacheReadTokens != 300 || a.CacheWriteTokens != 50 || a.CostUSD <= 0 {
		t.Fatalf("ledger row: %+v", a)
	}
}
