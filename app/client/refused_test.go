package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// hubOver is a Hub source whose requests go to h, as they would over the
// device link (http://gateway/…, http://agentd/…).
func hubOver(h http.Handler) *Live {
	s := httptest.NewServer(h)
	tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r2 := r.Clone(r.Context())
		u, _ := url.Parse(s.URL)
		r2.URL.Scheme, r2.URL.Host = u.Scheme, u.Host
		r2.Header.Set("X-Service", r.URL.Host)
		return http.DefaultTransport.RoundTrip(r2)
	})
	return NewHub(HubOptions{Name: "Mini", Transport: tr, Gateway: "http://gateway", Agentd: "http://agentd"})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The Hub's refusals reach the pages as RefusedError, never in its own
// words; an older Hub refusing a full device a gateway write says to
// update it; a 403 of agentd's own stays agentd's.
func TestHubRefusals(t *testing.T) {
	var mode string
	l := hubOver(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "new":
			w.Header().Set("X-Paddock-Refusal", "needs_full")
			http.Error(w, "refused: PUT /paddock/settings needs full permission on this Hub, and this device has approve", 403)
		case "old-full":
			http.Error(w, `forbidden: device permission is "full"`, 403)
		case "old-view":
			http.Error(w, `forbidden: device permission is "view"`, 403)
		case "own":
			http.Error(w, "local only", 403)
		}
	}))
	ctx := context.Background()
	for _, tc := range []struct {
		mode   string
		call   func() error
		old    bool
		refuse bool
	}{
		{"new", func() error { return l.SetFailover(ctx, "off") }, false, true},
		{"old-full", func() error { return l.SetFailover(ctx, "off") }, true, true},
		{"old-full", func() error { _, err := l.AddProvider(ctx, "deepseek", "api", "sk-test-123"); return err }, true, true},
		{"old-full", func() error { _, _, err := l.RescanAccounts(ctx); return err }, true, true},
		{"old-full", func() error { _, err := l.StartSignIn(ctx, "copilot"); return err }, true, true},
		{"old-view", func() error { return l.RemoveProvider(ctx, "x") }, false, true},
		// agentd: an old Hub's refusal of a full device is no sign of age there
		{"old-full", func() error { return l.agentd.do(ctx, http.MethodPost, "/v1/sessions", map[string]any{}, nil) }, false, true},
		{"own", func() error { return l.SetFailover(ctx, "off") }, false, false},
	} {
		mode = tc.mode
		err := tc.call()
		var re *RefusedError
		if got := errors.As(err, &re); got != tc.refuse {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if !tc.refuse {
			if !strings.Contains(err.Error(), "local only") {
				t.Fatalf("%s: %v", tc.mode, err)
			}
			continue
		}
		if re.OldHub != tc.old || re.Hub != "Mini" || re.Raw == "" {
			t.Fatalf("%s: %+v", tc.mode, re)
		}
	}
}

// A gateway setting refused is not reported as an import (it read
// "import: gateway: 403 …").
func TestGatewayErrorsAreNotImportErrors(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", 500)
	}))
	defer s.Close()
	l := NewLive(LiveOptions{Gateway: s.URL, Agentd: s.URL})
	ctx := context.Background()
	for name, err := range map[string]error{
		"failover":  l.SetFailover(ctx, "off"),
		"strategy":  l.SetStrategy(ctx, "p", "order"),
		"prefs":     l.SetAccountPrefs(ctx, "p/a", AccountPrefs{Paused: true}),
		"tiers":     l.SetTiers(ctx, "auto", nil),
		"remove":    l.RemoveProvider(ctx, "p"),
		"key":       l.SetProviderKey(ctx, "p", "sk-test-123"),
		"rescan":    func() error { _, _, err := l.RescanAccounts(ctx); return err }(),
		"presets":   func() error { _, err := l.Presets(ctx); return err }(),
		"provider":  func() error { _, err := l.AddProvider(ctx, "x", "", "sk-test-123"); return err }(),
		"rmaccount": l.RemoveAccount(ctx, "p", "a"),
	} {
		if err == nil || strings.HasPrefix(err.Error(), "import") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
