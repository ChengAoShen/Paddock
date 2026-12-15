package settings

import (
	"context"
	"net/url"
	"runtime"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Report a problem (Settings › Diagnostics › Feedback, ⌘K, the Help
// menu: /settings?report=1): a sheet that shows exactly what a report
// holds (the version, the system, the diagnostics' summary, masked; the
// recent log only when ticked) and hands it to GitHub's issue form in the
// browser, the clipboard, or the mail app. Paddock sends nothing itself.

type reportState struct {
	open, loading bool
	diag          string // the diagnostics gathered (client.Diagnostics)
	withLog       bool
	asked         bool // ?report=1 already opened
}

// reportFacts are the version and system a report names.
func reportFacts(p *nui.Page) (version, system string) {
	return p.App.Platform().ShellVersion, runtime.GOOS + "/" + runtime.GOARCH
}

// reportBody is the text the GitHub form gets: what the sheet shows.
func reportBody(version, system, diag string, withLog bool) string {
	u, err := url.Parse(client.IssueLink(nui.T("Problem: "), version, system, client.ReportSummary(diag, withLog)))
	if err != nil {
		return ""
	}
	return u.Query().Get("body")
}

func openReport(p *nui.Page, st *reportState) {
	*st = reportState{open: true, loading: true, asked: st.asked}
	version := p.App.Platform().ShellVersion
	var text string
	p.App.Do(func(ctx context.Context, s client.Source) error {
		text = client.Diagnostics(ctx, s, version, "")
		return nil
	}, func() { st.diag, st.loading = text, false })
}

// feedbackRow is the Diagnostics card's row that opens the sheet.
func feedbackRow(c *ui.Context, p *nui.Page, st *reportState) {
	if p.Query("report") != "" && !st.asked {
		st.asked = true
		openReport(p, st)
	}
	tipRow(c, nui.T("Feedback"), nui.T("Report a problem on GitHub. You see everything in it first."), func() {
		if nui.Btn(c, nui.T("Report a problem…"), "", nui.BtnDefault, nui.BtnSm).Disabled(st.loading).Clicked() {
			openReport(p, st)
		}
	})
}

// reportSheet is the sheet: what goes in, the log's tick, and the three
// ways out.
func reportSheet(c *ui.Context, p *nui.Page, st *reportState) {
	if !st.open {
		return
	}
	k := nui.Tok(c)
	version, system := reportFacts(p)
	nui.Modal(c, &st.open, nui.T("Report a problem"), 640, func() {
		nui.Faint(c, nui.T("Paddock sends nothing itself: GitHub opens in your browser with this filled in, for you to read and submit."))
		if st.loading {
			nui.Faint(c, nui.T("Gathering…"))
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			nui.CheckBox(c, &st.withLog, nui.T("Attach the recent log"))
			ui.Text(c, nui.T("Attach the recent log")).FontSize(nui.FSSm).TextColor(k.Text)
		})
		kit.Well(c, ui.Text(c, reportBody(version, system, st.diag, st.withLog)).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).
			Padding(8, 10), nui.RTab).Selectable().FillWidth()
	}, func() {
		if client.SupportEmail != "" && nui.Btn(c, nui.T("Email"), "", nui.BtnDefault, nui.BtnMd).Disabled(st.loading).Clicked() {
			c.OpenURL(client.MailLink(nui.T("Paddock problem"), version, system, client.ReportSummary(st.diag, st.withLog)))
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Copy diagnostics"), "", nui.BtnDefault, nui.BtnMd).Disabled(st.loading).Clicked() {
			c.Services().WriteClipboard(client.ReportSummary(st.diag, st.withLog))
			p.App.Toast(nui.T("Copied"))
		}
		if nui.Btn(c, nui.T("Open on GitHub"), "", nui.BtnPrimary, nui.BtnMd).Disabled(st.loading).Clicked() {
			c.OpenURL(client.IssueLink(nui.T("Problem: "), version, system, client.ReportSummary(st.diag, st.withLog)))
			st.open = false
		}
	})
}
