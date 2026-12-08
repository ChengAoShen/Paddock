package client

import (
	"strings"
	"testing"
	"time"
)

func TestAccountSwitches(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	// newest first, as the gateway serves it
	routes := []gwRoute{
		{Time: at(9), Session: "s1", Provider: "codex", Account: "b@x", Status: 200, Reason: "failover: 1 earlier tries failed"},
		{Time: at(8), Session: "s2", Provider: "claude", Account: "c@x", Status: 200},
		{Time: at(5), Session: "s1", Provider: "codex", Account: "a@x", Status: 429},
		{Time: at(2), Session: "s1", Provider: "codex", Account: "a@x", Status: 200},
		{Time: at(1), Session: "s1", Provider: "codex", Account: "a@x", Status: 200},
	}
	items := []Item{{ID: "i1", Kind: "user", Time: at(0)}, {ID: "i2", Kind: "agent", Time: at(3)}, {ID: "i3", Kind: "agent", Time: at(10)}}
	acct, out := accountSwitches(routes, "s1", items)
	if acct != "codex · b@x" {
		t.Fatalf("account %q", acct)
	}
	if len(out) != 4 || out[2].Kind != "notice" || !strings.Contains(out[2].Text, "a@x → codex · b@x") || !strings.Contains(out[2].Text, "failover") {
		t.Fatalf("items %+v", out)
	}
	routes[0].Tier = "heavy"
	if acct, out2 := accountSwitches(routes, "s1", items); acct != "codex · b@x · Heavy tier" || len(out2) != len(out) {
		t.Fatalf("tiered account %q", acct)
	}
	if acct, out := accountSwitches(routes, "s9", items); acct != "" || len(out) != 3 {
		t.Fatalf("unknown session: %q %d", acct, len(out))
	}
	// A request passed through on the agent's own sign-in names that,
	// not "anthropic".
	own := []gwRoute{{Time: at(4), Session: "s3", Provider: "anthropic", Account: "your own sign-in", Own: true, Status: 200}}
	if acct, _ := accountSwitches(own, "s3", items); acct != ownSignIn {
		t.Fatalf("own sign-in: %q", acct)
	}
	if e := routeEntries(own); e[0].Account != ownSignIn {
		t.Fatalf("routing log: %+v", e[0])
	}
}
