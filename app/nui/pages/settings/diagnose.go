package settings

import (
	"context"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// longBundle is where the preview suggests a file over the clipboard.
const longBundle = 30_000

// sheets opens the sheets a link asks for: ?diagnose=<conversation> (its
// "⋯"), ?report=1.
func (p *page) sheets() {
	ui.Watch(func() string { return p.Query("diagnose") }, func(id, _ string) {
		if id != "" {
			p.openDiag(id)
		}
	})
	ui.Watch(func() bool { return p.Query("report") != "" }, func(on, _ bool) {
		if on {
			p.openReport()
		}
	})
}

// diagnostics is this machine's log on disk (internal/applog through the
// client): whether it is kept and how much, its size, its folder, and
// the diagnostics a person copies into a report, shown before they are
// copied. On a phone: the switch and the copy only.
func (p *page) diagnostics() {
	phone := p.App.Platform().Phone
	log := ui.NewSignal(client.LoadLogSetting())
	save := func(change func(set *client.LogSetting)) {
		set := log.Peek()
		change(&set)
		if err := client.SaveLogSetting(set); err != nil {
			p.App.Toast(nui.T("Not saved: {0}", nui.ErrText(err)))
			return
		}
		log.Set(set)
	}
	head := nui.T("Diagnostics")
	if !has[client.SettingsAPI](p) {
		head = "" // no Storage card above it
	}
	group(head, func() {
		keep := nui.T("Keep a log")
		nui.SettingRow(keep, nui.T("The log records operations and errors only: no conversations, file contents or keys."), func() {
			nui.Toggle(func() bool { return !log.Get().Off }, func(on bool) { save(func(set *client.LogSetting) { set.Off = !on }) }).Label(keep)
		})
		if !phone {
			ui.Show(func() bool { return !log.Get().Off }, func() {
				tipRow(nui.T("Level"), nui.T("Detailed also records each request's route and each agent's start and stop, and returns to Normal after 24 hours."), func() {
					nui.Seg(func() string { return log.Get().Level }, nui.Opts(client.LogNormal, nui.T("Normal"), client.LogVerbose, nui.T("Detailed")), func(level string) {
						save(func(set *client.LogSetting) { set.Level = level })
					})
				})
			})
			nui.SettingRow(nui.T("On disk"), func() string {
				p.Workspace() // the size moves on as the rest of the page does
				return nui.T("{0} · kept 7 days, at most 20 MB", client.LogSize())
			}, func() {
				if r, ok := p.App.Backend().(nui.Revealer); ok {
					nui.Btn(nui.T("Open the log folder"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { r.Reveal(client.LogDir()) })
				}
			})
		}
		tipRow(nui.T("Diagnostic information"), nui.T("Paste it into a problem report. You see all of it before it is copied."), func() {
			nui.Btn(nui.T("Copy diagnostics…"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.openDiag("") })
		})
		tipRow(nui.T("Feedback"), nui.T("Report a problem on GitHub. You see everything in it first."), func() { // report.go
			nui.Btn(nui.T("Report a problem…"), "", nui.BtnDefault, nui.BtnSm).OnClick(p.openReport)
		})
	})
}

// gather reads the diagnostics, of a conversation or all ("").
func (p *page) gather(session string, then func(text string)) {
	version := p.App.Platform().ShellVersion
	var text string
	p.App.Do(func(ctx context.Context, src client.Source) error {
		text = client.Diagnostics(ctx, src, version, session)
		return nil
	}, func() { then(text) })
}

// preview is a long text shown before it goes anywhere.
func preview(text func() string) {
	kit.Well(ui.Text(text).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text2), s.Padding(8, 10), s.Width(s.Fill)), nui.RTab).Selectable()
}

// openDiag opens the preview of the diagnostics: everything that will be
// copied, how long it is, Copy, and Export… to a file on a desktop. Where
// the Hub is another machine, a device with full permission can add the
// Hub's.
func (p *page) openDiag(session string) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		mine, hub, asking, ready := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false), ui.NewSignal(false)
		ui.Watch(open.Get, func(on, _ bool) {
			if on {
				p.gather(session, func(text string) { mine.Set(text); ready.Set(true) })
			}
		})
		text := func() string {
			if hub.Get() != "" {
				return mine.Get() + "\n\n" + hub.Get()
			}
			return mine.Get()
		}
		size := func() int { return utf8.RuneCountInString(text()) }
		getHub := func() {
			asking.Set(true)
			var got string
			var err error
			p.App.Do(func(ctx context.Context, src client.Source) error {
				got, err = client.HubDiagnostics(ctx, src, session)
				return nil
			}, func() {
				hub.Set(got)
				asking.Set(false)
				if err != nil {
					p.App.Toast(nui.T("The Hub's diagnostics: {0}", nui.ErrText(err)))
				}
			})
		}
		fs, canSave := p.App.Backend().(nui.FileSaver)
		title := nui.T("Diagnostic information")
		if session != "" {
			title = nui.T("Diagnostics of this conversation")
		}
		clip := ui.Current().Clipboard()
		waiting := func() bool { return !ready.Get() }
		nui.Modal(open, title, 720, func(func()) {
			ui.Show(waiting, func() { nui.Faint(nui.T("Gathering…")) }, func() {
				ui.Column().Style(s.Gap(10), s.MinWidth(0)).Children(func() {
					nui.Faint(func() string {
						return nui.T("{0} characters. No conversation, file contents or keys are in it; emails are shortened.", size())
					})
					ui.Show(func() bool { return p.App.Settings().Source == "hub" }, func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							nui.Faint(nui.T("The Hub is another machine: copy its diagnostics there too.")).Style(s.Grow(1), s.MinWidth(0))
							ui.Show(func() bool { return hub.Get() == "" && nui.Can(p.App.Workspace(), "full") }, func() {
								nui.Btn(nui.T("Get the Hub's diagnostics"), "", nui.BtnDefault, nui.BtnSm).Disabled(asking).OnClick(getHub)
							})
						})
					})
					ui.Show(func() bool { return canSave && size() > longBundle }, func() {
						nui.Faint(nui.T("It is long: exporting it to a file may be easier."))
					})
					preview(text)
				})
			})
		}, func(done func()) {
			ui.Spacer()
			if canSave {
				nui.Btn(nui.T("Export…"), "", nui.BtnDefault, nui.BtnMd).Disabled(waiting).OnClick(func() {
					if path, err := fs.SaveFile("paddock-diagnostics.txt", []byte(text())); err != nil {
						p.App.Toast(nui.ErrText(err))
					} else if path != "" {
						p.App.Toast(nui.T("Saved to {0}", path))
						done()
					}
				})
			}
			nui.Btn(nui.T("Copy"), "", nui.BtnPrimary, nui.BtnMd).Disabled(waiting).OnClick(func() {
				clip.SetText(text())
				p.App.Toast(nui.T("Copied"))
				done()
			})
		})
	})
}
