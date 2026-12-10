package providers

import (
	"encoding/json"
	"testing"
)

func shaped(t *testing.T, kind, model, body string) map[string]any {
	t.Helper()
	var b map[string]any
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	shapeCodeAssist(b, kind, model)
	return b
}

// Gemini 4 thinks by level, as Gemini 3 does: a budget is refused.
func TestGemini4ThinksByLevel(t *testing.T) {
	for _, model := range []string{"gemini-4-neon", "gemini-3-flash"} {
		b := shaped(t, "antigravity", model, `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":10000}}}`)
		tc := b["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any)
		if tc["thinkingBudget"] != nil || tc["thinkingLevel"] == nil {
			t.Errorf("%s: %v", model, tc)
		}
	}
	b := shaped(t, "gemini", "gemini-2.5-pro", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":10000}}}`)
	if tc := b["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any); tc["thinkingBudget"] == nil {
		t.Errorf("2.5 lost its budget: %v", tc)
	}
}

// Claude on Antigravity keeps a call the agent forced.
func TestAntigravityClaudeKeepsForcedCall(t *testing.T) {
	tools := `"tools":[{"functionDeclarations":[{"name":"x","parameters":{"type":"object"}}]}]`
	b := shaped(t, "antigravity", "claude-sonnet-4-6", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],`+tools+`,"toolConfig":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["x"]}}}`)
	fc := b["toolConfig"].(map[string]any)["functionCallingConfig"].(map[string]any)
	if fc["mode"] != "ANY" || fc["allowedFunctionNames"] == nil {
		t.Errorf("forced call lost: %v", fc)
	}
	b = shaped(t, "antigravity", "claude-sonnet-4-6", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],`+tools+`}`)
	if fc := b["toolConfig"].(map[string]any)["functionCallingConfig"].(map[string]any); fc["mode"] != "VALIDATED" {
		t.Errorf("auto: %v", fc)
	}
}
