package client

import "testing"

// A session that failed, or whose agent exited by itself (shown as
// stopped), keeps its reason for the conversation; any other none.
func TestEndError(t *testing.T) {
	for _, c := range []struct{ status, err, want string }{
		{"error", "codex-acp: not found", "codex-acp: not found"},
		{"exited", "agent exited", "agent exited"},
		{"stopped", "stale", ""},
		{"idle", "stale", ""},
	} {
		if got := endError(c.status, c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.status, got, c.want)
		}
	}
}
