package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// What the phone says about pairing with a Hub: the card on the Board and
// Me while no Hub is paired, and the rows of Me once one is. Scanning,
// and the pasted link as the other way, live here so every place that
// offers them runs the same action.
var (
	pairMsg   string // what the last attempt said
	pairPaste bool   // the link field is open
	pairCode  string // the link typed or pasted
	pairBusy  bool
	pairRetry bool // the last attempt did not reach the Hub: Retry
)

// RequestPairPaste opens the link field the next time pairing shows (the
// scanner sends people here when the camera is not available).
func RequestPairPaste() { pairPaste = true }

// Unpaired is a phone that has no Hub of its own yet (it shows nothing,
// or the sample) and can pair.
func Unpaired(p *Page) bool {
	w := p.Workspace()
	_, ok := p.App.Backend().(Pairing)
	return ok && p.Phone && w != nil && (w.Source == "none" || w.Source == "mock")
}

// ScanPairing starts the scanner over the current tab: the action behind
// every "Scan code".
func ScanPairing(p *Page, pr Pairing) {
	pairMsg = ""
	go func() {
		if err := pr.ScanPairingCode(); err != nil {
			p.App.Update(func() { pairMsg = T("Pairing failed: {0}", ErrText(err)) })
		}
	}()
}

func pairWithLink(p *Page, pr Pairing) {
	code := strings.TrimSpace(pairCode)
	if !strings.HasPrefix(code, "paddock://") {
		pairMsg = T("Paste the pairing link from the other machine first.")
		return
	}
	pairMsg, pairBusy, pairRetry = "", true, false
	work := func() {
		_, err := pr.PairWith(code)
		p.App.Update(func() {
			pairBusy = false
			if err != nil {
				pairMsg, pairRetry = PairErrText(err, ""), PairUnreachable(err)
				return
			}
			pairCode, pairPaste = "", false
		})
	}
	if SyncReads {
		work()
		return
	}
	go work()
}

// pairTail is the link field when open and what the last attempt said.
func pairTail(c *ui.Context, p *Page, pr Pairing) {
	if pairPaste {
		ui.Row(c).Gap(8).Children(func() {
			TextBox(c, &pairCode, T("paddock://pair?o=…")).Font(Mono).Grow(1).MinWidth(0)
			if Btn(c, T("Pair"), "", BtnPrimary, BtnMd).Disabled(pairBusy).Clicked() {
				pairWithLink(p, pr)
			}
		})
	}
	if pairMsg != "" {
		ErrorText(c, pairMsg)
	}
	if pairRetry && !pairBusy && Btn(c, T("Retry"), "", BtnDefault, BtnMd).Clicked() {
		pairWithLink(p, pr)
	}
}

func quietLink(c *ui.Context, label string) bool {
	b := ui.ButtonBase(c.Key(label)).Padding(6, 0).Height(36).Label(label)
	b.Children(func() {
		ui.Text(c, label).FontSize(FSSm).TextColor(Tok(c).AccentInk)
	})
	return b.Clicked()
}

// PairCard is the one prominent card of a phone with no Hub: what to do
// on the Hub, a button that opens the scanner, and the link to paste
// instead. Nothing shows where the backend cannot pair.
func PairCard(c *ui.Context, p *Page) {
	pr, ok := p.App.Backend().(Pairing)
	if !ok {
		return
	}
	k := Tok(c)
	Card(c).Padding(16).Gap(10).Children(func() {
		ui.Text(c, T("Pair with your Hub")).FontSize(17).FontWeight(700).TextColor(k.Text)
		ui.Text(c, T("In Paddock on your machine, open Devices › Phones, then scan its code")).
			FontSize(FSSm).LineHeight(1.5).TextColor(k.Text2).Wrap()
		if Btn(c, T("Scan code"), "qrcode", BtnPrimary, BtnMd).Height(44).FillWidth().Clicked() {
			ScanPairing(p, pr)
		}
		if !pairPaste && quietLink(c, T("Paste a link instead")) {
			pairPaste = true
		}
		pairTail(c, p, pr)
	})
}

// PairRows are the rows of Me's Hub group for a phone that has a Hub: scan
// another Hub's code, or paste its link. Call inside a card list.
func PairRows(c *ui.Context, p *Page) {
	pr, ok := p.App.Backend().(Pairing)
	if !ok {
		return
	}
	k := Tok(c)
	row := func(icon, label string) bool {
		b := ui.ButtonBase(c.Key(label)).MinHeight(48).Padding(0, 14).Gap(12).Justify(ui.Start).Label(label)
		if b.Hovered() {
			b.Background(k.Hover)
		}
		b.Children(func() {
			Icon(c, icon, 18).TextColor(k.Text2)
			ui.Text(c, label).FontSize(15).TextColor(k.Text).Grow(1)
			Icon(c, "chevron.right", 14).TextColor(k.Text3)
		})
		return b.Clicked()
	}
	if row("qrcode", T("Scan another Hub's code")) {
		ScanPairing(p, pr)
	}
	if row("link", T("Paste a link instead")) {
		pairPaste = !pairPaste
	}
	if pairPaste || pairMsg != "" {
		ui.Column(c).Padding(8, 14, 12, 14).Gap(8).Children(func() { pairTail(c, p, pr) })
	}
}
