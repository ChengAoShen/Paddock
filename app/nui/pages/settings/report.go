package settings

import (
	"net/url"
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Report a problem (Settings › Diagnostics › Feedback, ⌘K, the Help
// menu: /settings?report=1): a sheet that shows exactly what a report
// holds (the version, the system, the diagnostics' summary, masked; the
// recent log only when ticked) and hands it to GitHub's issue form in the
// browser, the clipboard, or the mail app. Paddock sends nothing itself.

// reportBody is the text the GitHub form gets: what the sheet shows.
func reportBody(version, system, diag string, withLog bool) string {
	u, err := url.Parse(client.IssueLink(nui.T("Problem: "), version, system, client.ReportSummary(diag, withLog)))
	if err != nil {
		return ""
	}
	return u.Query().Get("body")
}

// openReport opens the sheet: what goes in, the log's tick, and the three
// ways out.
func (p *page) openReport() {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		diag, withLog, ready := ui.NewSignal(""), ui.NewSignal(false), ui.NewSignal(false)
		ui.Watch(open.Get, func(on, _ bool) {
			if on {
				p.gather("", func(text string) { diag.Set(text); ready.Set(true) })
			}
		})
		c := ui.Current()
		version, system := p.App.Platform().ShellVersion, runtime.GOOS+"/"+runtime.GOARCH
		summary := func() string { return client.ReportSummary(diag.Get(), withLog.Get()) }
		waiting := func() bool { return !ready.Get() }
		nui.Modal(open, nui.T("Report a problem"), 640, func(func()) {
			nui.Faint(nui.T("Paddock sends nothing itself: GitHub opens in your browser with this filled in, for you to read and submit."))
			ui.Show(waiting, func() { nui.Faint(nui.T("Gathering…")) }, func() {
				ui.Column().Style(s.Gap(10), s.MinWidth(0)).Children(func() {
					label := nui.T("Attach the recent log")
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						nui.CheckBox(withLog, label, nil)
						ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text))
					})
					preview(func() string { return reportBody(version, system, diag.Get(), withLog.Get()) })
				})
			})
		}, func(done func()) {
			if client.SupportEmail != "" {
				nui.Btn(nui.T("Email"), "", nui.BtnDefault, nui.BtnMd).Disabled(waiting).OnClick(func() {
					c.OpenURL(client.MailLink(nui.T("Paddock problem"), version, system, summary()))
				})
			}
			ui.Spacer()
			nui.Btn(nui.T("Copy diagnostics"), "", nui.BtnDefault, nui.BtnMd).Disabled(waiting).OnClick(func() {
				c.Clipboard().SetText(summary())
				p.App.Toast(nui.T("Copied"))
			})
			nui.Btn(nui.T("Open on GitHub"), "", nui.BtnPrimary, nui.BtnMd).Disabled(waiting).OnClick(func() {
				c.OpenURL(client.IssueLink(nui.T("Problem: "), version, system, summary()))
				done()
			})
		})
	})
}
