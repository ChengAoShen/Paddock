package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

var heavyAsk = `[{"role":"user","content":"Refactor the scheduler architecture and explain why it deadlocks. ` + strings.Repeat("Context line. ", 150) + `"}]`

// A customised tier naming a group that has become empty gives way to the
// next tier that serves (standard, heavy, light), then to the automatic
// groups, and the route row says so.
func TestEmptyTierFallsBack(t *testing.T) {
	cfg := tierCfg(t)
	cfg.Groups = []config.Group{
		{ID: "gone", Models: []string{"nobody/m"}}, // its provider was removed
		{ID: "auto", Tiers: &config.Tiers{Light: "small/m", Standard: "mid/m", Heavy: "group/gone"}},
	}
	g, gw := newGateway(t, cfg)
	if got := ask(t, gw.URL, "group/auto", nil, heavyAsk); got != "key-mid" {
		t.Fatalf("heavy request served by %s, want the standard tier's key-mid", got)
	}
	e := g.Routes()[0]
	if e.Tier != TierHeavy || e.Group != "auto" || e.Status != 200 ||
		!strings.Contains(e.TierFallback, "heavy tier (group/gone)") || !strings.Contains(e.TierFallback, "standard tier (mid/m)") {
		t.Errorf("route row %+v", e)
	}
	// the dry run says the same
	res, err := g.Try(t.Context(), "group/auto", []byte(`{"messages":`+heavyAsk+`}`))
	if err != nil || res.RoutedAs != "mid/m" || res.TierFallback == "" {
		t.Errorf("try: %+v %v", res, err)
	}

	// Every tier empty: the automatic group of the request's tier.
	cfg = tierCfg(t)
	cfg.Groups = []config.Group{
		{ID: "gone", Models: []string{"nobody/m"}},
		{ID: "auto", Tiers: &config.Tiers{Light: "group/gone", Standard: "group/gone", Heavy: "group/gone"}},
	}
	g, gw = newGateway(t, cfg)
	if got := ask(t, gw.URL, "group/auto", nil, heavyAsk); got == "" {
		t.Fatal("not served")
	}
	if e := g.Routes()[0]; e.Status != 200 || !strings.Contains(e.TierFallback, "automatic heavy group (group/best)") {
		t.Errorf("route row %+v", e)
	}
	// the list names the models it falls to, and their window
	if m := listModelsOf(t, gw.URL)["group/auto"]; len(m.Members) != 3 || m.Window == 0 {
		t.Errorf("listed %+v", m)
	}
	// A request that reaches no tier-routed group is left as it was.
	ask(t, gw.URL, "mid/m", nil, hi)
	if e := g.Routes()[0]; e.Tier != "" || e.TierFallback != "" {
		t.Errorf("untiered row %+v", e)
	}
}

// A tier whose every account is resting gives way like an empty one
// (GROUPS-TEST 4c: the heavy tier pinned to a provider whose accounts
// were all used up held the session two hours while the standard and
// light tiers had room). Only when no tier has room does the session
// wait for the allowance, on its own tier.
func TestRestingTierFallsBack(t *testing.T) {
	g, gw := newGateway(t, tierCfg(t))
	in2h := pool.Now().Add(2 * time.Hour)
	g.provider("big").Accounts()[0].State.Fail(pool.FailQuota, in2h)
	if got := ask(t, gw.URL, "group/auto", map[string]string{"x-paddock-session": "s1"}, heavyAsk); got != "key-mid" {
		t.Fatalf("heavy request served by %s, want the standard tier's key-mid", got)
	}
	e := g.Routes()[0]
	if e.Tier != TierHeavy || e.Status != 200 ||
		!strings.Contains(e.TierFallback, "heavy tier (group/big) has every account resting or used up") ||
		!strings.Contains(e.TierFallback, "standard tier (mid/m)") {
		t.Errorf("route row %+v", e)
	}
	if _, held := g.holds.get("s1"); held {
		t.Error("the session was held")
	}
	// the standard tier resting too: the light one
	g.provider("mid").Accounts()[0].State.Fail(pool.FailQuota, in2h)
	if got := ask(t, gw.URL, "group/auto", nil, heavyAsk); got != "key-small" {
		t.Fatalf("served by %s, want the light tier's key-small", got)
	}
	// nothing with room: the session waits on its own tier
	g.provider("small").Accounts()[0].State.Fail(pool.FailQuota, in2h)
	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"group/auto","max_tokens":10,"messages":`+heavyAsk+`}`))
	req.Header.Set("x-paddock-session", "s2")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 {
		t.Fatalf("status %d, want 429", resp.StatusCode)
	}
	if e := g.Routes()[0]; e.Provider != "big" || e.TierFallback != "" {
		t.Errorf("route row %+v, want the heavy tier's own, no fallback", e)
	}
	if _, held := g.holds.get("s2"); !held {
		t.Error("the session is not waiting for allowance")
	}
}

// The tier's accounts are found used up by the request itself (the
// gateway did not know yet): it goes on to a tier with room, not into a
// two-hour wait (GROUPS-TEST 4c: the first such request was held).
func TestTierRefusedGoesOnToATierWithRoom(t *testing.T) {
	cfg := tierCfg(t)
	echo := keyEcho(nil)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "key-big") {
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"type":"usage_limit_reached","message":"used up","resets_in_seconds":7200}}`))
			return
		}
		echo(w, r)
	}))
	t.Cleanup(up.Close)
	for i := range cfg.Providers {
		cfg.Providers[i].BaseURL = up.URL
	}
	g, gw := newGateway(t, cfg)
	if got := ask(t, gw.URL, "group/auto", map[string]string{"x-paddock-session": "s1"}, heavyAsk); got != "key-mid" {
		t.Fatalf("served by %s, want the standard tier's key-mid", got)
	}
	rs := g.Routes()
	if len(rs) != 1 {
		t.Fatalf("%d route rows, want 1: %+v", len(rs), rs)
	}
	if e := rs[0]; e.Status != 200 || e.Tier != TierHeavy || !strings.Contains(e.TierFallback, "has every account resting") {
		t.Errorf("route row %+v", e)
	}
	if _, held := g.holds.get("s1"); held {
		t.Error("the session was held")
	}
}

// Nothing serves any tier, nor any automatic group (no account in the
// pool): the request fails 400 (Claude Code shows its words), and that failure is a route row like any
// other.
func TestEmptyTiersFailInTheLog(t *testing.T) {
	cfg := &config.Config{Sticky: new(bool), Groups: []config.Group{
		{ID: "gone", Models: []string{"nobody/m"}},
		{ID: "auto", Tiers: &config.Tiers{Light: "group/gone", Standard: "group/gone", Heavy: "group/gone"}},
	}}
	g, gw := newGateway(t, cfg)
	body := `{"model":"group/auto","max_tokens":10,"messages":` + heavyAsk + `}`
	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(body))
	req.Header.Set("x-paddock-session", "s1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
	rs := g.Routes()
	if len(rs) != 1 {
		t.Fatalf("%d route rows, want 1", len(rs))
	}
	e := rs[0]
	if e.Status != 400 || e.Group != "auto" || e.Tier != TierHeavy || e.Session != "s1" || e.Reason == "" ||
		!strings.Contains(e.TierFallback, "nor does any other") {
		t.Errorf("route row %+v", e)
	}
	// so is a model nothing serves
	if c, _ := do(t, "POST", gw.URL+"/v1/messages", `{"model":"x/y","max_tokens":10,"messages":`+hi+`}`); c != 400 {
		t.Fatalf("status %d", c)
	}
	if e := g.Routes()[0]; e.Model != "x/y" || e.Status != 400 || e.Tier != "" {
		t.Errorf("route row %+v", e)
	}
}
