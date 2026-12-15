package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// oldHubStatus is GET /paddock/status as the owner's Hub answered it on
// 2026-12-09 (0.0.6, then 0.0.7: the same fields), names and keys
// replaced: two ChatGPT and two Claude sign-ins made through Paddock,
// each with its two windows; no "run", "own" or "machine".
const oldHubStatus = `{"providers":[
 {"id":"codex","kind":"codex","accounts":[
  {"id":"61ebb159","label":"a@example.com","plan":"plus","removable":true,"key":"k1",
   "windows":{"primary":{"kind":"5h","used_percent":0,"window_minutes":300,"reset_at":"2099-12-09T13:31:50-06:00"},
              "secondary":{"kind":"week","used_percent":9,"window_minutes":10080,"reset_at":"2099-12-10T01:43:22-06:00"}},
   "updated":"2026-12-09T10:08:09.826213-06:00","requests":0,"tokens_in":0,"tokens_out":0},
  {"id":"ed1d1f93","label":"b@example.edu","plan":"sci_plus","removable":true,"key":"k2",
   "windows":{"primary":{"kind":"5h","used_percent":0,"window_minutes":300},
              "secondary":{"kind":"week","used_percent":0,"window_minutes":10080}},
   "requests":0,"tokens_in":0,"tokens_out":0}]},
 {"id":"claude","kind":"claude","accounts":[
  {"id":"a2942ab9","label":"b@example.edu","plan":"team","removable":true,"key":"k3",
   "windows":{"five_hour":{"kind":"5h","used_percent":0,"window_minutes":300},
              "seven_day":{"kind":"week","used_percent":32,"window_minutes":10080,"reset_at":"2099-12-12T09:00:00.407267Z"}},
   "requests":0,"tokens_in":0,"tokens_out":0,
   "caps":{"long_credits":["claude-sonnet-4-6"],"fast":["claude-opus-5-5"],"fast_note":"usage credits, once an owner turns it on"}},
  {"id":"f0c7ac06","label":"c@example.com","plan":"team","removable":true,"key":"k4",
   "windows":{"five_hour":{"kind":"5h","used_percent":36,"window_minutes":300,"reset_at":"2099-12-09T20:49:59.686518Z"},
              "seven_day":{"kind":"week","used_percent":40,"window_minutes":10080,"reset_at":"2099-12-11T13:59:59.686537Z"}},
   "requests":0,"tokens_in":0,"tokens_out":0}]},
 {"id":"antigravity","kind":"antigravity","accounts":null}],
 "groups":[],"cost_usd":0,"cost_cny":0,"cny_per_usd":7.2,"failover":"on",
 "own_logins":[{"provider":"codex","kind":"codex","account":"61ebb159","label":"a@example.com","pooled":false}]}`

// A machine joined to a Hub of an older release draws the windows that
// Hub reports for every account of its pool (5h, then the week).
func TestJoinedOldHubWindows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/paddock/status" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(oldHubStatus))
	}))
	defer srv.Close()
	l := NewLive(LiveOptions{Kind: "hub", Name: "Mac Mini", Gateway: srv.URL, Agentd: srv.URL,
		Link: func() (string, string) { return "lan", "full" }})
	defer l.Close()
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Accounts) != 4 {
		t.Fatalf("%d accounts: %+v", len(w.Accounts), w.Accounts)
	}
	for _, a := range w.Accounts {
		if len(a.Windows) != 2 || a.Windows[0].Kind != "5h" || a.Windows[1].Kind != "week" || a.Category != "subscription" {
			t.Fatalf("%s: windows %+v category %s", a.ID, a.Windows, a.Category)
		}
	}
	if a := w.Accounts[3]; a.Windows[0].UsedPercent != 36 || a.Windows[1].UsedPercent != 40 {
		t.Fatalf("claude windows %+v", a.Windows)
	}
}

// A Hub older than MinHubRelease is said to need updating; one at it, a
// development build and one that does not say are not.
func TestHubTooOldNotice(t *testing.T) {
	SetLanguage("en", false)
	for _, tc := range []struct {
		release string
		old     bool
	}{{"0.0.15", true}, {"0.0.9", true}, {MinHubRelease, false}, {"0.0.22", false}, {"", false}, {"dev", false}} {
		n := hubTooOldNotice("Mini", tc.release)
		if (n != "") != tc.old {
			t.Errorf("%q: notice %q", tc.release, n)
		}
		if tc.old && !strings.Contains(n, MinHubRelease) {
			t.Errorf("%q: %q does not name the oldest supported release", tc.release, n)
		}
	}
}
