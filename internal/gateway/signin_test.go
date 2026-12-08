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

	"paddock/internal/config"
	"paddock/internal/providers"
)

// The sign-in routes are served; a home signed in to joins a running
// provider of its kind, and one with none asks for a restart.
func TestSignInHomes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("HOME", t.TempDir())
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "copilot", Kind: "copilot", Keys: []string{"gho_first"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	defer s.Close()
	res, err := http.Post(s.URL+"/paddock/signin", "application/json", strings.NewReader(`{"kind":"antigravity"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("antigravity sign-in: %d", res.StatusCode)
	}

	dir := filepath.Join(home, "accounts", "copilot", "20260101-000000")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "apps.json"), []byte(`{"github.com:Iv1.x":{"user":"octo","oauth_token":"gho_second"}}`), 0o600)
	if added, restart := g.addHome("copilot", dir); !added || restart {
		t.Fatalf("copilot: added %v restart %v", added, restart)
	}
	if n := len(g.provider("copilot").Accounts()); n != 2 {
		t.Fatalf("%d copilot accounts", n)
	}
	if _, restart := g.addHome("codex", t.TempDir()); !restart {
		t.Fatal("no codex provider, yet no restart")
	}

	// the rescan reads accounts/copilot too, and the account is removable
	res, err = http.Post(s.URL+"/paddock/accounts/rescan", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Added   int  `json:"added"`
		Restart bool `json:"restart"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	res.Body.Close()
	if out.Added != 0 || out.Restart {
		t.Fatalf("rescan %+v", out)
	}
	ar := g.provider("copilot").(providers.AccountRemover)
	if !providers.IsManagedHome(home, ar.AccountHome(g.provider("copilot").Accounts()[1].ID)) {
		t.Fatal("not removable")
	}
}
