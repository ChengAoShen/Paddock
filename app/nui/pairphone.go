package nui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Pair your phone: the code a phone scans, on top of Devices and from
// anywhere on a computer (the top bar's phone button, the palette, the
// empty Board, the last step of onboarding). The phone's own words name
// the place as this says it: Devices › Pair your phone.

// pairState is the pairing code shown, one per App.
type pairState struct {
	perm  string // what the next code gives: full, approve or view
	offer *PairingOffer
	qr    ui.ImageSource
	err   string
	busy  bool
	auto  bool // the code was asked for on its own, with no phone paired
	open  bool // the Devices card shows the code
	sheet bool // the sheet shows it, over any page
}

// PairedPhones counts the phones paired with the Hub.
func PairedPhones(w *client.Workspace) int {
	n := 0
	if w == nil {
		return 0
	}
	for _, d := range w.Devices {
		if d.Perm != "" && d.Kind == "phone" && !d.Revoked {
			n++
		}
	}
	return n
}

// CanPairPhone: this app may show a pairing code (a computer, a backend
// that makes them); why, when not, is the one line to say instead (a
// device short of full permission on the Hub).
func (a *App) CanPairPhone() (ok bool, why string) {
	if a.platform.Phone || a.platform.Browser {
		return false, ""
	}
	if _, has := a.b.(DevicePairing); !has {
		return false, ""
	}
	if w := a.Workspace(); w != nil && w.Hub.Perm != "" && w.Hub.Perm != "full" {
		return false, T("Pairing a phone needs full permission on the Hub, {0}", w.Hub.Name)
	}
	return true, ""
}

// newPairingCode asks the backend for a code giving the chosen permission.
func (a *App) newPairingCode() {
	dp, ok := a.b.(DevicePairing)
	if !ok || a.pair.busy {
		return
	}
	if a.pair.perm == "" {
		a.pair.perm = "full"
	}
	a.pair.busy, a.pair.err = true, ""
	perm := a.pair.perm
	run := func() {
		off, err := dp.CreatePairingOffer(perm)
		var img ui.ImageSource
		if err == nil && off != nil && len(off.QR) > 0 {
			img, _ = ui.DecodeImage(off.QR)
		}
		a.Update(func() {
			a.pair.busy = false
			if err != nil {
				a.pair.err = ErrText(err)
				return
			}
			a.pair.offer, a.pair.qr = off, img
		})
	}
	if a.opts.Sync || SyncReads {
		run()
		return
	}
	go run()
}

// OpenPairPhone shows the pairing code over the page (the top bar's
// button, the palette, the empty Board).
func (a *App) OpenPairPhone() {
	a.pair.sheet = true
	if a.pair.offer == nil || time.Now().After(a.pair.offer.Expires) {
		a.newPairingCode()
	}
}

// PairPhoneCard is the top of Devices: the code, shown on its own while
// no phone is paired, else behind Show the code.
func (a *App) PairPhoneCard(c *ui.Context) {
	k := Tok(c)
	w := a.Workspace()
	ok, why := a.CanPairPhone()
	if !ok && why == "" {
		return
	}
	if ok && !a.pair.auto && PairedPhones(w) == 0 {
		a.pair.auto, a.pair.open = true, true
		if a.pair.offer == nil {
			a.newPairingCode()
		}
	}
	Card(c).Padding(14, 16).Margin(0, 0, 18, 0).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			Icon(c, "qrcode", 18).TextColor(k.Text2)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, T("Pair your phone")).FontWeight(600).TextColor(k.Text)
				line := T("Scan this with the Paddock app")
				if !ok {
					line = why
				}
				ui.Text(c, line).FontSize(FSSm).TextColor(k.Text2)
			})
			if ok && !a.pair.open && Btn(c, T("Show the code"), "qrcode", BtnPrimary, BtnSm).Clicked() {
				a.pair.open = true
				if a.pair.offer == nil || time.Now().After(a.pair.offer.Expires) {
					a.newPairingCode()
				}
			}
		})
		if ok && a.pair.open {
			a.pairPanel(c, w)
		}
	})
}

// pairPanel is the code itself: the QR, what it gives and for how long,
// the link to copy, and a new code.
func (a *App) pairPanel(c *ui.Context, w *client.Workspace) {
	k := Tok(c)
	st := &a.pair
	ui.Row(c).Gap(20).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(208, 208).Padding(8).Radius(8).Background(ui.RGB(255, 255, 255)).Border(1, k.Hairline).Shrink(0).Children(func() {
			if st.qr != nil {
				ui.Image(c, st.qr).Fill().Label(T("Pairing code"))
			} else if st.busy {
				ui.Spinner(c).Size(16, 16)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
			if w != nil && w.Source == "hub" {
				ui.Text(c, T("The phone pairs with the Hub, {0}", w.Hub.Name)).FontSize(FSSm).TextColor(k.Text)
			}
			off := st.offer
			if off != nil {
				left := time.Until(off.Expires)
				if left <= 0 {
					ui.Text(c, T("This code has expired")).FontSize(FSSm).TextColor(k.OrangeFG)
				} else {
					ui.Text(c, T("Works once, for {0} more minutes", fmt.Sprint(int(left.Minutes())+1))).FontSize(FSSm).TextColor(k.Text2)
				}
				relay := T("The relay is off, so the phone must be on the same or a private network.")
				if off.Relay != "" {
					relay = T("Away from this network, the phone connects through the encrypted relay.")
				}
				ui.Text(c, relay).FontSize(FSSm).TextColor(k.Text3)
			}
			if st.err != "" {
				ErrorText(c, st.err)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("It may")).FontSize(FSSm).TextColor(k.Text2)
				if st.perm == "" {
					st.perm = "full"
				}
				if Seg(c, &st.perm, Opts("full", T("Full"), "approve", T("Approve"), "view", T("View only"))).Changed() {
					a.newPairingCode()
				}
			})
			ui.Row(c).Gap(6).Children(func() {
				if off != nil && Btn(c, T("Copy link"), "link", BtnDefault, BtnSm).Clicked() {
					c.WriteClipboard(off.URL)
					a.Toast(T("Copied"))
				}
				if Btn(c, T("New code"), "", BtnDefault, BtnSm).Disabled(st.busy).Clicked() && !st.busy {
					a.newPairingCode()
				}
			})
		})
	})
}

// pairPhoneButton is the top bar's phone button: the code from any page.
// Once a phone is paired and the person hid it, it goes (Devices keeps
// the card).
func (a *App) pairPhoneButton(c *ui.Context, k *Tokens, w *client.Workspace) {
	if ok, _ := a.CanPairPhone(); !ok {
		return
	}
	if a.settings.PairButtonOff && PairedPhones(w) > 0 {
		return
	}
	b := Frost(c, ui.ButtonBase(c).Size(34, 30).Radius(15).Center().Shrink(0)).Label(T("Pair your phone")).Tooltip(T("Pair your phone"))
	b.TextColor(k.Text)
	if b.Hovered() {
		b.Background(k.SegOn)
	}
	b.Children(func() { Icon(c, "qrcode", 16) })
	if b.Clicked() {
		a.OpenPairPhone()
	}
}

// pairSheet shows the code over the page while asked.
func (a *App) pairSheet(c *ui.Context) {
	if !a.pair.sheet {
		return
	}
	w := a.Workspace()
	SheetDialog(c, &a.pair.sheet, T("Pair your phone"), 560, func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Text(c, T("Scan this with the Paddock app")).FontSize(FSSm).TextColor(Tok(c).Text2)
			a.pairPanel(c, w)
		})
	}, func() {
		if PairedPhones(w) > 0 && !a.settings.PairButtonOff {
			if Btn(c, T("Hide this button"), "", BtnGhost, BtnMd).Clicked() {
				a.pair.sheet = false
				a.SaveSettings(func(s *Settings) { s.PairButtonOff = true })
			}
		}
		if Btn(c, T("Done"), "", BtnPrimary, BtnMd).Clicked() {
			a.pair.sheet = false
		}
	})
}
