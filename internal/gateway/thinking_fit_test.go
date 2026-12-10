package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

// A Chat or Gemini agent asking to reason goes to Anthropic with a budget
// under max_tokens and without its sampling, as Anthropic takes thinking.
func TestThinkingFitsAnthropic(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"m"}}}})
	for _, c := range []struct {
		path, body string
		think      bool
	}{
		{"/v1/chat/completions", `{"model":"a/m","reasoning_effort":"medium","temperature":0.2,"messages":[{"role":"user","content":"hi"}]}`, true},
		{"/v1/chat/completions", `{"model":"a/m","reasoning_effort":"high","max_tokens":2000,"messages":[{"role":"user","content":"hi"}]}`, false},
		{"/v1beta/models/a/m:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"temperature":0.7,"thinkingConfig":{"thinkingBudget":8192}}}`, true},
	} {
		code, body := post(t, gw.URL+c.path, c.body)
		if code != 200 {
			t.Fatalf("%s: status %d: %s", c.body, code, body)
		}
		var m translate.MsgRequest
		if err := json.Unmarshal([]byte(seen.Load().(string)), &m); err != nil {
			t.Fatal(err)
		}
		if m.Temperature != nil || m.TopK != nil {
			t.Errorf("%s: sampling kept: %s", c.body, seen.Load())
		}
		if !c.think {
			if m.Thinking != nil {
				t.Errorf("%s: thinking under a 2000 cap: %s", c.body, seen.Load())
			}
			continue
		}
		if m.Thinking == nil || m.Thinking.BudgetTokens < 1024 || m.Thinking.BudgetTokens >= m.MaxTokens {
			t.Errorf("%s: upstream %s", c.body, seen.Load())
		}
	}
}
