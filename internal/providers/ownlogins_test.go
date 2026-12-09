package providers

import (
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/config"
)

// Gemini CLI's own sign-in and a token file of the same Google account
// are one account; kept out, the own login leaves the pool but the file's
// sign-in serves it; a person signed in only at the own login leaves it.
func TestGoogleOwnLoginIsOnePersonAndCanBeKeptOut(t *testing.T) {
	fakeGoogle(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(home, ".gemini")
	os.MkdirAll(own, 0o700)
	os.WriteFile(filepath.Join(own, "oauth_creds.json"), []byte(`{"access_token":"a","refresh_token":"rt-1","expiry_date":1}`), 0o600)
	os.WriteFile(filepath.Join(own, "google_accounts.json"), []byte(`{"active":"me@gmail.com"}`), 0o600)

	p, err := NewGeminiCLIProvider(config.Provider{ID: "gcli"})
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := p.OwnHome(); !ok || o.Label != "me@gmail.com" || !o.Pooled {
		t.Fatalf("own %+v %v", o, ok)
	}
	p.SetOwnPooled(false)
	if len(p.Accounts()) != 0 {
		t.Fatal("kept out, still in the pool")
	}
	if o, _ := p.OwnHome(); o.Pooled || o.Account == "" {
		t.Fatalf("own kept out %+v", o)
	}
	p.SetOwnPooled(true)
	id := p.Accounts()[0].ID
	if a := p.Accounts()[0]; a.Label != "me@gmail.com" || a.ID != AccountID("gemini-cli", "me@gmail.com") {
		t.Fatalf("%+v", a)
	}
	// someone else signs in to Gemini CLI itself
	os.WriteFile(filepath.Join(own, "oauth_creds.json"), []byte(`{"access_token":"a","refresh_token":"rt-2","expiry_date":1}`), 0o600)
	os.WriteFile(filepath.Join(own, "google_accounts.json"), []byte(`{"active":"you@gmail.com"}`), 0o600)
	if !p.Reread() {
		t.Fatal("no change seen")
	}
	if as := p.Accounts(); len(as) != 1 || as[0].ID == id || as[0].Label != "you@gmail.com" {
		t.Fatalf("after a change %+v", as)
	}
	if o, _ := p.OwnHome(); o.Was != "me@gmail.com" || o.Changed.IsZero() {
		t.Fatalf("change not noted %+v", o)
	}
}

// Grok Build's own home is an own login; a home named in the config is not.
func TestGrokOwnLogin(t *testing.T) {
	own := t.TempDir()
	t.Setenv("GROK_HOME", own)
	os.WriteFile(filepath.Join(own, "auth.json"), []byte(`{"https://auth.x.ai":{"key":"k1","email":"a@x.com"}}`), 0o600)
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "auth.json"), []byte(`{"https://auth.x.ai":{"key":"k2","email":"b@x.com"}}`), 0o600)

	p, err := NewGrokProvider(config.Provider{ID: "grok", Homes: []string{own, other}})
	if err != nil {
		t.Fatal(err)
	}
	p.SetOwnPooled(false)
	if as := p.Accounts(); len(as) != 1 || as[0].Label != "b@x.com" {
		t.Fatalf("pool %+v", as)
	}
	if o, ok := p.OwnHome(); !ok || o.Label != "a@x.com" || o.Pooled {
		t.Fatalf("own %+v", o)
	}
	q, err := NewGrokProvider(config.Provider{ID: "grok", Homes: []string{other}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := q.OwnHome(); ok {
		t.Fatal("a configured home is not the own login")
	}
}

// An editor's Copilot sign-in is an own login; the same person signed in
// through Paddock stays in the pool when it is kept out.
func TestCopilotEditorOwnLogin(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	ed := filepath.Join(xdg, "github-copilot")
	os.MkdirAll(ed, 0o700)
	os.WriteFile(filepath.Join(ed, "apps.json"), []byte(`{"github.com:app":{"user":"octo","oauth_token":"gho_editor"}}`), 0o600)
	made := t.TempDir()
	os.WriteFile(filepath.Join(made, "apps.json"), []byte(`{"github.com:app":{"user":"hubot","oauth_token":"gho_made"}}`), 0o600)

	p, err := NewCopilotProvider(config.Provider{ID: "copilot", Homes: []string{made}})
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := p.OwnHome(); !ok || o.Label != "octo" || !o.Pooled {
		t.Fatalf("own %+v %v", o, ok)
	}
	p.SetOwnPooled(false)
	if as := p.Accounts(); len(as) != 1 || as[0].Label != "hubot" {
		t.Fatalf("pool %+v", as)
	}
	// octo signs in through Paddock too: in the pool though the editor's
	// login is kept out.
	made2 := t.TempDir()
	os.WriteFile(filepath.Join(made2, "apps.json"), []byte(`{"github.com:app":{"user":"octo","oauth_token":"gho_made2"}}`), 0o600)
	p.AddHomes([]string{made2})
	if as := p.Accounts(); len(as) != 2 {
		t.Fatalf("pool %+v", as)
	}
}
