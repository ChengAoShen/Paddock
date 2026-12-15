package quotas

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// How Paddock ran Claude Code last (interactive or -p) is not shown: it
// picks and goes back by itself, and nothing on the card lets a person
// change it.
func TestRunModeIsNotShown(t *testing.T) {
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(printSample{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Claude Max") {
		t.Fatalf("no Claude card: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "-p") || strings.Contains(s, "Interactive mode") {
			t.Errorf("the card says %q", s)
		}
	}
}
