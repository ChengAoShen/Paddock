package reports_test

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/reports"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

// The report page shows the person's reports (one a task, from its lead)
// with Reply on a stuck one and no acceptance; the Secretary's proposals
// are there to confirm.
func TestReportPage(t *testing.T) {
	m := sample.New(false)
	m.SetSecretary(true)
	a, _ := nuitest.App(t, m, "en", "/reports")
	tt := nuitest.Window(t, a.View, 1440, 6000)
	nuitest.Want(t, tt, "Reports", "Needs you", "Reply…", "Open conversation", "Goals", "Secretary Bot", "For you: Decide what browsers without WebAuthn get.")
	nuitest.Gone(t, tt, "Accept", "Send back…", "To handle")
	// the page's "need you" is the one number the sidebar shows
	needs := fmt.Sprintf("Needs you · %d", client.NeedsYouOf(a.Workspace()))
	nuitest.Want(t, tt, needs, fmt.Sprintf("Needs your attention · %d", client.NeedsYouOf(a.Workspace())))
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "need you\n") {
		t.Errorf("the count is said twice: %q", tt.Texts())
	}
	// Needs you first, then the agents' reports.
	need, _ := tt.Find(needs)
	report, _ := tt.Find("Fix the flaky quota polling test")
	if need.Y >= report.Y {
		t.Errorf("order: needs you %v, a report %v", need.Y, report.Y)
	}
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
	// The Secretary Bot's row shows its parts; a proposal answered goes.
	choose(t, tt, "Secretary Bot")
	nuitest.Want(t, tt, "Handled", "For you to confirm", "Proposed retry", "Proposed rule")
	n := len(client.ProposalItems(a.Workspace()))
	nuitest.Click(t, tt, "Confirm")
	a.Refresh()
	nuitest.Settle(tt)
	if left := len(client.ProposalItems(a.Workspace())); left != n-1 {
		t.Errorf("%d proposals of %d left after one was confirmed", left, n)
	}
}

// choose presses a row of the page's list.
func choose(t *testing.T, tt *ui.Tester, title string) {
	t.Helper()
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleButton && x.Name == title && x.Bounds.X > 200 && x.Bounds.X < 400 && x.Bounds.W > 250 {
			tt.ClickAt(ui.Point{X: x.Bounds.X + x.Bounds.W/2, Y: x.Bounds.Y + x.Bounds.H/2})
			nuitest.Settle(tt)
			return
		}
	}
	t.Fatalf("no row %q in %q", title, tt.Texts())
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
	a, _ := nuitest.App(t, quiet{sample.New(false)}, "en", "/reports")
	tt := nuitest.Window(t, a.View, 1440, 2000)
	n := 0
	for _, s := range tt.Texts() {
		if s == "Reports" {
			n++
		}
	}
	// the page's title, a text and its label, and the sidebar's row
	if n != 3 || !tt.HasText("Fix the flaky quota polling test") {
		t.Errorf("%d \"Reports\" on the page: %q", n, tt.Texts())
	}
}

// answered keeps what the person's answers sent.
type answered struct {
	quiet
	to, text string
}

func (x *answered) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	x.to, x.text = id, in.Text
	return x.quiet.Prompt(ctx, id, in)
}

// A reply kept as a report says Replied, not Done; choosing it
// reads it (its conversation's blue dot goes), and the card takes an
// answer, which goes to the conversation.
func TestReplyReportReadAndAnswered(t *testing.T) {
	m := &answered{quiet: quiet{sample.New(false)}}
	a, _ := nuitest.App(t, m, "en", "/reports")
	tt := nuitest.Window(t, a.View, 1440, 3000)
	var r client.Report
	rs, _ := m.Reports(t.Context(), 0)
	for _, x := range rs {
		if x.Outcome == client.ReportReplied {
			r = x
		}
	}
	if !a.ReportUnread(r) || !a.Unread(r.SessionID) {
		t.Fatalf("no unread reply: %v %v %q", a.ReportUnread(r), a.Unread(r.SessionID), tt.Texts())
	}
	choose(t, tt, r.Title())
	nuitest.Want(t, tt, "Replied", "Should a 401 be retried too?", "Result", r.Brief.How, "For you", r.Brief.Next)
	if a.ReportUnread(r) || a.Unread(r.SessionID) {
		t.Error("read on its card, it is still unread")
	}
	nuitest.Click(t, tt, "Reply…")
	tt.Type("Yes, once")
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Send")
	if m.text != "Yes, once" || m.to == "" {
		t.Errorf("the answer went as %q to %q", m.text, m.to)
	}
	nuitest.Want(t, tt, "Sent")
}

// The Overview's widget at each size, and the pictures of the page
// (NUI_SHOTS).
func TestReportWidgetAndShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	m := sample.New(false)
	m.SetSecretary(true)
	kind, ok := nui.WidgetKindOf("reports")
	if !ok {
		t.Fatal("no reports widget")
	}
	nui.Register(nui.PageDef{Head: "widgets", Title: "Widgets", View: func(p *nui.Page) {
		ui.Column().Children(func() {
			for _, size := range kind.Sizes {
				kind.Draw(p, nil, size[0], size[1])
			}
		})
	}})
	a, _ := nuitest.App(t, m, "zh", "/widgets")
	tt := nuitest.Window(t, a.View, 1440, 1400)
	nuitest.Want(t, tt, nui.T("Needs you"), nui.T("Stuck"))
	nuitest.Shot(t, tt, dir, "reports-widget")
	a.Go("/reports")
	tt.Resize(1440, 1000)
	nuitest.Settle(tt)
	nuitest.Shot(t, tt, dir, "reports")
	tt.Resize(1440, 1900)
	nuitest.Settle(tt)
	choose(t, tt, "额度查询失败时自动重试")
	nuitest.Shot(t, tt, dir, "reports-reply")
	tt.Resize(860, 900)
	nuitest.Settle(tt)
	nuitest.Shot(t, tt, dir, "reports-narrow")
	ph, _ := nuitest.App(t, m, "zh", "/reports", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	pt := nuitest.Window(t, ph.PhoneView("/reports"), 402, 3600)
	nuitest.Want(t, pt, "新目标")
	nuitest.Shot(t, pt, dir, "reports-phone")
	po := nuitest.Window(t, ph.PhoneView("/reports/r-s-a-retry"), 402, 900)
	nuitest.Want(t, po, "poll() 现在会重试三次，间隔逐次加长。")
	nuitest.Shot(t, po, dir, "reports-phone-one")
}

// An approval on the report page says who asks and for which task (B11);
// a report has no number of its own (B25).
func TestNeedSaysWho(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/reports")
	tt := nuitest.Window(t, a.View, 1440, 6000)
	w := a.Workspace()
	for _, ap := range w.Approvals {
		if ap.Command == "" || ap.RoutedTo != "" {
			continue
		}
		choose(t, tt, cmp.Or(ap.Title, ap.Command))
		cmd, ok := tt.Find(ap.Command)
		if !ok {
			continue
		}
		for _, x := range tt.AccessAll() {
			if x.Name == ap.Agent && x.Bounds.Y < cmd.Y && cmd.Y-x.Bounds.Y < 80 {
				return
			}
		}
		t.Errorf("%q does not say it is %s's", ap.Command, ap.Agent)
	}
	t.Error("no approval found")
}
