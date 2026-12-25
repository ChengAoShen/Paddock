package browser

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Pairing the Chrome extension installed from the Chrome Web Store: it
// has no config.json (the unpacked copy Paddock writes has), so it asks
// for a short one-time code (internal/browser/extpair.go). "Pair" makes
// one, shows it with a way to copy it and says where it goes: the
// extension's popup. Making one turns the everyday-Chrome mode on, as
// Install does, so the bridge listens.

// pairCode is a code made: until when it works, or why there is none.
type pairCode struct {
	code    string
	expires time.Time
	err     string
}

// pairButton is the card's "Pair" and its popover with the code.
func pairButton(p *nui.Page) {
	k := nui.Tok()
	c := ui.Current()
	open, got, late := ui.NewSignal(false), ui.NewSignalFunc(pairCode{}, nil), ui.NewSignal(false)
	// Each new code: the last one stops working.
	fresh := func() {
		open.Set(true)
		var x pairCode
		p.App.DoErr(func(ctx context.Context, _ client.Source) (err error) {
			b := factoryOf(p.App).newBrowser()
			if set := b.Settings; set.EffectiveMode() != "extension" {
				set.Mode = "extension"
				if err := b.SaveSettings(set); err != nil {
					return err
				}
			}
			x.code, x.expires, err = b.NewPairCode(time.Now())
			return err
		}, func(err error) {
			if err != nil {
				x = pairCode{err: nui.ErrText(err)}
			} else {
				p.App.Reload(statusKey)
			}
			got.Set(x)
		})
	}
	ui.Watch(got.Get, func(x, _ pairCode) {
		late.Set(false)
		if x.code != "" {
			ui.OnCleanup(c.After(time.Until(x.expires), func() { late.Set(true) }))
		}
	})
	b := nui.Btn(nui.T("Pair"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Pair an extension from the Chrome Web Store")).OnClick(fresh)
	kit.Popover(b, open, kit.PopoverOpts{Width: 340, Align: s.End}, func(func()) {
		ui.Column().Style(s.Gap(8), s.Padding(4), s.MinWidth(0)).Children(func() {
			ui.Text(nui.T("Pair the extension")).Style(s.FontWeight(600), s.TextColor(k.Text))
			nui.Faint(nui.T("For the extension installed from the Chrome Web Store: click its icon in Chrome's toolbar and enter this code."))
			ui.DynamicOnFunc(got.Get, func(x pairCode) {
				switch {
				case x.err != "":
					ui.Text(x.err).Style(s.FontSize(nui.FSSm), s.TextColor(k.RedFG))
				case x.code == "":
					nui.Faint(nui.T("Making a code…"))
				default:
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(x.code).Style(s.Font(nui.Mono), s.FontSize(18), s.FontWeight(600), s.TextColor(k.Text), s.Grow(1)).Tooltip(nui.T("Pairing code"))
						nui.Btn(nui.T("Copy"), "copy", nui.BtnDefault, nui.BtnSm).OnClick(func() { copyText(p, x.code) })
					})
					ui.Show(late, func() {
						nui.Btn(nui.T("Make a new code"), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).OnClick(fresh)
					}, func() { nui.Faint(nui.T("Works once, until {0}.", nui.Clock(x.expires))) })
				}
			}, nil)
		})
	})
}
