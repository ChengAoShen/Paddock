package routing

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func pageAt(t *testing.T, start string, h int) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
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
