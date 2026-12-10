package providers

import (
	"encoding/json"
	"testing"
)

// Every function tool goes to the ChatGPT backend saying strict, false
// where it said nothing (else one oneOf in an MCP tool's schema refuses
// the whole request); a tool's own strict is kept.
func TestCodexToolsSayStrict(t *testing.T) {
	in := `{"model":"x","input":"hi","tools":[
		{"type":"function","name":"a","parameters":{"type":"object","properties":{"v":{"oneOf":[{"type":"string"},{"type":"number"}]}}}},
		{"type":"function","name":"b","strict":true,"parameters":{"type":"object","properties":{},"required":[],"additionalProperties":false}},
		{"type":"namespace","name":"mcp__x","tools":[{"type":"function","name":"c","parameters":{"type":"object"}}]},
		{"type":"web_search"}]}`
	out, _, err := codexBody([]byte(in), "gpt-5.5", nil, true, "s")
	if err != nil {
		t.Fatal(err)
	}
	var b struct {
		Tools []struct {
			Type   string `json:"type"`
			Strict *bool  `json:"strict"`
			Tools  []struct {
				Strict *bool `json:"strict"`
			} `json:"tools"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(out, &b); err != nil {
		t.Fatal(err)
	}
	ts := b.Tools
	if ts[0].Strict == nil || *ts[0].Strict || ts[1].Strict == nil || !*ts[1].Strict ||
		ts[2].Tools[0].Strict == nil || *ts[2].Tools[0].Strict || ts[3].Strict != nil {
		t.Fatalf("tools %s", out)
	}
}
