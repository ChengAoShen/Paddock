//go:build !js

package pagetest

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// A pinch's small steps within one frame add up on the timeline, as on
// the graph: five steps of 1.2 zoom as far as one of 1.2⁵.
func TestTimelinePinchAddsUp(t *testing.T) {
	nui.SetLang("en")
	shot := func(steps []float32) []string {
		a, _ := newApp(t, "/board?view=timeline")
		tt := ui.NewTester(a.View, 1440, 900)
		for range 3 {
			tt.Frame()
		}
		tt.Key(ui.Cmd, ui.Key0) // the zoom is kept while the app runs: start each from the fit
		for range 3 {
			tt.Frame()
		}
		before := tt.Texts()
		for _, s := range steps {
			tt.Pinch(ui.Point{X: 900, Y: 400}, s)
		}
		for range 3 {
			tt.Frame()
		}
		after := tt.Texts()
		if slices.Equal(before, after) {
			t.Fatalf("pinching %v changed nothing", steps)
		}
		return after
	}
	many := shot([]float32{1.2, 1.2, 1.2, 1.2, 1.2})
	one := shot([]float32{1.2 * 1.2 * 1.2 * 1.2 * 1.2})
	ruler := func(ts []string) []string {
		var out []string
		for _, s := range ts {
			if len(s) == 8 && (s[6:] == "AM" || s[6:] == "PM") {
				out = append(out, s)
			}
		}
		return out
	}
	if !slices.Equal(ruler(many), ruler(one)) {
		t.Fatalf("steps did not add up:\n%q\n%q", ruler(many), ruler(one))
	}
}
