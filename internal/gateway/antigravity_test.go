package gateway

import (
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// Antigravity CLI through the pool, as a real agy (1.5.25, 1.5.29) asks:
// POST <base>/v1beta/models/<its own model>:streamGenerateContent?alt=sse
// with x-goog-api-key, the base given in GOOGLE_GEMINI_BASE_URL. Paddock
// starts it on <gateway>/s/<session>/as/<pool model>: every request of
// the session, the main one and the side one on agy's small model, runs
// on the pool's model and is logged under the Paddock session.
func TestAntigravityCLIInbound(t *testing.T) {
	var seen atomic.Value
	chat := httptest.NewServer(chatUp(&seen))
	defer chat.Close()
	anth := httptest.NewServer(anthropicUp(t, &seen))
	defer anth.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "glm", Kind: "openai-chat", BaseURL: chat.URL, Keys: []string{"k"}, Models: []string{"glm-5"}},
		{ID: "a", Kind: "anthropic", BaseURL: anth.URL, Keys: []string{"k"}, Models: []string{"m"}},
	}, Groups: []config.Group{{ID: "coding", Models: []string{"glm/glm-5"}}}})
	body := `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`

	// A group (a slash in the model), agy's main and side models.
	for _, own := range []string{"gemini-3.1-pro-preview", "gemini-3.1-flash-lite"} {
		code, out := post(t, gw.URL+"/s/s_agy/as/group/coding/v1beta/models/"+own+":streamGenerateContent?alt=sse", body)
		if code != 200 || !strings.Contains(out, "Bonjour") {
			t.Fatalf("%s through group/coding: %d %s", own, code, out)
		}
		if up := seen.Load().(string); !strings.Contains(up, `"glm-5"`) || strings.Contains(up, own) {
			t.Fatalf("upstream was asked %s", up)
		}
	}
	// A provider's model, held to a kind of subscription too.
	code, out := post(t, gw.URL+"/only/anthropic/s/s_agy/as/a/m/v1beta/models/gemini-3.1-pro-preview:generateContent", body)
	if code != 200 || !strings.Contains(out, "Hello world") {
		t.Fatalf("through a/m: %d %s", code, out)
	}
	l := routesOf(t, gw.URL)
	if len(l) != 3 {
		t.Fatalf("routes: %+v", l)
	}
	for _, r := range l {
		if r.Session != "s_agy" || r.Status != 200 {
			t.Errorf("route: %+v", r)
		}
	}
	if l[0].Provider != "a" || l[1].Provider != "glm" {
		t.Errorf("providers: %s %s", l[0].Provider, l[1].Provider)
	}

	// Without /as/ the model agy names is the one asked: no provider of
	// this pool has it, and the answer is Google's kind of error, which
	// agy shows.
	code, out = post(t, gw.URL+"/s/s_agy/v1beta/models/gemini-3.1-pro-preview:generateContent", body)
	if code != 404 || !strings.Contains(out, `"NOT_FOUND"`) {
		t.Fatalf("own model: %d %s", code, out)
	}
	// A model the pool lacks, asked by /as/, is refused the same way,
	// not run on the model the program named.
	code, out = post(t, gw.URL+"/s/s_agy/as/group/nope/v1beta/models/a/m:generateContent", body)
	if code != 404 {
		t.Fatalf("unknown pool model: %d %s", code, out)
	}
	// countTokens, which agy asks before a long prompt.
	code, out = post(t, gw.URL+"/s/s_agy/as/group/coding/v1beta/models/gemini-3.1-pro-preview:countTokens", body)
	if code != 200 || !strings.Contains(out, "totalTokens") {
		t.Fatalf("countTokens: %d %s", code, out)
	}
}
