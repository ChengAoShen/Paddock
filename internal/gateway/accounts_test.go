package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/providers"
)

func legacyClaudeID(dir string) string {
	sum := sha256.Sum256([]byte("claude:" + dir))
	return hex.EncodeToString(sum[:])[:8]
}

func signInAt(t *testing.T, dir, email string) {
	t.Helper()
	os.MkdirAll(dir, 0o700)
	st := `{"oauthAccount":{"emailAddress":"` + email + `","organizationType":"claude_max","organizationUuid":"org1","accountUuid":"acct-` + email + `"}}`
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(st), 0o600); err != nil {
		t.Fatal(err)
	}
}

// accountsGW is a gateway on a Claude provider reading the default home
// (HOME's) and homes Paddock made, as the owner's Hub has it.
func accountsGW(t *testing.T, homes []string) *Gateway {
	t.Helper()
	return accountsGWOwn(t, homes, map[string]bool{"claude": true})
}

// accountsGWOwn is accountsGW with the own-login setting as given (nil:
// the default, the own login out of the pool).
func accountsGWOwn(t *testing.T, homes []string, own map[string]bool) *Gateway {
	t.Helper()
	f := false
	cfg := &config.Config{Discover: &f, OwnLogins: own, Providers: []config.Provider{{ID: "claude", Kind: "claude", Binary: os.Args[0], Homes: homes}}}
	g, errs := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	return g
}

func accountBy(t *testing.T, g *Gateway, label string) *providers.Account {
	t.Helper()
	for _, a := range g.provider("claude").Accounts() {
		if a.Label == label {
			return a
		}
	}
	t.Fatalf("no account %s", label)
	return nil
}

// The upgrade from ids made of where a sign-in is, on a state shaped
// like the owner's Hub on 2026-12-08: the default home (9f376e79 there)
// signed in as b by now, after a day as someone else; b also signed in
// through Paddock (83725e70, 178 requests); dev@ through Paddock too,
// spent for the week. One account per person after loading, b's history
// merged with the default home's windows but not its rest; another provider's entry and
// an entry nobody claims are kept; loading what was saved again changes
// nothing.
func TestStateMigratesToPeople(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PADDOCK_HOME", filepath.Join(home, "paddock"))
	signInAt(t, home, "b@example.com") // ~/.claude.json: the default home
	made := filepath.Join(home, "paddock", "accounts", "claude", "20261209-010210")
	dev := filepath.Join(home, "paddock", "accounts", "claude", "20261209-005559")
	signInAt(t, made, "b@example.com")
	signInAt(t, dev, "dev@example.com")
	gone := filepath.Join(home, "paddock", "accounts", "claude", "removed")

	week := time.Now().Add(72 * time.Hour)
	saved := map[string]pool.Snapshot{
		"claude/" + legacyClaudeID(""): {Requests: 40, TokensIn: 4000, TokensOut: 400, RestUntil: week, RestWhy: "quota",
			Windows: map[string]pool.Window{"seven_day": {UsedPercent: 100, ResetAt: week}},
			Models:  map[string]pool.ModelUsage{"claude-opus-5-5": {Requests: 40, TokensIn: 4000, TokensOut: 400}}},
		"claude/" + legacyClaudeID(made): {Requests: 178, TokensIn: 17800, TokensOut: 1780,
			Models: map[string]pool.ModelUsage{"claude-opus-5-5": {Requests: 170}, "claude-sonnet-5-5": {Requests: 8}}},
		"claude/" + legacyClaudeID(dev):  {Requests: 3, RestUntil: week, RestWhy: "quota"},
		"claude/" + legacyClaudeID(gone): {Requests: 9},
		"codex/83a3486e":                 {Requests: 30},
	}
	state := filepath.Join(home, "paddock", "state.json")
	b, _ := json.Marshal(saved)
	os.MkdirAll(filepath.Dir(state), 0o700)
	if err := os.WriteFile(state, b, 0o600); err != nil {
		t.Fatal(err)
	}

	g := accountsGW(t, []string{"", made, dev})
	if n := len(g.provider("claude").Accounts()); n != 2 {
		t.Fatalf("%d accounts, want one per person", n)
	}
	if err := g.LoadState(state); err != nil {
		t.Fatal(err)
	}
	check := func(g *Gateway) {
		t.Helper()
		sb := accountBy(t, g, "b@example.com").State.Snapshot()
		if sb.Requests != 218 || sb.TokensIn != 21800 || sb.Models["claude-opus-5-5"].Requests != 210 || sb.Models["claude-sonnet-5-5"].Requests != 8 {
			t.Fatalf("b %+v", sb)
		}
		// the windows read last are shown until the first read replaces
		// them (an upgraded Hub showed none for five minutes); not the rest
		if !sb.RestUntil.IsZero() || len(sb.Windows) != 1 || sb.Windows["seven_day"].UsedPercent != 100 {
			t.Fatalf("b got a home's rest, or not its windows: %+v", sb)
		}
		if sd := accountBy(t, g, "dev@example.com").State.Snapshot(); sd.Requests != 3 {
			t.Fatalf("dev %+v", sd)
		}
	}
	check(g)
	if err := g.SaveState(state); err != nil {
		t.Fatal(err)
	}
	var after map[string]pool.Snapshot
	b, _ = os.ReadFile(state)
	json.Unmarshal(b, &after)
	bID := accountBy(t, g, "b@example.com").ID
	for _, k := range []string{"claude/" + legacyClaudeID(""), "claude/" + legacyClaudeID(made), "claude/" + legacyClaudeID(dev)} {
		if _, ok := after[k]; ok {
			t.Fatalf("legacy entry %s still saved", k)
		}
	}
	if after["claude/"+bID].Requests != 218 || after["codex/83a3486e"].Requests != 30 || after["claude/"+legacyClaudeID(gone)].Requests != 9 {
		t.Fatalf("saved %v", after)
	}

	// Idempotent: loaded again, by a new gateway, the same.
	g2 := accountsGW(t, []string{"", made, dev})
	if err := g2.LoadState(state); err != nil {
		t.Fatal(err)
	}
	check(g2)
	if err := g2.SaveState(state); err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(state)
	if !bytes.Equal(b, b2) {
		t.Fatalf("saving again changed the state:\n%s\n%s", b, b2)
	}
}

// A person who leaves the pool (the default home signed in as someone
// else) keeps what was saved of them, and has it back on returning; the
// status names the own login and the change.
func TestOwnLoginStatusAndSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PADDOCK_HOME", filepath.Join(home, "paddock"))
	signInAt(t, home, "a@example.com")
	made := filepath.Join(home, "paddock", "accounts", "claude", "1")
	signInAt(t, made, "c@example.com")
	state := filepath.Join(home, "paddock", "state.json")
	oldPoll := pollJoined
	pollJoined = func(*Gateway, []providers.Provider) {} // no usage endpoint here
	t.Cleanup(func() { pollJoined = oldPoll })

	g := accountsGW(t, []string{"", made})
	g.LoadState(state)
	a := accountBy(t, g, "a@example.com")
	a.State.Count(7, 7)
	if err := g.SaveState(state); err != nil {
		t.Fatal(err)
	}
	st := g.Snapshot()
	if len(st.OwnLogins) != 1 || st.OwnLogins[0].Label != "a@example.com" || !st.OwnLogins[0].Pooled || st.OwnLogins[0].Was != "" {
		t.Fatalf("own %+v", st.OwnLogins)
	}
	for _, ps := range st.Providers {
		for _, as := range ps.Accounts {
			if as.Own != (as.Label == "a@example.com") {
				t.Fatalf("own flag %+v", as)
			}
		}
	}

	// Signed in as b while Paddock was off.
	signInAt(t, home, "b@example.com")
	g2 := accountsGW(t, []string{"", made})
	if err := g2.LoadState(state); err != nil {
		t.Fatal(err)
	}
	st = g2.Snapshot()
	if ol := st.OwnLogins[0]; ol.Label != "b@example.com" || ol.Was != "a@example.com" || ol.Changed.IsZero() {
		t.Fatalf("own after a change %+v", ol)
	}
	if accountBy(t, g2, "b@example.com").State.Snapshot().Requests != 0 {
		t.Fatal("b got a's history")
	}
	g2.SaveState(state)
	// a signs in again (while it runs): a's history is back.
	signInAt(t, home, "a@example.com")
	g2.rereadAccounts()
	g2.SaveState(state)
	if r := accountBy(t, g2, "a@example.com").State.Snapshot().Requests; r != 1 {
		t.Fatalf("a back with %d requests", r)
	}

	// Kept out of the pool by the setting.
	srv := httptest.NewServer(g2.Handler())
	defer srv.Close()
	settings := filepath.Join(home, "gateway.json")
	old := SettingsPath
	SettingsPath = func() string { return settings }
	t.Cleanup(func() { SettingsPath = old })
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/paddock/accounts/own", bytes.NewBufferString(`{"kind":"claude","pooled":false}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("put own: %v %v", err, resp.Status)
	}
	if c, err := config.Load(settings); err != nil || c.OwnLoginPooled("claude") {
		t.Fatalf("setting not kept: %v %v", c.OwnLogins, err)
	}
	st = g2.Snapshot()
	if st.OwnLogins[0].Pooled || len(g2.provider("claude").Accounts()) != 1 {
		t.Fatalf("own kept out: %+v %d", st.OwnLogins, len(g2.provider("claude").Accounts()))
	}
	g2.SaveState(state)

	// Started again with it kept out, then put back: its history is back
	// at once.
	cfg := &config.Config{Discover: new(bool), OwnLogins: map[string]bool{"claude": false},
		Providers: []config.Provider{{ID: "claude", Kind: "claude", Binary: os.Args[0], Homes: []string{"", made}}}}
	g3, _ := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := g3.LoadState(state); err != nil {
		t.Fatal(err)
	}
	if n := len(g3.provider("claude").Accounts()); n != 1 {
		t.Fatalf("kept out at start: %d accounts", n)
	}
	srv3 := httptest.NewServer(g3.Handler())
	defer srv3.Close()
	req, _ = http.NewRequest(http.MethodPut, srv3.URL+"/paddock/accounts/own", bytes.NewBufferString(`{"kind":"claude","pooled":true}`))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("put own back: %v", err)
	}
	if r := accountBy(t, g3, "a@example.com").State.Snapshot().Requests; r != 1 {
		t.Fatalf("put back with %d requests", r)
	}
}

// By default the pool holds only the sign-ins made for it: the own login
// is named in the status but serves nothing, so a /login in the agent's
// own program changes nothing in the pool; the same person signed in
// through Paddock is in the pool all the same.
func TestOwnLoginOutByDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PADDOCK_HOME", filepath.Join(home, "paddock"))
	signInAt(t, home, "a@example.com")
	made := filepath.Join(home, "paddock", "accounts", "claude", "1")
	signInAt(t, made, "c@example.com")

	g := accountsGWOwn(t, []string{"", made}, nil)
	accs := g.provider("claude").Accounts()
	if len(accs) != 1 || accs[0].Label != "c@example.com" {
		t.Fatalf("pool %+v, want only the sign-in made for it", accs)
	}
	st := g.Snapshot()
	if len(st.OwnLogins) != 1 || st.OwnLogins[0].Label != "a@example.com" || st.OwnLogins[0].Pooled {
		t.Fatalf("own %+v", st.OwnLogins)
	}

	made2 := filepath.Join(home, "paddock", "accounts", "claude", "2")
	signInAt(t, made2, "a@example.com")
	g = accountsGWOwn(t, []string{"", made, made2}, nil)
	if n := len(g.provider("claude").Accounts()); n != 2 {
		t.Fatalf("%d accounts, want a and c through Paddock's own sign-ins", n)
	}
}

// An own sign-in put in the pool has its usage read at once: its windows
// show now, not at the next poll five minutes on. Kept out, nothing is read.
func TestOwnLoginJoinPollsUsage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PADDOCK_HOME", filepath.Join(home, "paddock"))
	signInAt(t, home, "a@example.com")
	settings := filepath.Join(home, "gateway.json")
	old := SettingsPath
	SettingsPath = func() string { return settings }
	t.Cleanup(func() { SettingsPath = old })
	var polled []string
	oldPoll := pollJoined
	pollJoined = func(g *Gateway, ps []providers.Provider) {
		for _, p := range ps {
			polled = append(polled, p.ID())
		}
	}
	t.Cleanup(func() { pollJoined = oldPoll })
	cfg := &config.Config{Discover: new(bool), OwnLogins: map[string]bool{"claude": false},
		Providers: []config.Provider{{ID: "claude", Kind: "claude", Binary: os.Args[0], Homes: []string{""}}}}
	g, _ := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	put := func(body string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/paddock/accounts/own", bytes.NewBufferString(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("put %s: %v %v", body, err, resp)
		}
		resp.Body.Close()
	}
	put(`{"kind":"claude","pooled":false}`)
	if len(polled) != 0 {
		t.Fatalf("kept out, polled %v", polled)
	}
	put(`{"kind":"claude","pooled":true}`)
	if len(polled) != 1 || polled[0] != "claude" {
		t.Fatalf("joined, polled %v", polled)
	}
}
