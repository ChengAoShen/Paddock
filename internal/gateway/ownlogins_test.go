package gateway

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/providers"
	"paddock/internal/providers/providertest"
)

// geminiSignIn writes Gemini CLI's own sign-in in home (fake tokens).
func geminiSignIn(t *testing.T, home, email, refresh string) {
	t.Helper()
	dir := filepath.Join(home, ".gemini")
	os.MkdirAll(dir, 0o700)
	if err := os.WriteFile(filepath.Join(dir, "oauth_creds.json"), []byte(`{"access_token":"a","refresh_token":"`+refresh+`","expiry_date":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "google_accounts.json"), []byte(`{"active":"`+email+`"}`), 0o600)
}

func ownOf(st Status, kind string) (OwnLogin, bool) {
	for _, o := range st.OwnLogins {
		if o.Kind == kind {
			return o, true
		}
	}
	return OwnLogin{}, false
}

// Gemini CLI's and Grok Build's own sign-ins, as discovery finds them, are
// own logins like Claude Code's: named in the status, in the pool unless
// kept out (one list of accounts since 0.0.22); kept out, a request for their models told so (and sent nowhere),
// the setting kept, and a change of person there noted.
func TestOtherProgramsOwnLogins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PADDOCK_HOME", filepath.Join(home, "paddock"))
	grokHome := filepath.Join(home, ".grok")
	t.Setenv("GROK_HOME", grokHome)
	os.MkdirAll(grokHome, 0o700)
	os.WriteFile(filepath.Join(grokHome, "auth.json"), []byte(`{"https://auth.x.ai":{"key":"k","email":"x@x.com","expires_at":"2100-01-01T00:00:00Z"}}`), 0o600)
	geminiSignIn(t, home, "g@gmail.com", "rt-g")
	fake := providertest.NewGoogle(t)
	oldBase, oldTok, oldMan := providers.GoogleBaseOverride, providers.GoogleTokenURL, providers.AgyManifestURL
	providers.GoogleBaseOverride, providers.GoogleTokenURL, providers.AgyManifestURL = fake.URL, fake.URL+"/token", fake.URL+"/manifest"
	t.Cleanup(func() {
		providers.GoogleBaseOverride, providers.GoogleTokenURL, providers.AgyManifestURL = oldBase, oldTok, oldMan
	})
	settings := settingsAt(t, home, "")

	newG := func(own map[string]bool) *Gateway {
		cfg := &config.Config{Discover: new(bool), OwnLogins: own, Providers: []config.Provider{
			{ID: "gemini-cli", Kind: "gemini-cli"}, {ID: "grok", Kind: "grok"}}}
		g, errs := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		return g
	}
	if g := newG(nil); len(g.provider("gemini-cli").Accounts()) != 1 || len(g.provider("grok").Accounts()) != 1 {
		t.Fatal("own logins are rows of the one list by default")
	}
	g := newG(map[string]bool{"gemini-cli": false, "grok": false})
	st := g.Snapshot()
	gem, ok1 := ownOf(st, "gemini-cli")
	grok, ok2 := ownOf(st, "grok")
	if !ok1 || !ok2 || gem.Pooled || grok.Pooled || gem.Label != "g@gmail.com" || grok.Label != "x@x.com" {
		t.Fatalf("own logins %+v", st.OwnLogins)
	}
	if n := len(g.provider("gemini-cli").Accounts()) + len(g.provider("grok").Accounts()); n != 0 {
		t.Fatalf("%d accounts in the pool, want none kept out", n)
	}

	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	code, body := post(t, srv.URL+"/v1/chat/completions", `{"model":"gemini-cli/gemini-2.5-pro","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusServiceUnavailable || !strings.Contains(body, OwnLoginOut) {
		t.Fatalf("%d %s", code, body)
	}
	if fake.Last("generateContent") != nil || fake.Last("streamGenerateContent") != nil || fake.Last("loadCodeAssist") != nil {
		t.Fatal("a sign-in kept out of the pool was used")
	}

	put := func(srv *httptest.Server, kind string, on bool) {
		t.Helper()
		b := `{"kind":"` + kind + `","pooled":false}`
		if on {
			b = `{"kind":"` + kind + `","pooled":true}`
		}
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/paddock/accounts/own", bytes.NewBufferString(b))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("put own %s: %v %v", kind, err, resp.Status)
		}
	}
	put(srv, "gemini-cli", true)
	if len(g.provider("gemini-cli").Accounts()) != 1 {
		t.Fatal("put in, not in the pool")
	}
	code, body = post(t, srv.URL+"/v1/chat/completions", `{"model":"gemini-cli/gemini-2.5-pro","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "Bonjour") {
		t.Fatalf("%d %s", code, body)
	}
	c, err := config.Load(settings)
	if err != nil || !c.OwnLoginPooled("gemini-cli") || c.OwnLoginPooled("grok") {
		t.Fatalf("setting %v %v", c.OwnLogins, err)
	}

	// Started again: the setting holds.
	g2 := newG(c.OwnLogins)
	if len(g2.provider("gemini-cli").Accounts()) != 1 || len(g2.provider("grok").Accounts()) != 0 {
		t.Fatal("the setting did not hold across a start")
	}

	// Someone else signs in to Gemini CLI itself: followed and noted.
	geminiSignIn(t, home, "h@gmail.com", "rt-h")
	g2.rereadAccounts()
	gem, _ = ownOf(g2.Snapshot(), "gemini-cli")
	if gem.Label != "h@gmail.com" || gem.Was != "g@gmail.com" || gem.Changed.IsZero() {
		t.Fatalf("own after a change %+v", gem)
	}
	if as := g2.provider("gemini-cli").Accounts(); len(as) != 1 || as[0].Label != "h@gmail.com" {
		t.Fatalf("pool after a change %+v", as)
	}

	// Taken out again: out of the pool, and that is written down.
	srv2 := httptest.NewServer(g2.Handler())
	defer srv2.Close()
	put(srv2, "gemini-cli", false)
	if len(g2.provider("gemini-cli").Accounts()) != 0 {
		t.Fatal("taken out, still in the pool")
	}
	if c, _ := config.Load(settings); c.OwnLoginPooled("gemini-cli") {
		t.Fatalf("setting %v", c.OwnLogins)
	}
}

// No account of the model's vendor in the pool (no Claude login at all
// here, so no Claude provider): the request is told to add one, nothing
// falls back to the program's own sign-in, and a dry run says nothing
// serves it, which agentd reads to refuse a new session (0.0.23).
func TestNoAccountSaysAddOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PADDOCK_HOME", filepath.Join(home, "paddock"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	cfg := &config.Config{Discover: new(bool), Providers: []config.Provider{{ID: "claude", Kind: "claude"}}}
	g, _ := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))) // "no Claude sign-in found"
	if g.provider("claude") != nil {
		t.Fatal("a Claude provider with no sign-in")
	}
	res, err := g.Try(t.Context(), "claude/claude-opus-5-5", []byte(Shapes["short"]))
	if err != nil || !strings.HasPrefix(res.Nothing, "nothing in the pool serves") {
		t.Fatalf("try: %+v %v", res, err)
	}
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	code, body := post(t, srv.URL+"/v1/messages", `{"model":"claude/claude-opus-5-5","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusBadRequest || !strings.Contains(body, NoAccount) {
		t.Fatalf("%d %s", code, body)
	}
}
