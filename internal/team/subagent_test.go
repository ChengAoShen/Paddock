package team

import (
	"encoding/json"
	"os"
	"testing"

	"paddock/internal/store"
)

// The tree and the conversation's cards (app/client, TestSubagentFixtures)
// read the same tool calls and must say the same of each.
func TestSubagentFixtures(t *testing.T) {
	b, err := os.ReadFile("../subagent/testdata/calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx []struct {
		Name       string          `json:"name"`
		Title      string          `json:"title"`
		ClaudeTool string          `json:"claudeTool"`
		Input      json.RawMessage `json:"input"`
		Subagent   bool            `json:"subagent"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	for _, f := range fx {
		raw, _ := json.Marshal(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": f.Title,
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": f.ClaudeTool}}})
		if _, ok := subagentOf(raw, store.Block{Name: f.Title, Input: f.Input}); ok != f.Subagent {
			t.Errorf("%s: the tree says %v, the fixture %v", f.Name, ok, f.Subagent)
		}
	}
}
