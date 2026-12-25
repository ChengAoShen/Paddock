package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// A request nothing resolves for says why: a group Routing has none of,
// a group none of whose models the session's kind of subscription has,
// a model no provider has. Codex was told only "no provider serves
// model" when it could not use a group.
func TestUnservedSaysWhy(t *testing.T) {
	var seen atomic.Value
	srv := httptest.NewServer(chatUp(&seen))
	defer srv.Close()
	up := srv.URL
	gw := newGW(t, &config.Config{
		Providers: []config.Provider{{ID: "c", Kind: "openai-chat", BaseURL: up, Keys: []string{"x"}, Models: []string{"m"}}},
		Groups:    []config.Group{{ID: "gpt6", Models: []string{"c/m"}}},
	})
	for _, c := range []struct{ path, model, want string }{
		{"/v1/messages", "group/nope", `no group "nope" in Routing`},
		{"/only/codex/v1/messages", "group/gpt6", `group "gpt6" has no codex model`},
		{"/v1/messages", "zzz", `no provider serves model "zzz"`},
	} {
		code, b := post(t, gw.URL+c.path, `{"model":"`+c.model+`","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusBadRequest || !strings.Contains(strings.ReplaceAll(b, `\"`, `"`), c.want) {
			t.Errorf("%s %s: %d %s, want %q", c.path, c.model, code, b, c.want)
		}
	}
}

// The only account's sign-in refused: said as that, at once and while the
// account rests for it, not as a limit to wait out.
func TestSignInEndedIsSaid(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "c", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"x"}, Models: []string{"m"}}}})
	for range 2 {
		code, b := post(t, gw.URL+"/v1/messages", `{"model":"c/m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusBadRequest || !strings.Contains(b, "in the pool ended. Sign in again on the Quotas page") {
			t.Fatalf("%d %s", code, b)
		}
	}
}

// An account used up whose vendor said it has no credits left says so.
func TestRestingNoCredits(t *testing.T) {
	s := restingText([]Resting{{Provider: "codex", Account: "me@x", Why: RestUsedUp, NoCredits: true}})
	if s != "codex me@x: used up, no credits left" {
		t.Errorf("%q", s)
	}
}
