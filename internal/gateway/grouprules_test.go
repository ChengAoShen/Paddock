package gateway

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/pricing"
)

// rulesGW is a gateway of two keyed providers, a (model m, three keys,
// dear) and b (model n, one key, cheap), with group g as given, kept at a
// temp gateway.json; put saves a group through PUT /paddock/groups/{id}.
func rulesGW(t *testing.T, gr config.Group) (*Gateway, func(id, body string) (int, string), string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gateway.json")
	old := SettingsPath
	SettingsPath = func() string { return path }
	t.Cleanup(func() { SettingsPath = old })
	f := false
	g, errs := New(&config.Config{Discover: &f,
		Providers: []config.Provider{
			{ID: "a", Kind: "anthropic", BaseURL: "http://x", Keys: []string{"k1", "k2", "k3"}, Models: []string{"m"}},
			{ID: "b", Kind: "anthropic", BaseURL: "http://y", Keys: []string{"k4"}, Models: []string{"n"}},
		},
		Prices: map[string]pricing.Price{"m": {Input: 10, Output: 50}, "n": {Input: 1, Output: 2}},
		Groups: []config.Group{gr},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	put := func(id, body string) (int, string) {
		req, _ := http.NewRequest("PUT", s.URL+"/paddock/groups/"+id, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	return g, put, path
}

func tryAs(t *testing.T, g *Gateway, model, role string) ([]string, TryResult) {
	t.Helper()
	res, err := g.TryAs(t.Context(), model, "", role, []byte(Shapes["tools"]))
	if err != nil {
		t.Fatal(err)
	}
	var seats []string
	for _, s := range res.Seats {
		seats = append(seats, s.Provider+"/"+s.AccountID)
	}
	return seats, res
}

func skipOf(res TryResult, provider, account string) string {
	for _, s := range res.Skipped {
		if s.Provider == provider && s.AccountID == account {
			return s.Skip
		}
	}
	return ""
}

func acctOf(g *Gateway, provider, account string) *pool.State {
	for _, a := range g.provider(provider).Accounts() {
		if a.ID == account {
			return &a.State
		}
	}
	return nil
}

// Candidates as model + account: only the accounts listed serve their
// model in this group, in the order listed; the others are skipped with
// a reason the dry run names.
func TestGroupSeatsAreModelAndAccount(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Strategy: "order", Models: []string{"a/m", "b/n"},
		Seats: []config.GroupSeat{{Ref: "a/m", Account: "key2"}, {Ref: "b/n"}, {Ref: "a/m", Account: "key1"}}})
	seats, res := tryAs(t, g, "group/g", "")
	if !same(seats, []string{"a/key2", "b/key1", "a/key1"}) {
		t.Fatalf("seats %v", seats)
	}
	if why := skipOf(res, "a", "key3"); why != SkipNotListed {
		t.Fatalf("key3 skip %q", why)
	}
	if res.Rules == nil || !res.Rules.Listed || res.Rules.Group != "g" {
		t.Fatalf("rules %+v", res.Rules)
	}
}

// Saving a group with seats checks the accounts and keeps Models the
// seats' refs.
func TestPutGroupSeats(t *testing.T) {
	g, put, _ := rulesGW(t, config.Group{ID: "g", Models: []string{"a/m"}})
	if c, b := put("h", `{"seats":[{"ref":"a/m","account":"nope"}]}`); c != 400 {
		t.Fatalf("unknown account: %d %s", c, b)
	}
	if c, b := put("h", `{"seats":[{"ref":"b/n","account":"key1"},{"ref":"a/m"}],"switch_below":15,"switch_after":3}`); c != 200 {
		t.Fatalf("save: %d %s", c, b)
	}
	h, _ := g.configured("h")
	if !same(h.Models, []string{"b/n", "a/m"}) || h.SwitchBelow != 15 || h.SwitchAfter != 3 {
		t.Fatalf("saved %+v", h)
	}
	if c, _ := put("h", `{"models":["a/m"],"switch_below":100}`); c != 400 {
		t.Fatalf("switch_below 100 accepted")
	}
}

// Less allowance left than the group's threshold: the account goes behind
// the group's others and the dry run says why.
func TestGroupSwitchBelow(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Strategy: "order", Models: []string{"a/m", "b/n"}, SwitchBelow: 20})
	acctOf(g, "a", "key1").SetWindow("5h", pool.Window{UsedPercent: 85, Minutes: 300, ResetAt: pool.Now().Add(time.Hour)})
	seats, res := tryAs(t, g, "group/g", "")
	if !same(seats, []string{"a/key2", "a/key3", "b/key1", "a/key1"}) {
		t.Fatalf("seats %v", seats)
	}
	if last := res.Seats[3]; last.Moved != MovedLow {
		t.Fatalf("moved %q", last.Moved)
	}
	if res.Rules == nil || res.Rules.SwitchBelow != 20 {
		t.Fatalf("rules %+v", res.Rules)
	}
	// 85 % used with a threshold of 10 % left: it stays first.
	g.gmu.Lock()
	gr := g.groups["g"]
	gr.SwitchBelow = 10
	g.groups["g"] = gr
	g.gmu.Unlock()
	if seats, _ := tryAs(t, g, "group/g", ""); seats[0] != "a/key1" {
		t.Fatalf("seats %v", seats)
	}
}

// N errors in a row: the account goes behind the others once its rest is
// over, and a conversation stuck to it moves on.
func TestGroupSwitchAfterErrors(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Strategy: "order", Models: []string{"a/m", "b/n"}, SwitchAfter: 2})
	now := time.Now()
	old := pool.Now
	pool.Now = func() time.Time { return now }
	t.Cleanup(func() { pool.Now = old })
	st := acctOf(g, "a", "key1")
	st.Fail(pool.FailServer, time.Time{})
	st.Fail(pool.FailServer, time.Time{})
	now = now.Add(5 * time.Minute) // rested, not yet forgotten
	seats, res := tryAs(t, g, "group/g", "")
	if !same(seats, []string{"a/key2", "a/key3", "b/key1", "a/key1"}) {
		t.Fatalf("seats %v", seats)
	}
	if s := res.Seats[3]; s.Moved != MovedErrors || s.Errors != 2 {
		t.Fatalf("moved %q errors %d", s.Moved, s.Errors)
	}
	targets := g.Resolve(t.Context(), "group/g")
	g.sticky.set("conv", targets[0], targets[0].Provider.Accounts()[0], "", "")
	if p := g.plan(&inbound{model: "group/g", stick: "conv"}, targets, 0); p.stuck || p.ordered[0].a.ID == "key1" {
		t.Fatalf("still stuck to the account the group moves on from")
	}
	// It serves again: the count is gone.
	st.Succeed()
	if seats, _ := tryAs(t, g, "group/g", ""); seats[0] != "a/key1" {
		t.Fatalf("after success %v", seats)
	}
}

// Cheapest: the cheaper model first though listed second.
func TestGroupCheapest(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Strategy: "cheap", Models: []string{"a/m", "b/n"}})
	seats, res := tryAs(t, g, "group/g", "")
	if seats[0] != "b/key1" || res.Strategy != pool.Cheapest {
		t.Fatalf("seats %v strategy %s", seats, res.Strategy)
	}
	if res.Seats[0].Price <= 0 || res.Seats[0].Price >= res.Seats[1].Price {
		t.Fatalf("prices %v %v", res.Seats[0].Price, res.Seats[1].Price)
	}
}

// Default for whom: group/auto asked by a lead goes to the lead's group,
// a title request to the titles group; a model asked by name is kept.
// One group at most is the default for each role.
func TestGroupDefaultFor(t *testing.T) {
	g, put, _ := rulesGW(t, config.Group{ID: "lead-g", Models: []string{"a/m"}, DefaultFor: []string{"lead"}})
	if c, b := put("small", `{"models":["b/n"],"default_for":["titles"]}`); c != 200 {
		t.Fatalf("save: %d %s", c, b)
	}
	_, res := tryAs(t, g, "group/auto", "lead")
	if res.Defaulted != "lead" || res.DefaultGroup != "lead-g" || res.RoutedAs != "group/lead-g" {
		t.Fatalf("lead: %+v", res)
	}
	_, res = tryAs(t, g, "group/auto", "titles")
	if res.DefaultGroup != "small" {
		t.Fatalf("titles: %+v", res)
	}
	if _, res = tryAs(t, g, "group/auto", "teammates"); res.Defaulted != "" {
		t.Fatalf("teammates has no default: %+v", res)
	}
	if _, res = tryAs(t, g, "a/m", "lead"); res.Defaulted != "" || res.RoutedAs != "a/m" {
		t.Fatalf("named model changed: %+v", res)
	}
	// small takes lead over: lead-g is no longer the lead's default.
	if c, b := put("small", `{"models":["b/n"],"default_for":["titles","lead"]}`); c != 200 {
		t.Fatalf("save: %d %s", c, b)
	}
	if lg, _ := g.configured("lead-g"); len(lg.DefaultFor) != 0 {
		t.Fatalf("lead-g still default for %v", lg.DefaultFor)
	}
	if c, _ := put("small", `{"models":["b/n"],"default_for":["boss"]}`); c != 400 {
		t.Fatal("unknown role accepted")
	}
}

// A live request for an all-paused group is refused naming the group and
// the paused accounts; with candidates listed, only those count. The
// team's lead asking group/auto reaches the lead's group the same way.
func TestAllPausedGroupLiveRefusal(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Models: []string{"a/m"}, DefaultFor: []string{"lead"},
		Seats: []config.GroupSeat{{Ref: "a/m", Account: "key1"}, {Ref: "a/m", Account: "key2"}}})
	g.cfg.Accounts = map[string]config.AccountPrefs{"a/key1": {Paused: true}, "a/key2": {Paused: true}}
	g.SetRoleOf(func(s string) string {
		if s == "lead-session" {
			return "lead"
		}
		return ""
	})
	for _, c := range []struct{ model, session string }{{"group/g", ""}, {"group/auto", "lead-session"}} {
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"`+c.model+`","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`))
		if c.session != "" {
			req.Header.Set("x-paddock-session", c.session)
		}
		rec := httptest.NewRecorder()
		g.Handler().ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(body, "every account for group/g is paused (a/key1, a/key2)") ||
			!strings.Contains(body, "Quotas page") {
			t.Fatalf("%s: %d %s", c.model, rec.Code, body)
		}
	}
	_, res := tryAs(t, g, "group/g", "")
	if !same(res.Paused, []string{"a/key1", "a/key2"}) || res.Nothing == "" {
		t.Fatalf("dry run %+v", res)
	}
}

// A removed account leaves no candidate behind in gateway.json.
func TestRemovedAccountLeavesGroups(t *testing.T) {
	g, put, path := rulesGW(t, config.Group{ID: "g", Models: []string{"a/m"}})
	if c, b := put("g", `{"seats":[{"ref":"a/m","account":"key1"},{"ref":"a/m","account":"key2"},{"ref":"b/n","account":"key1"}]}`); c != 200 {
		t.Fatalf("save: %d %s", c, b)
	}
	settingsFileMu.Lock()
	err := g.dropSeatsOf("a", "key1")
	settingsFileMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	saved := func() config.Group {
		var file struct{ Groups []config.Group }
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &file); err != nil || len(file.Groups) != 1 {
			t.Fatalf("gateway.json %s", b)
		}
		return file.Groups[0]
	}
	if gr := saved(); len(gr.Seats) != 2 || gr.Seats[0] != (config.GroupSeat{Ref: "a/m", Account: "key2"}) {
		t.Fatalf("after key1: %+v", gr.Seats)
	}
	// The whole provider goes (DELETE /paddock/providers/b).
	g.keyed["b"] = true
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/paddock/providers/b", nil))
	if rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	gr := saved()
	if strings.Contains(mustJSON(gr.Seats), `"b/n","account"`) {
		t.Fatalf("b's account left: %+v", gr.Seats)
	}
	if live, _ := g.configured("g"); mustJSON(live.Seats) != mustJSON(gr.Seats) {
		t.Fatalf("live %+v, saved %+v", live.Seats, gr.Seats)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A model whose only listed account is removed leaves the group: it does
// not widen to the model's other accounts, which the person kept off it.
func TestRemovedAccountDoesNotWidenGroup(t *testing.T) {
	g, put, _ := rulesGW(t, config.Group{ID: "g", Models: []string{"a/m"}})
	if c, b := put("g", `{"strategy":"order","seats":[{"ref":"a/m","account":"key1"},{"ref":"b/n"}]}`); c != 200 {
		t.Fatalf("save: %d %s", c, b)
	}
	settingsFileMu.Lock()
	err := g.dropSeatsOf("a", "key1")
	settingsFileMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	gr, _ := g.configured("g")
	if !same(gr.Models, []string{"b/n"}) || gr.Seats != nil {
		t.Fatalf("after key1: models %v seats %+v", gr.Models, gr.Seats)
	}
	seats, _ := tryAs(t, g, "group/g", "")
	if !same(seats, []string{"b/key1"}) {
		t.Fatalf("seats %v: another account of a/m serves the group", seats)
	}
}

// When every member is past the group's threshold, a conversation keeps
// its account (and its prompt cache): there is nowhere better to move on to.
func TestGroupSwitchStaysStuckWhenAllMoved(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Strategy: "order", Models: []string{"a/m", "b/n"}, SwitchBelow: 20})
	for _, k := range [][2]string{{"a", "key1"}, {"a", "key2"}, {"a", "key3"}, {"b", "key1"}} {
		acctOf(g, k[0], k[1]).SetWindow("5h", pool.Window{UsedPercent: 85, Minutes: 300, ResetAt: pool.Now().Add(time.Hour)})
	}
	targets := g.Resolve(t.Context(), "group/g")
	var bt Target
	for _, x := range targets {
		if x.Provider.ID() == "b" {
			bt = x
		}
	}
	g.sticky.set("conv", bt, bt.Provider.Accounts()[0], "", "")
	p := g.plan(&inbound{model: "group/g", stick: "conv"}, targets, 0)
	if !p.stuck || p.ordered[0].t.Provider.ID() != "b" {
		t.Fatalf("moved off its account though every member is low: stuck %v first %s", p.stuck, p.ordered[0].t.String())
	}
}

// The team layer is asked who the caller is only for group/auto, not on
// every request.
func TestRoleAskedOnlyForAuto(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Models: []string{"a/m"}})
	g.cfg.Accounts = map[string]config.AccountPrefs{"a/key1": {Paused: true}, "a/key2": {Paused: true}, "a/key3": {Paused: true}}
	asked := 0
	g.SetRoleOf(func(string) string { asked++; return "" })
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"a/m","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`))
	req.Header.Set("x-paddock-session", "s1")
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if asked != 0 {
		t.Fatalf("role asked %d times for a model named outright", asked)
	}
}
