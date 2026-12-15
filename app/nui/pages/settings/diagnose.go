package settings

import (
	"context"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// diagState is the Diagnostics section's own: the preview being shown.
type diagState struct {
	open    bool
	loading bool
	text    string
	session string // the conversation it is about
	hub     string // the Hub's diagnostics, once fetched
	hubBusy bool
	asked   string // the ?diagnose= already opened
}

// longBundle is where the preview suggests a file over the clipboard.
const longBundle = 30_000

// diagnostics is this machine's log on disk (internal/applog through the
// client): whether it is kept and how much, its size, its folder, and
// the diagnostics a person copies into a report, shown before they are
// copied. A conversation's "⋯" opens it with ?diagnose=<id>. On a phone:
// the switch and the copy only.
func diagnostics(c *ui.Context, p *nui.Page) {
	box := ui.Column(c)
	st := ui.Local(box, "settings:diag", func() diagState { return diagState{} })
	rep := ui.Local(box, "settings:report", func() reportState { return reportState{} })
	pf := p.App.Platform()
	if id := p.Query("diagnose"); id != "" && st.asked != id {
		st.asked = id
		openDiag(p, st, id)
	}
	box.Children(func() {
		s := client.LoadLogSetting()
		head := nui.T("Diagnostics")
		if !hasSource(p) {
			head = "" // no Storage card above it
		}
		group(c, head, func() {
			nui.SettingRow(c, nui.T("Keep a log"), nui.T("The log records operations and errors only: no conversations, file contents or keys."), func() {
				on := !s.Off
				if nui.Toggle(c, &on).Label(nui.T("Keep a log")).Changed() {
					s.Off = !on
					saveLog(p, s)
				}
			})
			if !s.Off && !pf.Phone {
				tipRow(c, nui.T("Level"), nui.T("Detailed also records each request's route and each agent's start and stop, and returns to Normal after 24 hours."), func() {
					lv := s.Level
					if nui.Seg(c, &lv, nui.Opts(client.LogNormal, nui.T("Normal"), client.LogVerbose, nui.T("Detailed"))).Changed() {
						s.Level = lv
						saveLog(p, s)
					}
				})
			}
			if !pf.Phone {
				nui.SettingRow(c, nui.T("On disk"), nui.T("{0} · kept 7 days, at most 20 MB", client.LogSize()), func() {
					if r, ok := p.App.Backend().(nui.Revealer); ok {
						if nui.Btn(c, nui.T("Open the log folder"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
							r.Reveal(client.LogDir())
						}
					}
				})
			}
			tipRow(c, nui.T("Diagnostic information"), nui.T("Paste it into a problem report. You see all of it before it is copied."), func() {
				if nui.Btn(c, nui.T("Copy diagnostics…"), "", nui.BtnDefault, nui.BtnSm).Disabled(st.loading).Clicked() {
					openDiag(p, st, "")
				}
			})
			feedbackRow(c, p, rep) // report.go
		})
		diagDialog(c, p, st)
		reportSheet(c, p, rep)
	})
}

func saveLog(p *nui.Page, s client.LogSetting) {
	if err := client.SaveLogSetting(s); err != nil {
		p.App.Toast(nui.T("Not saved: {0}", nui.ErrText(err)))
	}
}

// openDiag gathers the diagnostics and opens the preview.
func openDiag(p *nui.Page, st *diagState, session string) {
	*st = diagState{open: true, loading: true, session: session, asked: st.asked}
	version := p.App.Platform().ShellVersion
	var text string
	p.App.Do(func(ctx context.Context, s client.Source) error {
		text = client.Diagnostics(ctx, s, version, session)
		return nil
	}, func() { st.text, st.loading = text, false })
}

// diagDialog is the preview: everything that will be copied, how long it
// is, Copy, and Export… to a file on a desktop. Where the Hub is another
// machine, a device with full permission can add the Hub's.
func diagDialog(c *ui.Context, p *nui.Page, st *diagState) {
	if !st.open {
		return
	}
	k := nui.Tok(c)
	text := st.text
	if st.hub != "" {
		text += "\n\n" + st.hub
	}
	n := utf8.RuneCountInString(text)
	remote := p.App.Settings().Source == "hub"
	full := nui.Can(p.Workspace(), "full")
	fs, canSave := p.App.Backend().(nui.FileSaver)
	title := nui.T("Diagnostic information")
	if st.session != "" {
		title = nui.T("Diagnostics of this conversation")
	}
	nui.Modal(c, &st.open, title, 720, func() {
		if st.loading {
			nui.Faint(c, nui.T("Gathering…"))
			return
		}
		nui.Faint(c, nui.T("{0} characters. No conversation, file contents or keys are in it; emails are shortened.", n))
		if remote {
			ui.Row(c).Gap(8).Children(func() {
				nui.Faint(c, nui.T("The Hub is another machine: copy its diagnostics there too.")).Grow(1).MinWidth(0)
				if full && st.hub == "" {
					if nui.Btn(c, nui.T("Get the Hub's diagnostics"), "", nui.BtnDefault, nui.BtnSm).Disabled(st.hubBusy).Clicked() {
						getHub(p, st)
					}
				}
			})
		}
		if canSave && n > longBundle {
			nui.Faint(c, nui.T("It is long: exporting it to a file may be easier."))
		}
		kit.Well(c, ui.Text(c, text).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Padding(8, 10), nui.RTab).Selectable().FillWidth()
	}, func() {
		ui.Spacer(c)
		if canSave && nui.Btn(c, nui.T("Export…"), "", nui.BtnDefault, nui.BtnMd).Disabled(st.loading).Clicked() {
			if path, err := fs.SaveFile("paddock-diagnostics.txt", []byte(text)); err != nil {
				p.App.Toast(nui.ErrText(err))
			} else if path != "" {
				p.App.Toast(nui.T("Saved to {0}", path))
				st.open = false
			}
		}
		if nui.Btn(c, nui.T("Copy"), "", nui.BtnPrimary, nui.BtnMd).Disabled(st.loading).Clicked() {
			c.Services().WriteClipboard(text)
			p.App.Toast(nui.T("Copied"))
			st.open = false
		}
	})
}

// getHub adds the Hub's own diagnostics (full permission).
func getHub(p *nui.Page, st *diagState) {
	st.hubBusy = true
	var text string
	var err error
	p.App.Do(func(ctx context.Context, s client.Source) error {
		text, err = client.HubDiagnostics(ctx, s, st.session)
		return nil
	}, func() {
		st.hub, st.hubBusy = text, false
		if err != nil {
			p.App.Toast(nui.T("The Hub's diagnostics: {0}", nui.ErrText(err)))
		}
	})
}
