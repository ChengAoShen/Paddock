package session

import (
	"strings"
	"testing"

	"paddock/app/nui"
)

// In columns, the approval line is on the column whose own agent waits,
// and on the lead's for the team; a member that waits for nothing has
// none (it was the team's line on every column).
func TestApprovalStripPerColumn(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1800, 900)
	tt.Frame()
	for _, id := range []string{"a-backend", "a-tests"} {
		nui.OpenBeside(a, id)
		frames(tt, 3)
	}
	var lines []string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Waiting for your approval: ") || strings.Contains(s, " is waiting for your approval: ") {
			lines = append(lines, s)
		}
	}
	// The lead's (the team's six) and Backend's (its three, less the one
	// whose card is in view); none on the
	// test runner's, which waits for nothing.
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "· 5 more") || !strings.HasSuffix(lines[1], "· 1 more") {
		t.Fatalf("approval lines %q", lines)
	}
}
