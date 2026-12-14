package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/pool"
)

// Every routed request is a line in the day's file under the data
// folder, read back by day and session; days past a week are deleted.
func TestRouteLogOnDisk(t *testing.T) {
	gw, g, k := keyedGW(t, "", "key-one")
	dir := filepath.Join(t.TempDir(), "routes")
	old := filepath.Join(dir, time.Now().AddDate(0, 0, -8).Format(time.DateOnly)+".jsonl")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	g.OpenRouteLog(dir)
	t.Cleanup(g.disk.close)
	_, _ = io.ReadAll(askPath(t, gw.URL, "/v1/messages", "s1").Body)
	k.set("key-one", "spent")
	_, _ = io.ReadAll(askPath(t, gw.URL, "/v1/messages", "s2").Body)

	all, err := g.RoutesOn(today(), "")
	if err != nil || len(all) != 2 || all[0].Session != "s2" || all[0].Status != 429 || all[1].Status != 200 {
		t.Fatalf("day: %v %+v", err, all)
	}
	one, _ := g.RoutesOn(today(), "s1")
	if len(one) != 1 || one[0].Session != "s1" {
		t.Fatalf("session: %+v", one)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("a day past the week is kept: %v", err)
	}
	resp, err := http.Get(gw.URL + "/paddock/routes?day=" + today() + "&session=s2")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got []RouteEntry
	_ = json.NewDecoder(resp.Body).Decode(&got)
	if len(got) != 1 || got[0].Session != "s2" {
		t.Fatalf("GET: %+v", got)
	}
}

// A bare model one provider alone serves is logged as provider/model, so
// one model is one row however the agent spelled it.
func TestModelSpelledOneWay(t *testing.T) {
	gw, g, _ := keyedGW(t, "", "key-one")
	for _, m := range []string{"m", "a/m"} {
		req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"`+m+`","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	for _, e := range g.Routes() {
		if e.Model != "a/m" {
			t.Fatalf("logged as %q", e.Model)
		}
	}
}

// The flow's totals count each request once by its outcome, and the
// refusals on the way apart; a failed request keeps its own status.
func TestFlowTotalsCountRequests(t *testing.T) {
	gw, g, k := keyedGW(t, "order", "key-one", "key-two")
	k.set("key-one", "down")
	_, _ = io.ReadAll(askPath(t, gw.URL, "/v1/messages", "s1").Body) // refused by key-one, served by key-two
	k.set("key-two", "spent")
	g.Providers()[0].Accounts()[0].State = pool.State{}
	_, _ = io.ReadAll(askPath(t, gw.URL, "/v1/messages", "s1").Body) // key-one down, key-two spent: fails
	tot := g.FlowNow().Totals["5m"]
	if tot.Requests != 2 || tot.Served != 1 || tot.Failed != 1 || tot.Refusals != 3 || len(tot.ByStatus) != 1 {
		t.Fatalf("totals %+v (routes %d)", tot, len(g.Routes()))
	}
}

// A flow edge keeps the cache's part of its input, summed over requests:
// without it /paddock/flow showed a cached conversation as uncached.
func TestFlowKeepsCacheSplit(t *testing.T) {
	f := &flowLog{mins: map[int64]map[string]*FlowEdge{}}
	at := time.Now()
	for range 2 {
		f.add(RouteEntry{Time: at, Session: "s", Model: "group/auto", Provider: "claude", AccountID: "a", Status: 200,
			InputTokens: 120_000, CacheReadTokens: 100_000, CacheWriteTokens: 15_000, OutputTokens: 300}, nil)
	}
	edges := f.since(at.Add(-time.Minute))
	if len(edges) != 1 || edges[0].InputTokens != 240_000 || edges[0].CacheReadTokens != 200_000 || edges[0].CacheWriteTokens != 30_000 {
		t.Fatalf("edges %+v", edges)
	}
}
