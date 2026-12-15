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
// words; a 403 of agentd's or the gateway's own stays theirs.
func TestHubRefusals(t *testing.T) {
	var mode string
	l := hubOver(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "full":
			w.Header().Set("X-Paddock-Refusal", "needs_full")
			http.Error(w, "refused: PUT /paddock/settings needs full permission on this Hub, and this device has approve", 403)
		case "hub":
			w.Header().Set("X-Paddock-Refusal", "hub_only")
			http.Error(w, "refused: only the Hub itself may POST /v1/sessions", 403)
		case "own":
			http.Error(w, "local only", 403)
		}
	}))
	ctx := context.Background()
	for _, tc := range []struct {
		mode   string
		call   func() error
		refuse bool
	}{
		{"full", func() error { return l.SetFailover(ctx, "off") }, true},
		{"full", func() error { _, err := l.AddProvider(ctx, "deepseek", "api", "sk-test-123"); return err }, true},
		{"hub", func() error { return l.agentd.do(ctx, http.MethodPost, "/v1/sessions", map[string]any{}, nil) }, true},
		{"own", func() error { return l.SetFailover(ctx, "off") }, false},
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
		if re.Code != "needs_full" && re.Code != "hub_only" || re.Hub != "Mini" || re.Raw == "" {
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
