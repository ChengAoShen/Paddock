package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

// A model that disappears upstream: the vendor answers 404 for it and its
// /models no longer lists it. Before, the list was kept ten minutes and
// every request in them went to the model and got the vendor's 404 (a
// group of it alone: the agent saw the raw 404; GROUPS-TEST 7b). Now the
// first 404 reads the list again, the model is left out at once, the
// request goes on to the group's next model, and the routing log says so.
func TestModelGoneUpstreamIsDropped(t *testing.T) {
	var mu sync.Mutex
	upList := []string{"sol", "mini"}
	var solAsked atomic.Int32
	var seen atomic.Value
	good := anthropicUp(t, &seen)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		have := slices.Clone(upList)
		mu.Unlock()
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models") {
			var data []map[string]string
			for _, m := range have {
				data = append(data, map[string]string{"id": m})
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		var m translate.MsgRequest
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &m)
		if m.Model == "sol" {
			solAsked.Add(1)
		}
		if !slices.Contains(have, m.Model) {
			w.WriteHeader(404)
			w.Write([]byte(`{"type":"error","error":{"type":"not_found_error","message":"model: ` + m.Model + `"}}`))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		good(w, r)
	}))
	t.Cleanup(up.Close)
	g, gw := newGateway(t, &config.Config{
		Providers: []config.Provider{{ID: "fb", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"fb-key-0001"}}},
		Groups:    []config.Group{{ID: "two", Models: []string{"fb/sol", "fb/mini"}}},
		Sticky:    new(bool),
	})
	if got := ask(t, gw.URL, "group/two", nil, hi); got != "Hello world" {
		t.Fatalf("first: %q", got)
	}
	if e := g.Routes()[0]; e.Upstream != "sol" {
		t.Fatalf("first served by %s", e.Upstream)
	}

	mu.Lock()
	upList = []string{"mini"} // sol is gone upstream
	mu.Unlock()
	if got := ask(t, gw.URL, "group/two", nil, hi); got != "Hello world" {
		t.Fatalf("after sol went: %q", got)
	}
	rs := g.Routes()
	if e := rs[0]; e.Status != 200 || e.Upstream != "mini" {
		t.Errorf("served row %+v, want mini", e)
	}
	if e := rs[1]; e.Status != 404 || e.Upstream != "sol" || e.Group != "two" || !strings.Contains(e.Reason, "no longer has sol") {
		t.Errorf("drop row %+v", e)
	}
	// left out at once: the group, the bare model and the list
	asked := solAsked.Load()
	ask(t, gw.URL, "group/two", nil, hi)
	if solAsked.Load() != asked {
		t.Error("sol was asked again")
	}
	if ts := g.Resolve(t.Context(), "fb/sol"); len(ts) != 0 {
		t.Errorf("fb/sol still resolves: %v", ts)
	}
	if _, ok := listModelsOf(t, gw.URL)["fb/sol"]; ok {
		t.Error("fb/sol still listed")
	}
}
