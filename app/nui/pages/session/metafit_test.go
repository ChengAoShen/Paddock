package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The header's meta line drops its last items whole where the room is
// short, keeping the program's name, instead of turning into "…".
func TestFitParts(t *testing.T) {
	parts := []string{"Claude Code", "This machine", "paddock/abc", "1.2M tokens", "me@example.com"}
	w := func(s string) float32 { return float32(len(s)) * 6 }
	for _, c := range []struct {
		room float32
		want string
	}{
		{1000, "Claude Code · This machine · paddock/abc · 1.2M tokens · me@example.com"},
		{float32(len("Claude Code · This machine · paddock/abc")) * 6, "Claude Code · This machine · paddock/abc"},
		{100, "Claude Code"},
		{10, "Claude Code"},
	} {
		if got := strings.Join(fitParts(parts, c.room, w), " · "); got != c.want {
			t.Errorf("room %v: %q, want %q", c.room, got, c.want)
		}
	}
	if got := fitParts(nil, 10, w); len(got) != 0 {
		t.Errorf("none: %q", got)
	}
}

// In the sample's crowded header the line never turns into "…" (it was
// squeezed to nothing beside the route and the context use): its words go
// whole, or show whole where there is the room.
func TestMetaLineShows(t *testing.T) {
	for _, size := range []int{1440, 2400} {
		a, _ := newApp(t, "/session/a-lead", false)
		tt := ui.NewTester(a.View, size, 900)
		for range 3 {
			tt.Frame()
		}
		shown := false
		for _, x := range tt.AccessAll() {
			if !strings.HasPrefix(x.Name, "Claude Code") || x.Bounds.Y < 80 || x.Bounds.Y > 110 || x.Role == ui.RoleImage {
				continue
			}
			if x.Bounds.W == 0 || x.Bounds.H == 0 {
				t.Errorf("%d: the meta line %q is squeezed to nothing", size, x.Name)
			}
			shown = true
		}
		if size == 2400 && !shown {
			t.Errorf("%d: no meta line where there is the room: %q", size, tt.Texts())
		}
		if tt.HasText("Quota pool") {
			t.Errorf("%d: the route is on the line, not in its tooltip", size)
		}
	}
}
