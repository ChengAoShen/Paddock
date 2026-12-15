package remote

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// A bundle answers several reads at once, each as the device's own
// request would be answered (its permission, the services' 404s), and
// 304 for an answer the device already has. Event streams are left to be
// read on their own.
func TestBundle(t *testing.T) {
	e := newEnv(t)
	e.srv.Handle("full", pairing.PermFull, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`"secret"`))
	}))
	dev, store, rec := e.pair(t, pairing.PermView, relay.RouteRelay)
	c := connect(t, dev, store, rec, relay.RouteRelay, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ask := func(gets ...BundleGet) []BundleAnswer {
		t.Helper()
		var out BundleResponse
		if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: gets}, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Answers) != len(gets) {
			t.Fatalf("%d answers for %d reads", len(out.Answers), len(gets))
		}
		return out.Answers
	}
	body := func(a BundleAnswer) string {
		if a.JSON != nil {
			return string(a.JSON)
		}
		return string(a.Body)
	}
	a := ask(BundleGet{URL: "http://agentd/v1/agents"}, BundleGet{URL: "http://agentd/v1/nothing"},
		BundleGet{URL: "http://full/x"}, BundleGet{URL: "http://agentd/v1/sessions/s1/events"}, BundleGet{URL: "http://hub/v1/whoami"})
	if a[0].Status != 200 || strings.TrimSpace(body(a[0])) != `[{"id":"claude"}]` || a[0].ETag == "" {
		t.Fatalf("agents: %+v", a[0])
	}
	if a[1].Status != 404 {
		t.Fatalf("a missing read: %+v", a[1])
	}
	if a[2].Status != http.StatusForbidden || a[2].Header[RefusalHeader] != "needs_full" {
		t.Fatalf("a read the device may not make: %+v", a[2])
	}
	if a[3].Status != 0 {
		t.Fatalf("an event stream was bundled: %+v", a[3])
	}
	if a[4].Status != 200 || !strings.Contains(string(a[4].JSON), `"device"`) {
		t.Fatalf("whoami: %+v", a[4])
	}
	b := ask(BundleGet{URL: "http://agentd/v1/agents", ETag: a[0].ETag}, BundleGet{URL: "http://agentd/v1/agents", ETag: "other"})
	if b[0].Status != http.StatusNotModified || body(b[0]) != "" {
		t.Fatalf("unchanged: %+v", b[0])
	}
	if b[1].Status != 200 || body(b[1]) == "" {
		t.Fatalf("changed: %+v", b[1])
	}
	// No bundle inside a bundle.
	if c := ask(BundleGet{URL: "http://hub/v1/bundle"}); c[0].Status != http.StatusBadRequest {
		t.Fatalf("nested: %+v", c[0])
	}
}
