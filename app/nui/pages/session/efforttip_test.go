package session

import (
	"strings"
	"testing"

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
		if !strings.Contains(pill.Description, "Effort: "+level) {
			t.Errorf("at %d the icon-only pill's tooltip is %q, want the level %q", w, pill.Description, level)
		}
	}
	if !narrowSeen {
		t.Fatal("no width showed the effort pill as its icon only")
	}
}
