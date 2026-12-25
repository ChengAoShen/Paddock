package gateway

import (
	"encoding/json"
	"io"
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
