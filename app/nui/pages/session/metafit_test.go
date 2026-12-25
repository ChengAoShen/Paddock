package session

import (
	"strings"
	"testing"

	"paddock/app/nui/nuitest"
)

// The line under the name says the machine, the account and the context use;
// the program and the model are the composer's alone (B22). It never turns
// into "…", and how the conversation reaches its models is in its tooltip.
func TestMetaLineShows(t *testing.T) {
	for _, w := range []float32{1440, 2400} {
		a, _ := newApp(t, "/session/a-lead", false)
		tt := win(t, a, w, 900)
		r, ok := tt.Find("Studio Mac · Claude Max")
		if !ok || r.W < 100 {
			t.Errorf("%v: no meta line (%v): %q", w, r, tt.Texts())
		}
		nuitest.Gone(t, tt, "Quota pool")
		for _, x := range tt.AccessAll() {
			if strings.Contains(x.Name, "Opus") && x.Bounds.X > 230 && x.Bounds.Y < 140 {
				t.Errorf("%v: the header says the model: %q", w, x.Name)
			}
		}
	}
}
