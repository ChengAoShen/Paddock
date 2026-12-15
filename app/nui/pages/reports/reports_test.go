package reports_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
)

// The report page shows every report with its buttons; Accept takes a
// done one, and the Secretary's proposals are there to confirm.
func TestReportPage(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
	m.SetSecretary(true)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/reports", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.View, 1440, 6000)
	for range 4 {
		tt.Frame()
	}
	for _, s := range []string{"Reports", "Needs you", "Send back…", "Reply…", "Open conversation", "Handled", "For you to confirm", "Proposed retry", "Proposed rule"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the page", s)
		}
	}
	// the page's "need you" is the one number the sidebar shows
	if want := fmt.Sprintf("Needs your attention · %d", client.NeedsYouOf(a.Workspace())); !tt.HasText(want) || !strings.Contains(strings.Join(tt.Texts(), "\n"), fmt.Sprintf("· %d need you", client.NeedsYouOf(a.Workspace()))) {
		t.Errorf("the counts differ: want %q and the same in the head: %q", want, tt.Texts())
	}
	// Needs you first, then the agents' reports, then the Secretary's
	// parts: the page is for reading the team's reports.
	need, _ := tt.Find("Needs you")
	handled, _ := tt.Find("Handled")
	accept, _ := tt.Find("Accept")
	if !(need.Y < accept.Y && accept.Y < handled.Y) {
		t.Errorf("order: needs you %v, a report %v, the Secretary %v", need.Y, accept.Y, handled.Y)
	}
	if err := tt.Click("Accept"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	rs, _ := m.Reports(context.Background(), 0)
	accepted := 0
	for _, r := range rs {
		if r.State == client.ReportAccepted {
			accepted++
		}
	}
	if accepted != 2 { // the sample's one, and the one just accepted
		t.Fatalf("accepted %d", accepted)
	}
}
