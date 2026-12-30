package browser

import (
	"context"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// openInstall opens the guide for putting the Chrome extension in. From the
// store: its page, then the pairing code. By hand, in three steps: open the
// extensions page, turn on Developer mode, load the folder, which is readied
// on this computer, or by the Hub on its own as its page opens.
func openInstall(p *nui.Page, hub bool, hb client.HubBrowser) {
	local := factoryOf(p.App).newBrowser
	p.OpenDialog(func(open *ui.Signal[bool]) {
		dir, zip := ui.NewSignal(""), ui.NewSignal("") // the unpacked folder (on the Hub's machine for a Hub)
		opened, busy, failed := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")
		// This machine's Chrome takes it from the store. A Hub's is loaded
		// there by hand, and so is it here where the store cannot be used.
		byHand := ui.NewSignal(hub)
		ready := func() {
			p.App.Do(func(ctx context.Context, _ client.Source) error {
				b := local()
				d, err := b.EnsureExtension()
				if err != nil {
					return err
				}
				z := b.ExtensionZip()
				p.App.Update(func() { dir.Set(d); zip.Set(z) })
				return nil
			}, func() { p.App.Reload(statusKey) })
		}
		store := func() {
			busy.Set(true)
			failed.Set("")
			p.App.DoErr(func(ctx context.Context, _ client.Source) error { return local().OpenStorePage(ctx) }, func(err error) {
				busy.Set(false)
				if err != nil {
					failed.Set(nui.ErrText(err))
				}
			})
		}
		// openPage opens chrome://extensions here, or asks the Hub to (it
		// also readies the folder there).
		openPage := func() {
			busy.Set(true)
			failed.Set("")
			var hubDir string
			p.App.DoErr(func(ctx context.Context, _ client.Source) error {
				if !hub {
					return local().OpenExtensionsPage(ctx)
				}
				api, _ := hb.(client.BrowserExtensionAPI)
				if api == nil {
					return client.ErrUnsupported
				}
				st, err := api.InstallBrowserExtension(ctx)
				if st != nil {
					hubDir = st.ExtensionDir
				}
				return err
			}, func(err error) {
				busy.Set(false)
				if err != nil {
					failed.Set(nui.ErrText(err))
					return
				}
				opened.Set(true)
				if hubDir != "" {
					dir.Set(hubDir)
				}
			})
		}
		nui.Modal(open, nui.T("Install the Chrome extension"), 520, func(func()) {
			pair := newPairing(p)
			ui.Column().Style(s.Gap(14)).Children(func() {
				ui.Show(byHand, func() {
					ui.Column().Style(s.Gap(14)).Children(func() {
						step(1, nui.T("Open the extensions page"), nui.T("Opens chrome://extensions in your everyday Chrome."), func() {
							nui.Btn(func() string {
								if opened.Get() {
									return nui.T("Open it again")
								}
								return nui.T("Open chrome://extensions")
							}, "", nui.BtnPrimary, nui.BtnSm).Style(s.AlignSelf(s.Start)).Disabled(busy).OnClick(openPage)
						})
						step(2, nui.T("Turn on Developer mode"), nui.T("It is the switch at the top right of that page."), func() {
							nui.Btn(nui.T("Open it again"), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).Disabled(busy).OnClick(openPage)
						})
						step(3, nui.T("Load the folder"), nui.T("Click Load unpacked, then pick this folder."), func() {
							nui.ShownLine(func() string { return homeRel.ReplaceAllString(dir.Get(), "~") }, dir.Get, s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text2))
							none := func() bool { return dir.Get() == "" }
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								nui.Btn(nui.T("Copy folder path"), "content_copy", nui.BtnDefault, nui.BtnSm).Disabled(none).OnClick(func() { copyText(p, dir.Peek()) })
								if r, ok := p.App.Backend().(nui.Revealer); ok && !hub {
									nui.Btn(nui.T("Show the folder"), "folder", nui.BtnDefault, nui.BtnSm).Disabled(none).OnClick(func() { r.Reveal(dir.Peek()) })
									nui.Btn(nui.T("Show the zip"), "folder", nui.BtnGhost, nui.BtnSm).Disabled(func() bool { return zip.Get() == "" }).OnClick(func() { r.Reveal(zip.Peek()) })
								}
							})
						})
					})
				}, func() {
					ui.Column().Style(s.Gap(14)).Children(func() {
						step(1, nui.T("Add it to Chrome"), nui.T("Click Add to Chrome on its page in the Chrome Web Store."), func() {
							nui.Btn(nui.T("Open the Chrome Web Store"), "", nui.BtnPrimary, nui.BtnSm).Style(s.AlignSelf(s.Start)).Disabled(busy).OnClick(store)
						})
						step(2, nui.T("Pair it"), nui.T("Click Paddock's icon in Chrome's toolbar and enter the code."), func() {
							pair.view(func() {
								nui.Btn(nui.T("Show the code"), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).OnClick(pair.fresh)
							})
						})
						nui.Btn(nui.T("Load it from a folder instead"), "", nui.BtnGhost, nui.BtnSm).Style(s.AlignSelf(s.Start)).OnClick(func() {
							byHand.Set(true)
							ready()
						})
					})
				})
				ui.Show(func() bool { return failed.Get() != "" }, func() { nui.ErrorText(failed) })
			})
		}, func(done func()) {
			nui.Btn(nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).OnClick(func() {
				done()
				p.App.Reload(statusKey)
			})
		}, nui.Busy(busy))
	})
}

// step is one step of the guide.
func step(n int, title, hint string, actions func()) {
	k := nui.Tok()
	ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
		ui.Text(strconv.Itoa(n)).Style(s.FontWeight(600), s.TextColor(k.Text2), s.Width(18), s.NoShrink(true))
		ui.Column().Style(s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text))
			ui.Text(hint).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			actions()
		})
	})
}
