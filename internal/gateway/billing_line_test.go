package gateway

import (
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// Claude Code's billing line is Anthropic's: another vendor gets the
// system prompt without it (its cch changes every turn, breaking their
// prompt cache; Antigravity refuses a prompt holding it).
func TestBillingLineStaysWithAnthropic(t *testing.T) {
	var chatSeen, respSeen atomic.Value
	chat := httptest.NewServer(chatUp(&chatSeen))
	defer chat.Close()
	resp := httptest.NewServer(responsesUp(&respSeen))
	defer resp.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "k", Kind: "openai-chat", BaseURL: chat.URL, Keys: []string{"k"}, Models: []string{"c"}},
		{ID: "oa", Kind: "openai-responses", BaseURL: resp.URL, Keys: []string{"k"}, Models: []string{"g"}},
	}})
	for _, model := range []string{"k/c", "oa/g"} {
		code, body := post(t, gw.URL+"/v1/messages", `{"model":"`+model+`","max_tokens":10,"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=2.1.300.abc; cc_entrypoint=cli; cch=1f2e3;"},{"type":"text","text":"You are Claude Code."}],"messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 {
			t.Fatalf("%s: status %d: %s", model, code, body)
		}
	}
	for name, seen := range map[string]*atomic.Value{"chat": &chatSeen, "responses": &respSeen} {
		up := seen.Load().(string)
		if strings.Contains(up, "x-anthropic-billing-header") || strings.Contains(up, "cch=") || !strings.Contains(up, "You are Claude Code.") {
			t.Errorf("%s upstream body: %s", name, up)
		}
	}
}
