package agentd

import "testing"

// A reject rule refuses a compound command when any one of its simple
// commands matches; an allow rule allows it only when every one does.
// (A real Claude Code ran "cd d; touch blocked.txt; touch allowed.txt" in
// one call and slipped past "touch blocked*", 2026-12-17.)
func TestRuleOnCompoundCommand(t *testing.T) {
	line := "cd /tmp/repo; touch blocked.txt; echo done; touch allowed.txt"
	x := ruleSubject{Facts: Facts{Kind: "execute", Command: line, Commands: SplitCommands(line)}}
	if len(x.Commands) < 3 {
		t.Fatalf("split %q into %q", line, x.Commands)
	}
	if !ruleMatches(ApprovalRule{Decision: "reject", Command: "touch blocked*"}, x) {
		t.Error("a reject rule missed one part of a compound command")
	}
	if ruleMatches(ApprovalRule{Decision: "allow", Command: "touch *"}, x) {
		t.Error("an allow rule covered a compound command with parts it doesn't name")
	}
	if ruleMatches(ApprovalRule{Decision: "reject", Command: "rm *"}, x) {
		t.Error("a reject rule matched a command none of whose parts it names")
	}
}
