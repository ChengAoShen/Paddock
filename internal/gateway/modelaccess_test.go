package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/pool"
)

const askMythos = `{"model":"claude/claude-mythos-5-2","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"hi"}]}`

// Of three accounts one has Mythos: every request for it goes there, those
// for Opus go to all.
func TestModelGoesToAccountsThatHaveIt(t *testing.T) {
	general := claudeHomePlan(t, "old@example.com", "team", "claude-opus-5-5")
	has := claudeHomePlan(t, "has@example.com", "team", "claude-opus-5-6", "claude-mythos-5-2")
	fresh := claudeHome(t, "fresh@example.com") // no catalog yet
	gw, g := claudeGWMode(t, "print", general, fresh, has)
	for range 4 {
		if code, body := post(t, gw.URL+"/v1/messages", askMythos); code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		if l := g.Routes(); l[0].Account != "has@example.com" {
			t.Fatalf("Mythos went to %s", l[0].Account)
		}
	}
	for _, m := range []string{"claude-opus-5-6", "claude-sonnet-5-6"} { // not in the old catalog, yet every plan's
		for _, tg := range g.Resolve(t.Context(), "claude/"+m) {
			if n := len(lackingModel(tg)); n != 0 {
				t.Errorf("%s kept from %d accounts", m, n)
			}
		}
	}
	// the one that has it paused or out: said as that, not tried elsewhere
	for _, a := range g.provs()[0].Accounts() {
		if a.Label == "has@example.com" {
			a.State.Refuse(pool.FailQuota, pool.Refusal{Reset: time.Now().Add(3 * time.Hour)})
		}
	}
	if code, body := post(t, gw.URL+"/v1/messages", askMythos); code == 200 || strings.Contains(body, NoAccount) {
		t.Fatalf("%d %s", code, body)
	}
}

// Nothing says who has it: they are asked in turn, the refusal kept, and
// with none left the answer says so.
func TestModelRefusedIsRemembered(t *testing.T) {
	a, b := claudeHome(t, "a@example.com"), claudeHome(t, "b@example.com")
	no := func(h string) {
		if err := os.WriteFile(filepath.Join(h, ".fake-no-mythos"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	no(a)
	gw, g := claudeGWMode(t, "print", a, b)
	for i := range 3 {
		code, body := post(t, gw.URL+"/v1/messages", askMythos)
		if code != 200 || g.Routes()[0].Account != "b@example.com" {
			t.Fatalf("%d: %d %s %+v", i, code, body, g.Routes()[0])
		}
	}
	for _, x := range g.provs()[0].Accounts() {
		if s := x.State.Snapshot(); s.RestWhy != "" {
			t.Errorf("%s rests: %s", x.Label, s.RestWhy)
		}
	}
	no(b)
	if code, body := post(t, gw.URL+"/v1/messages", askMythos); code == 200 || !strings.Contains(body, NoAccount) {
		t.Fatalf("%d %s", code, body)
	}
}
