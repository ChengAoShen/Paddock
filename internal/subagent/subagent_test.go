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

// Antigravity's invoke_subagent names its fields its own way: the type,
// the role (what the card and the tree call it) and the work.
func TestOfAntigravity(t *testing.T) {
	c, ok := Of("invoke_subagent", json.RawMessage(`{"TypeName":"self","Role":"Tester","Prompt":"Run the suite"}`), "")
	if !ok || c.Type != "self" || c.Description != "Tester" || c.Prompt != "Run the suite" || c.Placeholder {
		t.Fatalf("invoke_subagent: %+v %v", c, ok)
	}
	c, ok = Of("swarm", json.RawMessage(`{"action":"add","role":"Reviewer","prompt":"Review"}`), "")
	if !ok || c.Type != "subagent" || c.Description != "Reviewer" || c.Prompt != "Review" {
		t.Fatalf("swarm add: %+v %v", c, ok)
	}
	if c, ok = Of("invoke_subagent", nil, ""); !ok || !c.Placeholder {
		t.Fatalf("invoke_subagent before its input: %+v %v", c, ok)
	}
}

func TestLaunched(t *testing.T) {
	for result, want := range map[string]bool{
		"Async agent launched successfully. agentId: x":       true,
		"\nCreated the following subagent:\n- id: 7 (Tester)": true,
		"Found it: h.go": false,
		"":               false,
	} {
		if Launched(result) != want {
			t.Errorf("Launched(%q) = %v", result, !want)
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

func TestWorkflowRun(t *testing.T) {
	out := "Workflow launched in background. Task ID: w8u8wwoq1\nRun ID: wf_f595ba6b-977\nTo resume"
	if got := WorkflowRun(out); got != "wf_f595ba6b-977" {
		t.Fatalf("WorkflowRun = %q", got)
	}
	if WorkflowRun("Async agent launched successfully.") != "" {
		t.Fatal("no run id expected")
	}
	in := `{"command":"cd /p/.claude/worktrees/wf_f595ba6b-977-1/app && go test ./..."}`
	if !InRun(in, "wf_f595ba6b-977") {
		t.Fatal("call in the run's worktree not matched")
	}
	if InRun(in, "wf_f595ba6b-97") || InRun(in, "") || InRun(`{"command":"ls"}`, "wf_f595ba6b-977") {
		t.Fatal("matched a call outside the run")
	}
}
