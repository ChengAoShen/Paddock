package routing

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func pageAt(t *testing.T, start string, h int) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, h)
	for range 6 {
		tt.Frame()
	}
	return tt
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

// The sections keep one order whichever way the page is opened: where
// requests go, the subscriptions, the groups, the recent requests
// (PLAN-整修 3.6).
func TestSectionOrder(t *testing.T) {
	for _, start := range []string{"/routing", "/quotas", "/quotas?account=ollama/local"} {
		t.Run(start, func(t *testing.T) {
			tt := pageAt(t, start, 6000)
			y := ys(t, tt, "Where requests go", "Found on this machine", "Groups", "Recent requests")
			for i := 1; i < len(y); i++ {
				if y[i] <= y[i-1] {
					t.Fatalf("out of order at %d: %v", i, y)
				}
			}
		})
	}
}

// /quotas opens scrolled to the subscriptions: the flow is above the
// window, the subscriptions' heading at its top.
func TestQuotasAnchor(t *testing.T) {
	plain := pageAt(t, "/routing", 700)
	if r, ok := plain.Find("Where requests go"); !ok || r.Y < 0 {
		t.Fatalf("/routing does not start at the flow: %v %v", r, ok)
	}
	tt := pageAt(t, "/quotas", 700)
	r, ok := tt.Find("Found on this machine")
	if !ok || r.Y < 0 || r.Y > 400 {
		t.Fatalf("/quotas is not scrolled to the subscriptions: %v %v", r, ok)
	}
}

// The log is folded until its heading is clicked.
func TestLogFolded(t *testing.T) {
	tt := pageAt(t, "/routing", 6000)
	if tt.HasText("Latency") {
		t.Fatal("the log is open on opening")
	}
	if err := tt.Click("Recent requests"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Latency") {
		t.Fatalf("the log did not open: %q", tt.Texts())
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
