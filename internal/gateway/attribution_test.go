package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

func routesOf(t *testing.T, base string) []RouteEntry {
	t.Helper()
	resp, err := http.Get(base + "/paddock/routes")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var l []RouteEntry
	if err := json.NewDecoder(resp.Body).Decode(&l); err != nil {
		t.Fatal(err)
	}
	return l
}

// A request names its Paddock session by x-paddock-session (Claude Code,
// through ANTHROPIC_CUSTOM_HEADERS) or by the /s/<id>/ prefix (Codex,
// which can only be given a base URL): the routing log names that
// session, which is what the app looks it up by, with the agent's own
// id beside it and the tokens the answer used.
func TestRouteNamesPaddockSession(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	var cseen atomic.Value
	cup := httptest.NewServer(chatUp(&cseen))
	defer cup.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"m"}},
		{ID: "c", Kind: "openai-chat", BaseURL: cup.URL, Keys: []string{"x"}, Models: []string{"cm"}},
	}})

	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("x-claude-code-session-id", "conv-1")
	req.Header.Set("x-paddock-session", "s_claude")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if code, b := post(t, gw.URL+"/only/openai-chat/s/s_codex/v1/chat/completions", `{"model":"cm","messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("codex-style request: %d %s", code, b)
	}
	l := routesOf(t, gw.URL)
	if len(l) != 2 {
		t.Fatalf("routes: %+v", l)
	}
	codex, claude := l[0], l[1]
	if claude.Session != "s_claude" || claude.AgentSession != "conv-1" || claude.Account == "" || claude.Status != 200 {
		t.Fatalf("claude route: %+v", claude)
	}
	if claude.InputTokens != 10 || claude.OutputTokens != 2 {
		t.Fatalf("claude route tokens: %+v", claude)
	}
	if codex.Session != "s_codex" || codex.Provider != "c" {
		t.Fatalf("codex route: %+v", codex)
	}
}

// A request passed through on the agent's own Claude sign-in is logged
// with the status Anthropic answered and the tokens it reported, under
// the user's own sign-in rather than a pool account.
func TestPassthroughLogsStatusAndUsage(t *testing.T) {
	var fail atomic.Bool
	var seen atomic.Value
	var gotSession atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession.Store(r.Header.Get("x-paddock-session"))
		if fail.Load() {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"limit"}}`)
			return
		}
		r.Header.Set("x-api-key", "x")
		anthropicUp(t, &seen)(w, r)
	}))
	defer up.Close()
	f := false
	g, _ := New(&config.Config{Discover: &f}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	g.AnthropicBase = up.URL
	gw := httptest.NewServer(g.Handler())
	defer gw.Close()
	send := func() int {
		req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"claude-opus-5-5","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer sk-ant-oat01-abc")
		req.Header.Set("x-paddock-session", "s1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := send(); code != 200 {
		t.Fatalf("status %d", code)
	}
	fail.Store(true)
	if code := send(); code != 429 {
		t.Fatalf("status %d, want Anthropic's 429", code)
	}
	l := g.Routes()
	if len(l) != 2 {
		t.Fatalf("routes: %+v", l)
	}
	refused, ok := l[0], l[1]
	if refused.Status != 429 || ok.Status != 200 {
		t.Fatalf("statuses: refused %d, ok %d", refused.Status, ok.Status)
	}
	if ok.InputTokens != 10 || ok.OutputTokens != 2 || ok.Account != OwnSignIn || !ok.Own || ok.Session != "s1" {
		t.Fatalf("ok route: %+v", ok)
	}
	if gotSession.Load() != "" {
		t.Fatalf("Paddock's session header reached Anthropic: %v", gotSession.Load())
	}
}
