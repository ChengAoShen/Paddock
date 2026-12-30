package session

import (
	"testing"

	"paddock/app/client"
)

// Opening the conversation of an agent that is stuck takes it off what needs
// the person; what waits on an answer stays.
func TestOpenedIsSeen(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 3)
	n := func(id string) int { return len(client.AttentionForSession(a.Workspace(), id)) }
	if n("a-pv-kimi") != 1 || n("a-backend") == 0 {
		t.Fatalf("the sample: %d, %d", n("a-pv-kimi"), n("a-backend"))
	}
	waits := n("a-backend")
	for _, id := range []string{"a-pv-kimi", "a-backend"} {
		a.Go("/session/" + id)
		frames(tt, 5)
	}
	if n("a-pv-kimi") != 0 {
		t.Error("seen, it still needs the person")
	}
	if n("a-backend") != waits {
		t.Errorf("approvals went by being looked at: %d of %d", n("a-backend"), waits)
	}
}
