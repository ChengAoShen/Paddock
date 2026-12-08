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
	"paddock/internal/pool"
)

// A provider's account order is set at run time and kept in gateway.json;
// a bare model only that provider serves is ordered by it.
func TestPutProviderStrategy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	old := SettingsPath
	SettingsPath = func() string { return path }
	defer func() { SettingsPath = old }()
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: "http://x", Keys: []string{"k"}, Models: []string{"m"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	defer s.Close()
	put := func(body string) int {
		req, _ := http.NewRequest("PUT", s.URL+"/paddock/settings", strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := put(`{"provider":"a","strategy":"rotate"}`); c != 200 {
		t.Fatalf("status %d", c)
	}
	targets := g.Resolve(t.Context(), "m")
	if got := g.orderFor("m", targets); got != pool.Rotate {
		t.Fatalf("bare model order %q", got)
	}
	if got := g.orderFor("a/m", targets); got != pool.Rotate {
		t.Fatalf("provider ref order %q", got)
	}
	b, _ := os.ReadFile(path)
	var file struct{ Strategies map[string]string }
	if json.Unmarshal(b, &file) != nil || file.Strategies["a"] != "rotate" {
		t.Fatalf("gateway.json %s", b)
	}
	if c := put(`{"provider":"a","strategy":"bogus"}`); c != 400 {
		t.Fatalf("bogus strategy: %d", c)
	}
	if c := put(`{"provider":"nope","strategy":"rotate"}`); c != 404 {
		t.Fatalf("unknown provider: %d", c)
	}
	if c := put(`{"provider":"a","strategy":""}`); c != 200 || g.orderFor("m", targets) != pool.Smart {
		t.Fatalf("reset: %d %q", c, g.orderFor("m", targets))
	}
}

// Accounts signed in to a subscription with no provider yet ask for a
// restart.
func TestRescanNeedsRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	os.MkdirAll(filepath.Join(home, "accounts", "claude", "1"), 0o700)
	s := newGW(t, &config.Config{})
	resp, err := http.Post(s.URL+"/paddock/accounts/rescan", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Added   int
		Restart bool
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Added != 0 || !out.Restart {
		t.Fatalf("%+v", out)
	}
}
