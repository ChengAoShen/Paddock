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
)

// prefsGW is a gateway of two keyed providers, a (three keys) and b (one),
// with a group trying a's model before b's, its settings kept at a temp
// gateway.json; put sends PUT /paddock/settings.
func prefsGW(t *testing.T) (*Gateway, func(string) int, string) {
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
		Groups: []config.Group{{ID: "g", Strategy: "order", Models: []string{"a/m", "b/n"}}},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	put := func(body string) int {
		req, _ := http.NewRequest("PUT", s.URL+"/paddock/settings", strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	return g, put, path
}

func tryOrder(t *testing.T, g *Gateway) (seats []string, res TryResult) {
	t.Helper()
	res, err := g.TryForHarness(t.Context(), "group/g", "", []byte(Shapes["tools"]))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.Seats {
		seats = append(seats, s.Provider+"/"+s.AccountID)
	}
	return seats, res
}

func same(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

// A paused account gets no seat, the dry run says why it was skipped, and
// the setting is kept in gateway.json.
func TestAccountPaused(t *testing.T) {
	g, put, path := prefsGW(t)
	if c := put(`{"account":"a/key1","prefs":{"paused":true}}`); c != 200 {
		t.Fatalf("status %d", c)
	}
	seats, res := tryOrder(t, g)
	if !same(seats, []string{"a/key2", "a/key3", "b/key1"}) {
		t.Fatalf("seats %v", seats)
	}
	var why string
	for _, s := range res.Skipped {
		if s.Provider == "a" && s.AccountID == "key1" {
			why = s.Skip
		}
	}
	if why != SkipPaused || !res.NoSticky {
		t.Fatalf("skip %q, no_sticky %v: %+v", why, res.NoSticky, res.Skipped)
	}
	b, _ := os.ReadFile(path)
	var file struct {
		Accounts map[string]config.AccountPrefs
	}
	if json.Unmarshal(b, &file) != nil || !file.Accounts["a/key1"].Paused {
		t.Fatalf("gateway.json %s", b)
	}
	// Resumed (zero prefs), the entry goes and the seat comes back.
	if c := put(`{"account":"a/key1","prefs":{}}`); c != 200 {
		t.Fatalf("resume %d", c)
	}
	if seats, _ := tryOrder(t, g); !same(seats, []string{"a/key1", "a/key2", "a/key3", "b/key1"}) {
		t.Fatalf("after resume %v", seats)
	}
}

// A conversation stuck to an account leaves it once it is paused:
// stickiness only picks among the seats plan kept.
func TestPausedBreaksStickiness(t *testing.T) {
	g, put, _ := prefsGW(t)
	targets := g.Resolve(t.Context(), "group/g")
	var key1 = targets[0].Provider.Accounts()[0]
	g.sticky.set("conv", targets[0], key1, "", "")
	in := &inbound{model: "group/g", stick: "conv"}
	if p := g.plan(in, targets, 0); !p.stuck || p.ordered[0].a.ID != "key1" {
		t.Fatalf("not stuck first: %v", p.ordered[0].a.ID)
	}
	put(`{"account":"a/key1","prefs":{"paused":true}}`)
	p := g.plan(in, targets, 0)
	if p.stuck || p.ordered[0].a.ID == "key1" && p.ordered[0].t.Provider.ID() == "a" {
		t.Fatalf("still on the paused account: stuck=%v first=%s", p.stuck, p.ordered[0].a.ID)
	}
}

// Priority reorders accounts within their target only: a's "last" key
// goes after a's others but still before b's model, whose place the group
// sets.
func TestAccountPriority(t *testing.T) {
	g, put, _ := prefsGW(t)
	put(`{"account":"a/key1","prefs":{"priority":"last"}}`)
	put(`{"account":"a/key3","prefs":{"priority":"first"}}`)
	put(`{"account":"b/key1","prefs":{"priority":"first"}}`)
	if seats, _ := tryOrder(t, g); !same(seats, []string{"a/key3", "a/key2", "a/key1", "b/key1"}) {
		t.Fatalf("seats %v", seats)
	}
}

// A pause for a while (magpie's OffUntil) keeps the account out until its
// time, says until when, and is over by itself once the time has passed.
func TestTimedPause(t *testing.T) {
	g, put, _ := prefsGW(t)
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if c := put(`{"account":"a/key1","prefs":{"paused":true,"paused_until":"` + until + `"}}`); c != 200 {
		t.Fatalf("status %d", c)
	}
	if seats, _ := tryOrder(t, g); !same(seats, []string{"a/key2", "a/key3", "b/key1"}) {
		t.Fatalf("paused for an hour, still served: %v", seats)
	}
	var st AccountStatus
	for _, p := range g.Snapshot().Providers {
		for _, a := range p.Accounts {
			if p.ID == "a" && a.ID == "key1" {
				st = a
			}
		}
	}
	if !st.Paused || st.PausedUntil.IsZero() {
		t.Fatalf("status paused=%v until=%v", st.Paused, st.PausedUntil)
	}
	for _, a := range []string{"a/key2", "a/key3", "b/key1"} {
		put(`{"account":"` + a + `","prefs":{"paused":true}}`)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"group/g","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`))
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "a/key1 (until ") {
		t.Fatalf("the refusal doesn't say until when: %d %s", rec.Code, rec.Body.String())
	}
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	put(`{"account":"a/key1","prefs":{"paused":true,"paused_until":"` + past + `"}}`)
	if seats, _ := tryOrder(t, g); !same(seats, []string{"a/key1"}) {
		t.Fatalf("a pause whose time passed still holds: %v", seats)
	}
}

// Every account paused: the dry run says so, not that nothing serves it.
func TestAllPaused(t *testing.T) {
	g, put, _ := prefsGW(t)
	for _, a := range []string{"a/key1", "a/key2", "a/key3", "b/key1"} {
		put(`{"account":"` + a + `","prefs":{"paused":true}}`)
	}
	if _, res := tryOrder(t, g); res.Nothing != "every account for it is paused" {
		t.Fatalf("nothing %q", res.Nothing)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"group/g","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`))
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "is paused (a/key1, a/key2, a/key3, b/key1)") {
		t.Fatalf("live refusal: %d %s", rec.Code, rec.Body.String())
	}

}

// Bad settings are refused; an unknown account is not found.
func TestAccountPrefsValidation(t *testing.T) {
	_, put, _ := prefsGW(t)
	for body, want := range map[string]int{
		`{"account":"a/key1","prefs":{"priority":"top"}}`:      400,
		`{"account":"a/key1","prefs":{"renews":"26 Dec"}}`:     400,
		`{"account":"a/nope","prefs":{"paused":true}}`:         404,
		`{"account":"a/key1","prefs":{"renews":"2026-12-26"}}`: 200,
	} {
		if c := put(body); c != want {
			t.Errorf("%s: %d, want %d", body, c, want)
		}
	}
}

func TestRemoveProviderDropsAccountPrefs(t *testing.T) {
	g, put, path := prefsGW(t)
	for _, id := range []string{"a/key1", "b/key1"} {
		if code := put(`{"account":"` + id + `","prefs":{"paused":true}}`); code != http.StatusOK {
			t.Fatal(code)
		}
	}
	g.keyed["a"] = true
	req := httptest.NewRequest(http.MethodDelete, "/paddock/providers/a", nil)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		Accounts map[string]config.AccountPrefs
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Accounts) != 1 || !saved.Accounts["b/key1"].Paused || g.prefsOf("a", "key1").Paused {
		t.Fatalf("saved prefs = %+v, live prefs = %+v", saved.Accounts, g.cloneAccountPrefs())
	}
}
