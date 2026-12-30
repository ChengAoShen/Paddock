package session

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// When the effort pill shows only its icon, its tooltip names the level.
func TestEffortTipNamesLevel(t *testing.T) {
	narrowSeen := false
	for _, w := range []int{1440, 770, 660, 590, 540, 500, 440} {
		a, _ := newAppOn(t, idle, "/session/a-lead", false)
		tt := window(t, a.View, float32(w), 900)
		frames(tt, 3)
		var pill *ui.AccessInfo
		for _, x := range tt.AccessAll() {
			if strings.HasPrefix(x.Name, "Effort: ") {
				pill = &x
				break
			}
		}
		if pill == nil {
			continue
		}
		level := strings.TrimPrefix(pill.Name, "Effort: ")
		if r, ok := tt.Find(level); ok && r.W > 0 {
			continue // the level shows on the pill
		}
		narrowSeen = true
		b := pill.Bounds
		tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		for range 80 { // the tooltip's delay
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		if !slices.Contains(tt.Texts(), "Effort: "+level) {
			t.Errorf("at %d no tooltip names the icon-only pill's level %q", w, level)
		}
	}
	if !narrowSeen {
		t.Fatal("no width showed the effort pill as its icon only")
	}
}
