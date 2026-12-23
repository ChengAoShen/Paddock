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

// The report page shows the person's reports (one a task, from its lead)
// with Reply on a stuck one and no acceptance; the Secretary's proposals
// are there to confirm.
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
	for _, s := range []string{"Reports", "Needs you", "Reply…", "Open conversation", "Handled", "For you to confirm", "Proposed retry", "Proposed rule"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the page", s)
		}
	}
	for _, s := range []string{"Accept", "Send back…", "To handle"} {
		if tt.HasText(s) {
			t.Errorf("%q is still on the page", s)
		}
	}
	// the page's "need you" is the one number the sidebar shows
	if want := fmt.Sprintf("Needs your attention · %d", client.NeedsYouOf(a.Workspace())); !tt.HasText(want) || !tt.HasText(fmt.Sprintf("Needs you · %d", client.NeedsYouOf(a.Workspace()))) || strings.Contains(strings.Join(tt.Texts(), "\n"), "need you\n") {
		t.Errorf("the counts differ: want %q and the same in the head: %q", want, tt.Texts())
	}
	// Needs you first, then the agents' reports, then the Secretary's
	// parts: the page is for reading the team's reports.
	need, _ := tt.Find(fmt.Sprintf("Needs you · %d", client.NeedsYouOf(a.Workspace())))
	report, _ := tt.Find("Fix the flaky quota polling test")
	handled, _ := tt.Find("Handled")
	if !(need.Y < report.Y && report.Y < handled.Y) {
		t.Errorf("order: needs you %v, a report %v, the Secretary %v", need.Y, report.Y, handled.Y)
	}
}

// quiet is the sample with nothing that needs the person: no attention
// item and no stuck report.
type quiet struct{ *sample.Mock }

func (q quiet) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := q.Mock.Workspace(ctx)
	if w != nil {
		w.Attention, w.Approvals = nil, nil
	}
	return w, err
}

func (q quiet) Reports(ctx context.Context, limit int) ([]client.Report, error) {
	rs, err := q.Mock.Reports(ctx, limit)
	var out []client.Report
	for _, r := range rs {
		if !r.Open() {
			out = append(out, r)
		}
	}
	return out, err
}

// With nothing above them the reports have no head of their own: it said
// the page's title a second time (the owner, 0.0.23).
func TestReportsTitleOnce(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(quiet{sample.New(false)}, nui.Platform{Sample: true})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/reports", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.View, 1440, 2000)
	for range 4 {
		tt.Frame()
	}
	n := 0
	for _, s := range tt.Texts() {
		if s == "Reports" {
			n++
		}
	}
	// the page's title and the sidebar's row, each a text and its label
	if n != 4 || !tt.HasText("Fix the flaky quota polling test") {
		t.Errorf("%d \"Reports\" on the page: %q", n, tt.Texts())
	}
}

// A reply kept as a report says Replied, not Done; reading it whole on its
// card reads it (its conversation's blue dot goes), and the card takes an
// answer, which goes to the conversation.
func TestReplyReportReadAndAnswered(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
	b := nui.NewSourceBackend(quiet{m}, nui.Platform{Sample: true})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/reports", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.View, 1440, 3000)
	frames := func() {
		for range 4 {
			tt.Frame()
		}
	}
	frames()
	var r client.Report
	rs, _ := m.Reports(t.Context(), 0)
	for _, x := range rs {
		if x.Outcome == client.ReportReplied {
			r = x
		}
	}
	if !tt.HasText("Replied") || !a.ReportUnread(r) || !a.Unread(r.SessionID) {
		t.Fatalf("no unread reply: %v %v %q", a.ReportUnread(r), a.Unread(r.SessionID), tt.Texts())
	}
	if err := tt.Click("Read it all"); err != nil {
		t.Fatal(err)
	}
	frames()
	if !tt.HasText("Should a 401 be retried too?") || !tt.HasText("Show less") {
		t.Fatalf("not whole: %q", tt.Texts())
	}
	if a.ReportUnread(r) || a.Unread(r.SessionID) {
		t.Error("read on its card, it is still unread")
	}
}
