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

// pairing makes the codes and shows the last one.
type pairing struct {
	p    *nui.Page
	got  *ui.Signal[pairCode]
	late *ui.Signal[bool] // the code shown no longer works
}

func newPairing(p *nui.Page) *pairing {
	x := &pairing{p: p, got: ui.NewSignalFunc(pairCode{}, nil), late: ui.NewSignal(false)}
	c := ui.Current()
	ui.Watch(x.got.Get, func(v, _ pairCode) {
		x.late.Set(false)
		if v.code != "" {
			ui.OnCleanup(c.After(time.Until(v.expires), func() { x.late.Set(true) }))
		}
	})
	return x
}

// fresh makes a new code: the last one stops working.
func (x *pairing) fresh() {
	var v pairCode
	x.p.App.DoErr(func(ctx context.Context, src client.Source) (err error) {
		b := factoryOf(x.p.App).newBrowser()
		if set := b.Settings; set.EffectiveMode() != "extension" {
			set.Mode = "extension"
			if err := b.SaveSettings(set); err != nil {
				return err
			}
		}
		tellHub(ctx, src)
		v.code, v.expires, err = b.NewPairCode(time.Now())
		return err
	}, func(err error) {
		if err != nil {
			v = pairCode{err: nui.ErrText(err)}
		} else {
			x.p.App.Reload(statusKey)
		}
		x.got.Set(v)
	})
}

// view is the code, with a way to copy it and until when it works; none is
// what shows before there is one.
func (x *pairing) view(none func()) {
	k := nui.Tok()
	ui.DynamicOnFunc(x.got.Get, func(v pairCode) {
		switch {
		case v.err != "":
			ui.Text(v.err).Style(s.FontSize(nui.FSSm), s.TextColor(k.RedFG))
		case v.code == "":
			none()
		default:
			ui.Column().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(v.code).Style(s.Font(nui.Mono), s.FontSize(18), s.FontWeight(600), s.TextColor(k.Text), s.Grow(1)).Tooltip(nui.T("Pairing code"))
					nui.Btn(nui.T("Copy"), "copy", nui.BtnDefault, nui.BtnSm).OnClick(func() { copyText(x.p, v.code) })
				})
				ui.Show(x.late, func() {
					nui.Btn(nui.T("Make a new code"), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).OnClick(x.fresh)
				}, func() { nui.Faint(nui.T("Works once, until {0}.", nui.Clock(v.expires))) })
			})
		}
	}, nil)
}

// pairButton is the card's "Pair" and its popover with the code.
func pairButton(p *nui.Page) {
	k := nui.Tok()
	open, x := ui.NewSignal(false), newPairing(p)
	b := nui.Btn(nui.T("Pair"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Pair an extension from the Chrome Web Store")).OnClick(func() {
		open.Set(true)
		x.fresh()
	})
	kit.Popover(b, open, kit.PopoverOpts{Width: 340, Align: s.End}, func(func()) {
		ui.Column().Style(s.Gap(8), s.Padding(4), s.MinWidth(0)).Children(func() {
			ui.Text(nui.T("Pair the extension")).Style(s.FontWeight(600), s.TextColor(k.Text))
			nui.Faint(nui.T("For the extension installed from the Chrome Web Store: click its icon in Chrome's toolbar and enter this code."))
			x.view(func() { nui.Faint(nui.T("Making a code…")) })
		})
	})
}
