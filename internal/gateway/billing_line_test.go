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

// An Anthropic client's own request to another vendor's model on
// Anthropic's wire goes without the billing line too: a block that is only
// the line is left out, a leading line cut; a Claude model keeps it
// (magpie's billing_line.go).
func TestBillingLineLeftOutForOtherModelsOnAnthropicWire(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"kimi-k3", "claude-sonnet-9"}}}})
	line := "x-anthropic-billing-header: cc_version=2.1.300.abc; cc_entrypoint=cli; cch=1f2e3;"
	for _, c := range []struct{ model, system, want string }{
		{"an/kimi-k3", `[{"type":"text","text":"` + line + `"},{"type":"text","text":"You are Claude Code.","cache_control":{"type":"ephemeral"}}]`,
			`"system":[{"cache_control":{"type":"ephemeral"},"text":"You are Claude Code.","type":"text"}]`},
		{"an/kimi-k3", `"` + line + `\nYou are Claude Code."`, `"system":"You are Claude Code."`},
		{"an/kimi-k3", `[{"type":"text","text":"` + line + `\nYou are Claude Code."}]`, `"system":[{"text":"You are Claude Code.","type":"text"}]`},
		{"an/claude-sonnet-9", `[{"type":"text","text":"` + line + `"},{"type":"text","text":"You are Claude Code."}]`, `cch=1f2e3`},
	} {
		code, body := post(t, gw.URL+"/v1/messages", `{"model":"`+c.model+`","max_tokens":10,"system":`+c.system+`,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 {
			t.Fatalf("%s: status %d: %s", c.model, code, body)
		}
		up := seen.Load().(string)
		if !strings.Contains(up, c.want) || (c.model == "an/kimi-k3" && strings.Contains(up, "billing-header")) {
			t.Errorf("%s %s: upstream body %s", c.model, c.system, up)
		}
	}
}
