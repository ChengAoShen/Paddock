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
		got := toolTitle(dir, &client.ToolCall{Kind: "execute", Title: in})
		if got != want {
			t.Errorf("toolTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if got := toolTitle(dir, &client.ToolCall{Kind: "read", Title: "cd x && y"}); got != "cd x && y" {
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
	for _, it := range []client.Item{step("f", "execute", "failed"), step("r", "execute", "in_progress"), step("e", "edit", "completed")} {
		if foldableStep(&it, nil) {
			t.Errorf("%s should stay a card", it.ID)
		}
	}
	a := step("x", "execute", "completed")
	if foldableStep(&a, map[string]bool{"x": true}) {
		t.Error("an anchored item should stay a card")
	}
}
