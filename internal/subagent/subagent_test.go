package subagent

import (
	"encoding/json"
	"os"
	"testing"
)

// Fixture is one tool call of testdata/calls.json, which the tests of the
// tree (internal/team) and of the conversation (app/client) read too.
type Fixture struct {
	Name       string          `json:"name"`
	Title      string          `json:"title"`
	ClaudeTool string          `json:"claudeTool"`
	Input      json.RawMessage `json:"input"`
	Subagent   bool            `json:"subagent"`
}

func TestOf(t *testing.T) {
	b, err := os.ReadFile("testdata/calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx []Fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	for _, f := range fx {
		if _, ok := Of(f.Title, f.Input, f.ClaudeTool); ok != f.Subagent {
			t.Errorf("%s: Of = %v, want %v", f.Name, ok, f.Subagent)
		}
	}
}

func TestDelegate(t *testing.T) {
	for title, want := range map[string]bool{"paddock: delegate": true, "paddock · delegate → Backend (Codex)": true, "mcp__paddock__delegate": true,
		"paddock: report": false, "delegate": false, "Explore": false} {
		if Delegate(title) != want {
			t.Errorf("Delegate(%q) = %v", title, !want)
		}
	}
	if s, n := Delegated(`{"started": "Backend", "session": "s1"}`); s != "s1" || n != "Backend" {
		t.Errorf("Delegated = %q %q", s, n)
	}
	if s, _ := Delegated("Task sent to Bob; they will report back to you."); s != "" {
		t.Errorf("sentence answer gave session %q", s)
	}
}
