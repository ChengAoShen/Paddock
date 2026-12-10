package gateway

import (
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// Claude gets back the thinking it signed, as signed, and none another
// vendor did; a model that isn't Claude gets the agent's thinking as it was.
func TestForeignThinkingStaysFromClaude(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"claude-sonnet-5", "deepseek-v4"}}}})

	// Codex on Claude: the signature Paddock handed it goes back bare
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"a/claude-sonnet-5","stream":true,"reasoning":{"effort":"medium"},"input":[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"hm"}],"encrypted_content":"paddock-anth:CLAUDESIG"},
		{"type":"function_call","call_id":"toolu_1","name":"ls","arguments":"{}"},
		{"type":"function_call_output","call_id":"toolu_1","output":"a.go"}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if up1 := seen.Load().(string); !strings.Contains(up1, `"signature":"CLAUDESIG"`) || strings.Contains(up1, "paddock-") {
		t.Errorf("codex on claude: %s", up1)
	}

	// Claude Code moved from GPT: GPT's reasoning goes as nothing, and its
	// last call, now with no thinking before it, goes without thinking
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"a/claude-sonnet-5","max_tokens":20000,"stream":true,"thinking":{"type":"enabled","budget_tokens":8000},"messages":[
		{"role":"user","content":"hi"},
		{"role":"assistant","content":[{"type":"thinking","thinking":"hm","signature":"paddock-resp:GPTSEALED"},{"type":"tool_use","id":"toolu_1","name":"ls","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"a.go"}]}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if up2 := seen.Load().(string); strings.Contains(up2, "GPTSEALED") || strings.Contains(up2, `"thinking":{`) || !strings.Contains(up2, `"tool_use"`) {
		t.Errorf("claude code from gpt: %s", up2)
	}

	// DeepSeek on the Messages API keeps its unsigned thinking
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"a/deepseek-v4","max_tokens":100,"stream":true,"messages":[
		{"role":"user","content":"hi"},
		{"role":"assistant","content":[{"type":"thinking","thinking":"DSTHOUGHT"},{"type":"tool_use","id":"toolu_1","name":"ls","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"a.go"}]}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if up3 := seen.Load().(string); !strings.Contains(up3, "DSTHOUGHT") {
		t.Errorf("deepseek: %s", up3)
	}
}
