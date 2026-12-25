package routing

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// The desktop log shows 50 rows with 显示更多 (+50, 200 at most) inside a
// card that scrolls.
func TestRecentRequestsPaged(t *testing.T) {
	a, _ := nuitest.App(t, logSource{sample.New(false)}, "en", "/routing")
	tt := nuitest.Window(t, a.View, 1440, 900)
	if !tt.HasText("Show more") {
		t.Fatalf("no Show more: %q", tt.Texts())
	}
	for i := 0; i < 3; i++ { // 50 → 100 → 150 → 200
		tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 5000) // the page down to the log
		nuitest.Settle(tt)
		r, ok := tt.Find("Recent requests")
		if !ok {
			t.Fatal("no Recent requests")
		}
		for range 40 { // the card scrolls inside itself
			tt.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + 200}, 0, 3000)
			nuitest.Settle(tt)
		}
		nuitest.Click(t, tt, "Show more")
		nuitest.Settle(tt)
	}
	if tt.HasText("Show more") {
		t.Errorf("still more after 200 rows")
	}
}

type logSource struct{ *sample.Mock }

func (s logSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err == nil && len(w.RouteLog) > 0 {
		base := time.Now()
		for n := len(w.RouteLog); len(w.RouteLog) < 300; {
			e := w.RouteLog[len(w.RouteLog)%n]
			e.Time = base.Add(-time.Duration(len(w.RouteLog)) * time.Second)
			w.RouteLog = append(w.RouteLog, e)
		}
	}
	return w, err
}
