package agentd

import (
	"strings"
	"testing"
)

// A reason goes to the agent with an allow as well as a deny, and names who
// gave it.
func TestAnswerNote(t *testing.T) {
	a := &Approval{Command: "go test ./..."}
	if n := answerNote(a, "delegator", false, "fine, but only the team package"); !strings.Contains(n, "Your delegator allowed your request (go test ./...)") || !strings.Contains(n, "only the team package") {
		t.Fatalf("allow note %q", n)
	}
	if n := answerNote(a, "user", true, "no"); !strings.Contains(n, "The person denied your request") || !strings.Contains(n, "Do not retry") {
		t.Fatalf("deny note %q", n)
	}
}
