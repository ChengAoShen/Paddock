package browser

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// installSheet is the three-step guide for putting the Chrome extension in:
// open the extensions page, turn on Developer mode, load the folder.
type installSheet struct {
	open    bool
	hub     bool
	hb      client.HubBrowser
	dir     string // the unpacked folder (on the Hub's machine for a Hub)
	zip     string
	err     string
	busy    bool
	opened  bool // step 1 was done
	copied  bool
	revealD bool
}

func installState(p *nui.Page) *installSheet {
	return nui.StateOf(p.App, "browser.install", func() *installSheet { return &installSheet{} })
}

// installExtension opens the install guide; it prepares the extension's
// folder and zip first (on this computer), or asks the Hub to.
func installExtension(c *ui.Context, p *nui.Page, hub bool, hb client.HubBrowser) {
	s := installState(p)
	*s = installSheet{open: true, hub: hub, hb: hb}
	if hub {
		return
	}
	local := browserFactory(p.App).newBrowser
	p.App.Do(func(ctx context.Context, _ client.Source) error {
		b := local()
		dir, err := b.EnsureExtension()
		if err != nil {
			return err
		}
		zip := b.ExtensionZip()
		p.App.Update(func() { s.dir, s.zip = dir, zip })
		return nil
	}, func() { p.App.Reload(statusKey) })
}

// InstallSheet draws the guide while it is open. A page that can start
// Install draws it too (the sheet lives in the app's state).
func InstallSheet(c *ui.Context, p *nui.Page) {
	s := installState(p)
	if !s.open {
		return
	}
	nui.SheetDialog(c, &s.open, nui.T("Install the Chrome extension"), 520, func() {
		k := nui.Tok(c)
		ui.Column(c).Gap(14).Children(func() {
			step(c, 1, nui.T("Open the extensions page"), nui.T("Opens chrome://extensions in your everyday Chrome."), func() {
				label := nui.T("Open chrome://extensions")
				if s.opened {
					label = nui.T("Open it again")
				}
				if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnSm).Disabled(s.busy).Clicked() {
					openPage(p, s)
				}
			})
			step(c, 2, nui.T("Turn on Developer mode"), nui.T("It is the switch at the top right of that page."), func() {
				if nui.Btn(c, nui.T("Open it again"), "", nui.BtnDefault, nui.BtnSm).Disabled(s.busy).Clicked() {
					openPage(p, s)
				}
			})
			step(c, 3, nui.T("Load the folder"), nui.T("Click Load unpacked, then pick this folder."), func() {
				if s.dir != "" {
					ui.Text(c, homeRel.ReplaceAllString(s.dir, "~")).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Wrap().Tooltip(s.dir)
				}
				ui.Row(c).Gap(6).Wrap().Children(func() {
					if nui.Btn(c, nui.T("Copy folder path"), "content_copy", nui.BtnDefault, nui.BtnSm).Disabled(s.dir == "").Clicked() {
						c.Services().WriteClipboard(s.dir)
						s.copied = true
						p.App.Toast(nui.T("Copied"))
					}
					r, ok := p.App.Backend().(nui.Revealer)
					if !s.hub && ok {
						if nui.Btn(c, nui.T("Show the folder"), "folder", nui.BtnDefault, nui.BtnSm).Disabled(s.dir == "").Clicked() {
							r.Reveal(s.dir)
						}
						if nui.Btn(c, nui.T("Show the zip"), "folder", nui.BtnGhost, nui.BtnSm).Disabled(s.zip == "").Clicked() {
							r.Reveal(s.zip)
						}
					}
				})
			})
			if s.err != "" {
				nui.ErrorText(c, s.err)
			}
		})
	}, func() {
		if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
			s.open = false
			p.App.Reload(statusKey)
		}
	}, nui.Busy(s.busy))
}

func step(c *ui.Context, n int, title, hint string, actions func()) {
	k := nui.Tok(c)
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, itoa(n)).FontWeight(600).TextColor(k.Text2).Width(18).Shrink(0)
		ui.Column(c).Gap(6).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, title).FontWeight(600).TextColor(k.Text)
			ui.Text(c, hint).FontSize(nui.FSSm).TextColor(k.Text2).Wrap()
			actions()
		})
	})
}

func itoa(n int) string { return string(rune('0' + n)) }

// openPage opens chrome://extensions here, or asks the Hub to (it also
// readies the folder there).
func openPage(p *nui.Page, s *installSheet) {
	local := browserFactory(p.App).newBrowser
	s.busy, s.err = true, ""
	var hubDir string
	p.App.DoErr(func(ctx context.Context, _ client.Source) error {
		if s.hub {
			api, _ := s.hb.(client.BrowserExtensionAPI)
			if api == nil {
				return client.ErrUnsupported
			}
			st, err := api.InstallBrowserExtension(ctx)
			if st != nil {
				hubDir = st.ExtensionDir
			}
			return err
		}
		return local().OpenExtensionsPage(ctx)
	}, func(err error) {
		s.busy = false
		if err != nil {
			s.err = nui.ErrText(err)
			return
		}
		s.opened = true
		if hubDir != "" {
			s.dir = hubDir
		}
	})
}
