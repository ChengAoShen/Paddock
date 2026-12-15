package browser

import (
	"context"
	"time"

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

type pairState struct {
	open    bool
	code    string
	expires time.Time
	err     string
}

func pairStateOf(a *nui.App) *pairState {
	return nui.StateOf(a, "browser.pair", func() *pairState { return &pairState{} })
}

// pairButton is the card's "Pair" and its popover with the code.
func pairButton(c *ui.Context, p *nui.Page) {
	ps := pairStateOf(p.App)
	b := nui.Btn(c, nui.T("Pair"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Pair an extension from the Chrome Web Store"))
	if b.Clicked() {
		newPairCode(p, ps)
	}
	kit.Popover(c.Key("pair-pop"), b, &ps.open, kit.PopoverOpts{Width: 340}, func() {
		pairBody(c, p, ps)
	})
}

// newPairCode makes a code (the last one stops working) and opens the
// popover with it.
func newPairCode(p *nui.Page, ps *pairState) {
	local := browserFactory(p.App).newBrowser
	ps.open, ps.err = true, ""
	var code string
	var exp time.Time
	p.App.DoErr(func(ctx context.Context, _ client.Source) error {
		b := local()
		s := b.Settings
		if s.EffectiveMode() != "extension" {
			s.Mode = "extension"
			if err := b.SaveSettings(s); err != nil {
				return err
			}
		}
		var err error
		code, exp, err = b.NewPairCode(time.Now())
		return err
	}, func(err error) {
		if err != nil {
			ps.err = nui.ErrText(err)
			return
		}
		ps.code, ps.expires = code, exp
		p.App.Reload(statusKey)
	})
}

func pairBody(c *ui.Context, p *nui.Page, ps *pairState) {
	k := nui.Tok(c)
	ui.Column(c).Gap(8).Padding(4).MinWidth(0).Children(func() {
		ui.Text(c, nui.T("Pair the extension")).FontWeight(600).TextColor(k.Text)
		nui.Faint(c, nui.T("For the extension installed from the Chrome Web Store: click its icon in Chrome's toolbar and enter this code.")).Wrap()
		switch {
		case ps.err != "":
			ui.Text(c, ps.err).FontSize(nui.FSSm).TextColor(k.RedFG).Wrap()
		case ps.code == "":
			nui.Faint(c, nui.T("Making a code…"))
		default:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, ps.code).Font(nui.Mono).FontSize(18).FontWeight(600).TextColor(k.Text).Grow(1).Tooltip(nui.T("Pairing code"))
				if nui.Btn(c, nui.T("Copy"), "copy", nui.BtnDefault, nui.BtnSm).Clicked() {
					c.Services().WriteClipboard(ps.code)
					p.App.Toast(nui.T("Copied"))
				}
			})
			if time.Now().Before(ps.expires) {
				nui.Faint(c, nui.T("Works once, until {0}.", nui.Clock(ps.expires)))
			} else if nui.Btn(c, nui.T("Make a new code"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				newPairCode(p, ps)
			}
		}
	})
}
