package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// On the sample at 1440: the Secretary Bot is off, so its card is as tall
// as its line and input and the Project overview sits under it near the
// top; the organization widget names its project above the graph and
// counts the other projects.
func TestOverviewIdleBotAndOrgLabel(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/home")
	if w := a.Workspace(); w.Secretary != nil && w.Secretary.Enabled && w.Secretary.Last != "" {
		t.Skip("the sample's Bot talks")
	}
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	po, ok := tt.Find("Project overview")
	if !ok {
		t.Fatalf("no Project overview: %q", tt.Texts())
	}
	if po.Y > 420 {
		t.Errorf("Project overview at y %.0f: the idle Bot still fills its column", po.Y)
	}
	if !tt.HasText("+2 projects") {
		t.Errorf("no +N projects on the organization widget: %q", tt.Texts())
	}
}
