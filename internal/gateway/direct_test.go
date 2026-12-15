package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/pool"
)

// A direct session's account is chosen among one vendor's accounts only:
// 先用 before the rest, 最后用 after, one run out (told by agentd) not at
// all until it is back, and with every one out the pick says when the
// first is back.
func TestDirectPickOrdersOneVendor(t *testing.T) {
	g, put, _ := prefsGW(t)
	if c := put(`{"account":"a/key3","prefs":{"priority":"first"}}`); c != 200 {
		t.Fatalf("status %d", c)
	}
	if c := put(`{"account":"a/key1","prefs":{"priority":"last"}}`); c != 200 {
		t.Fatalf("status %d", c)
	}
	s := httptest.NewServer(g.Handler())
	defer s.Close()
	until := pool.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	resp, err := s.Client().Post(s.URL+"/paddock/direct/spent", "application/json",
		strings.NewReader(`{"kind":"anthropic","account":"a/key2","until":"`+until.Format(time.RFC3339)+`"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("spent: %v %v", err, resp)
	}
	d := g.DirectPick("anthropic", "m", nil)
	var keys []string
	for _, a := range d.Accounts {
		keys = append(keys, a.Key())
	}
	if d.Next != "a/key3" {
		t.Fatalf("next %q (%v)", d.Next, keys)
	}
	last := d.Accounts[len(d.Accounts)-1]
	if last.Key() != "a/key2" || last.Usable || last.Why != "quota" || !last.Until.Equal(until) {
		t.Fatalf("the spent account: %+v", last)
	}
	for i, a := range d.Accounts[:len(d.Accounts)-1] {
		if !a.Usable {
			t.Fatalf("%d not usable: %+v", i, a)
		}
	}
	if k := d.Accounts[len(d.Accounts)-2].Key(); k != "a/key1" {
		t.Fatalf("最后用 should be the last usable: %v", keys)
	}
	// the other vendor's accounts are never candidates
	for _, a := range d.Accounts {
		if a.Provider != "a" && a.Provider != "b" {
			t.Fatalf("foreign %v", a)
		}
	}
	// all out: none next, and when the first is back
	for _, k := range []string{"a/key1", "a/key3", "b/key1"} {
		g.directFindSpend(t, k, until.Add(time.Hour))
	}
	d = g.DirectPick("anthropic", "m", nil)
	if d.Next != "" || !d.Until.Equal(until) {
		t.Fatalf("all out: next %q until %v", d.Next, d.Until)
	}
	// avoid: the account a session just left is not taken again
	g2, _, _ := prefsGW(t)
	d = g2.DirectPick("anthropic", "m", []string{"a/key1"})
	if d.Next == "a/key1" || d.Next == "" {
		t.Fatalf("avoid: %q", d.Next)
	}
}

func (g *Gateway) directFindSpend(t *testing.T, key string, until time.Time) {
	t.Helper()
	_, a := g.directFind("anthropic", key, "")
	if a == nil {
		t.Fatalf("no %s", key)
	}
	a.State.Fail(pool.FailQuota, until)
}

// What a program tells of its windows is kept only when the vendor's
// usage endpoint has told nothing fresh.
func TestDirectObservedIsTheFallback(t *testing.T) {
	g, _, _ := prefsGW(t)
	_, a := g.directFind("anthropic", "a/key1", "")
	reset := pool.Now().Add(3 * time.Hour)
	if !g.observe(a, []ObservedWindow{{Name: "five_hour", Minutes: 300, UsedPercent: 40, ResetsAt: reset}}) {
		t.Fatal("not kept with no reading")
	}
	if used, _ := a.State.UsedFor(""); used != 40 {
		t.Fatalf("used %v", used)
	}
	a.State.SetWindow("five_hour", pool.Window{Kind: "5h", Minutes: 300, UsedPercent: 10, ResetAt: reset})
	if g.observe(a, []ObservedWindow{{Name: "five_hour", Minutes: 300, UsedPercent: 90}}) {
		t.Fatal("kept over a fresh reading")
	}
	if used, _ := a.State.UsedFor(""); used != 10 {
		t.Fatalf("used %v", used)
	}
}
