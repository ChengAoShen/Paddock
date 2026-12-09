package gateway

import (
	"net/http"
	"strings"
	"testing"

	"paddock/internal/config"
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

// Nothing serves any tier, nor any automatic group (no account in the
// pool): the request fails 404, and that failure is a route row like any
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
	if resp.StatusCode != 404 {
		t.Fatalf("status %d, want 404", resp.StatusCode)
	}
	rs := g.Routes()
	if len(rs) != 1 {
		t.Fatalf("%d route rows, want 1", len(rs))
	}
	e := rs[0]
	if e.Status != 404 || e.Group != "auto" || e.Tier != TierHeavy || e.Session != "s1" || e.Reason == "" ||
		!strings.Contains(e.TierFallback, "nor does any other") {
		t.Errorf("route row %+v", e)
	}
	// so is a model nothing serves
	if c, _ := do(t, "POST", gw.URL+"/v1/messages", `{"model":"x/y","max_tokens":10,"messages":`+hi+`}`); c != 404 {
		t.Fatalf("status %d", c)
	}
	if e := g.Routes()[0]; e.Model != "x/y" || e.Status != 404 || e.Tier != "" {
		t.Errorf("route row %+v", e)
	}
}
