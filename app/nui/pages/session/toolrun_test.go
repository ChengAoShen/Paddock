package session

import (
	"testing"

	"paddock/app/client"
)

func TestToolTitleDropsCd(t *testing.T) {
	dir := "/work/proj"
	for in, want := range map[string]string{
		"cd /work/proj && go test ./...":      "go test ./...",
		"cd /work/proj/app && cd sub; ls -la": "ls -la",
		"`cd \"/work/proj\" && git status`":   "`git status`",
		"cat /work/proj/main.go":              "cat main.go",
		"cd /tmp":                             "cd /tmp",
		"npm test\nnpm run build":             "npm test …",
	} {
		got := toolTitle(dir, "", &client.ToolCall{Kind: "execute", Title: in})
		if got != want {
			t.Errorf("toolTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if got := toolTitle(dir, "", &client.ToolCall{Kind: "read", Title: "cd x && y"}); got != "cd x && y" {
		t.Errorf("a read's title changed: %q", got)
	}
}

func TestStepRunFolds(t *testing.T) {
	step := func(id, kind, status string) client.Item {
		return client.Item{ID: id, Kind: "tool", Tool: &client.ToolCall{Kind: kind, Status: status, Title: id}}
	}
	run := []client.Item{step("a", "execute", "completed"), step("b", "execute", "completed"), step("c", "read", "completed")}
	var ptrs []*client.Item
	for i := range run {
		if !foldableStep(&run[i], nil) {
			t.Fatalf("%s should fold", run[i].ID)
		}
		ptrs = append(ptrs, &run[i])
	}
	if got := stepWords(ptrs); got != "Ran 2 commands · Read a file" {
		t.Errorf("stepWords = %q", got)
	}
	f := step("f", "execute", "failed")
	if !foldableStep(&f, nil) {
		t.Error("a failed command should fold into its run")
	}
	if got := stepWords(append(ptrs, &f)); got != "Ran 3 commands · Read a file · One failed" {
		t.Errorf("stepWords with a failure = %q", got)
	}
	for _, it := range []client.Item{step("r", "execute", "in_progress"), step("e", "edit", "completed")} {
		if foldableStep(&it, nil) {
			t.Errorf("%s should stay a card", it.ID)
		}
	}
	a := step("x", "execute", "completed")
	if foldableStep(&a, map[string]bool{"x": true}) {
		t.Error("an anchored item should stay a card")
	}
}

// A finished thought between steps joins their run; the thought still
// being thought does not, and thoughts do not count toward a run.
func TestStepRunTakesThoughts(t *testing.T) {
	step := func(id string) client.Item {
		return client.Item{ID: id, Kind: "tool", Tool: &client.ToolCall{Kind: "execute", Status: "completed", Title: id}}
	}
	thought := func(id string) client.Item { return client.Item{ID: id, Kind: "thought", Text: id} }
	items := []client.Item{step("a"), thought("t1"), step("b"), thought("t2"), step("c"), {ID: "m", Kind: "agent", Text: "done"}}
	if j, ok := stepRunAt(items, 0, nil, true); !ok || j != 5 {
		t.Fatalf("run = %d %v, want 5 true", j, ok)
	}
	var ptrs []*client.Item
	for i := 0; i < 5; i++ {
		ptrs = append(ptrs, &items[i])
	}
	if got := stepWords(ptrs); got != "Ran 3 commands" {
		t.Errorf("stepWords = %q", got)
	}
	if _, ok := stepRunAt([]client.Item{step("a"), thought("t1"), step("b")}, 0, nil, false); ok {
		t.Error("two steps and a thought folded")
	}
	// The last thought of a running turn is still going: not in the run.
	live := []client.Item{step("a"), step("b"), step("c"), thought("now")}
	if j, _ := stepRunAt(live, 0, nil, true); j != 3 {
		t.Errorf("a running thought joined the run: %d", j)
	}
}

// The home folder left out of a command's paths is the one of the machine
// the conversation runs on, not this device's.
func TestToolTitleMachineHome(t *testing.T) {
	tc := &client.ToolCall{Kind: "execute", Title: "ls /Users/hub/notes"}
	if got := toolTitle("/w", "/Users/hub", tc); got != "ls ~/notes" {
		t.Errorf("with the Hub's home: %q", got)
	}
	if got := toolTitle("/w", "", tc); got != "ls /Users/hub/notes" {
		t.Errorf("with no home known: %q", got)
	}
}
