package routing

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

func pageAt(t *testing.T, start string, h float32) *ui.Tester {
	t.Helper()
	a, _ := nuitest.App(t, sample.New(false), "en", start)
	return nuitest.Window(t, a.View, 1440, h)
}

func ys(t *testing.T, tt *ui.Tester, texts ...string) []float32 {
	t.Helper()
	var out []float32
	for _, s := range texts {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("%q not shown: %q", s, tt.Texts())
		}
		out = append(out, r.Y)
	}
	return out
}

// The routing page's sections in order: where requests go, the groups,
// the recent requests (SPEC §7); the subscriptions are the Quotas page's.
func TestSectionOrder(t *testing.T) {
	tt := pageAt(t, "/routing", 6000)
	y := ys(t, tt, "Where requests go", "Groups", "Recent requests")
	if y[1] <= y[0] || y[2] <= y[0] {
		t.Fatalf("the groups and the log are not under the flow: %v", y)
	}
	// The accounts are the Quotas page's alone.
	if tt.HasText("Found on this machine") {
		t.Error("the routing page still shows the subscriptions")
	}
}

// The log shows on opening: nothing unfolds in place (SPEC §0.3, §7).
func TestLogShown(t *testing.T) {
	tt := pageAt(t, "/routing", 6000)
	if !tt.HasText("Asked by") || !tt.HasText("Tokens") {
		t.Fatalf("the log is not shown: %q", tt.Texts())
	}
}

// The quota toggle is gone: the time range only counts requests, and says so.
func TestNoQuotaToggle(t *testing.T) {
	tt := pageAt(t, "/routing", 2000)
	for _, s := range []string{"5-hour quota ⇄", "Weekly quota ⇄"} {
		if tt.HasText(s) {
			t.Errorf("%q still shown", s)
		}
	}
}
