package nui

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// What the phone says about pairing with a Hub: the card on the Board and
// Me while no Hub is paired, and the rows of Me once one is. Scanning,
// and the pasted link as the other way, live here so every place that
// offers them runs the same action. The pasted link is one component
// (PairLinkRow, PairLink, PairWithLink): here, in the first run's "Join
// a network" and in Devices' "Hubs this device can reach".

// phonePairing is a phone pairing itself with a Hub.
type phonePairing struct {
	msg   *ui.Signal[string] // what the last attempt said
	paste *ui.Signal[bool]   // the link field is open
	code  *ui.Signal[string] // the link typed or pasted
	busy  *ui.Signal[bool]
	retry *ui.Signal[bool] // the last attempt did not reach the Hub: Retry
}

func (p *phonePairing) init() {
	p.msg, p.code = ui.NewSignal(""), ui.NewSignal("")
	p.paste, p.busy, p.retry = ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
}

// RequestPairPaste opens the link field where pairing shows (the scanner
// sends people here when the camera is not available).
func (a *App) RequestPairPaste() { a.pair.phone.paste.Set(true) }

// Unpaired is a phone that has no Hub of its own yet (it shows nothing,
// or the sample) and can pair.
func Unpaired(p *Page) bool {
	w := p.Workspace()
	_, ok := p.App.Backend().(Pairing)
	return ok && p.Phone && w != nil && (w.Source == "none" || w.Source == "mock")
}

// ScanPairing starts the scanner over the current tab: the action behind
// every "Scan code".
func ScanPairing(a *App, pr Pairing) {
	msg := a.pair.phone.msg
	msg.Set("")
	go func() {
		if err := pr.ScanPairingCode(); err != nil {
			a.Update(func() { msg.Set(T("Pairing failed: {0}", ErrText(err))) })
		}
	}()
}

// PairLink is a pasted pairing link (paddock://pair?o=…), trimmed; when
// it is not one, why, in words to show.
func PairLink(s string) (link, why string) {
	link = strings.TrimSpace(s)
	if !strings.HasPrefix(link, "paddock://") {
		return "", T("Paste the pairing link from the other machine first.")
	}
	return link, ""
}

// PairLinkRow is the field a pairing link is pasted into and, at its
// right, button ("" for none: the form's own button sends it); focus
// puts the cursor in it (a field just opened). send runs with the button,
// or ⏎ in the field, while not busy.
func PairLinkRow(code *ui.Signal[string], button string, busy func() bool, focus bool, send func()) ui.Element {
	return ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		in := TextBox(code, T("paddock://pair?o=…")).OnSubmit(func() {
			if !busy() {
				send()
			}
		})
		in.Style(style.Font(Mono), style.Grow(1), style.MinWidth(0))
		if focus {
			in.AutoFocus()
		}
		if button != "" {
			Btn(button, "", BtnPrimary, BtnMd).Disabled(func() bool { return busy() || strings.TrimSpace(code.Get()) == "" }).OnClick(send)
		}
	})
}

// PairWithLink pairs with link off the main thread (on the caller's with
// SyncReads), then calls done with the outcome on the main thread.
func PairWithLink(a *App, pair func(string) (string, error), link string, done func(err error)) {
	Async(func() {
		_, err := pair(link)
		a.Update(func() { done(err) })
	})
}

func (a *App) pairPhoneWithLink(pr Pairing) {
	st := &a.pair.phone
	link, why := PairLink(st.code.Peek())
	st.msg.Set(why)
	if why != "" {
		return
	}
	st.busy.Set(true)
	st.retry.Set(false)
	PairWithLink(a, pr.PairWith, link, func(err error) {
		st.busy.Set(false)
		if err != nil {
			st.msg.Set(PairErrText(err, ""))
			st.retry.Set(PairUnreachable(err))
			return
		}
		st.code.Set("")
		st.paste.Set(false)
	})
}

// pairTail is the link field when open and what the last attempt said.
func (a *App) pairTail(pr Pairing) {
	st := &a.pair.phone
	send := func() { a.pairPhoneWithLink(pr) }
	ui.Show(st.paste, func() { PairLinkRow(st.code, T("Pair"), st.busy.Get, true, send) })
	shownText(st.msg.Get, func() ui.Element { return ErrorText(st.msg) })
	ui.Show(func() bool { return st.retry.Get() && !st.busy.Get() }, func() { Btn(T("Retry"), "", BtnDefault, BtnMd).OnClick(send) })
}

// PairCard is the one prominent card of a phone with no Hub: what to do
// on the Hub, a button that opens the scanner, and the link to paste
// instead. Nothing shows where the backend cannot pair.
func PairCard(p *Page) {
	pr, ok := p.App.Backend().(Pairing)
	if !ok {
		return
	}
	k := Tok()
	st := &p.App.pair.phone
	Card().Style(style.Padding(16), style.Gap(10)).Children(func() {
		ui.Text(T("Pair with your Hub")).Style(style.FontSize(17), style.FontWeight(700), style.TextColor(k.Text))
		Note(T("On the Hub's machine open Devices › Phones, then scan the code")).Style(style.LineHeight(1.5))
		Btn(T("Scan code"), "qrcode", BtnPrimary, BtnMd).Style(style.Height(44), style.Width(style.Fill)).OnClick(func() { ScanPairing(p.App, pr) })
		ui.Show(func() bool { return !st.paste.Get() }, func() {
			label := T("Paste a link instead")
			ui.ButtonBase().Style(style.Padding(6, 0), style.Height(36)).Label(label).Children(func() {
				Note(label).Style(style.TextColor(k.AccentInk))
			}).OnClick(func() { st.paste.Set(true) })
		})
		p.App.pairTail(pr)
	})
}

// PairRows are the rows of Devices for a phone that has a Hub: scan
// another Hub's code, or paste its link. Call inside a card list.
func PairRows(p *Page) {
	pr, ok := p.App.Backend().(Pairing)
	if !ok {
		return
	}
	k := Tok()
	st := &p.App.pair.phone
	row := func(icon, label string, do func()) {
		ui.ButtonBase().Style(style.MinHeight(48), style.Padding(0, 14), style.Gap(12), style.Justify(style.Start), style.Hover(style.Background(k.Hover))).Label(label).Children(func() {
			Icon(icon, 18).Style(style.TextColor(k.Text2))
			ui.Text(label).Style(style.FontSize(15), style.TextColor(k.Text), style.Grow(1))
			Icon("chevron.right", 14).Style(style.TextColor(k.Text3))
		}).OnClick(do)
	}
	row("qrcode", T("Scan another Hub's code"), func() { ScanPairing(p.App, pr) })
	row("link", T("Paste a link instead"), func() { flip(st.paste) })
	ui.Show(func() bool { return st.paste.Get() || st.msg.Get() != "" }, func() {
		ui.Column().Style(style.Padding(8, 14, 12, 14), style.Gap(8)).Children(func() { p.App.pairTail(pr) })
	})
}
