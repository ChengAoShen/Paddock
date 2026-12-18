package nui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Pairing a phone: Devices › Phones shows the code a phone scans as soon
// as it opens; the top bar's phone button, the palette and the empty
// Board go there. The phone's own words name the place as this says it:
// Devices › Phones.

// pairDisc is the pairing code's size across.
const pairDisc = 320

// PhonesPath is where a phone is paired.
const PhonesPath = "/devices?area=phones"

// pairState is the pairing code shown, one per App.
type pairState struct {
	perm      string // what the next code gives: full, approve or view
	offer     *PairingOffer
	err       string
	busy      bool
	known     map[string]bool // the devices paired when the code was made
	how       bool            // How to pair's popover is open
	compat    bool            // the long code shows, for phones before 0.0.8
	resetting bool            // a new code comes after Paired with
	pairedAt  time.Time       // when Paired with showed: its check draws from then
	// seenBuild is the desktop window's frame (App.builds) that last built
	// the code: one not built in the frame before was opened again.
	seenBuild int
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
	known := map[string]bool{}
	if w := a.Workspace(); w != nil {
		for _, d := range w.Devices {
			if d.Perm != "" {
				known[d.ID] = true
			}
		}
	}
	perm := a.pair.perm
	run := func() {
		off, err := dp.CreatePairingOffer(perm)
		a.Update(func() {
			a.pair.busy = false
			if err != nil {
				a.pair.err = ErrText(err)
				return
			}
			a.pair.offer, a.pair.known = off, known
		})
	}
	if a.opts.Sync || SyncReads {
		run()
		return
	}
	go run()
}

// PairErrText is a phone's failed pairing in words: one that could not
// reach the Hub (hub, its name in the code) says what to check.
func PairErrText(err error, hub string) string {
	if err == nil {
		return ""
	}
	if hub == "" {
		hub = T("the Hub")
	}
	if PairUnreachable(err) {
		return T("Could not reach {0}. Is the phone on the same network, or is its relay on?", hub)
	}
	return ErrText(err)
}

// PairUnreachable: the pairing failed for not reaching the Hub, which a
// moment later may answer (offered again: Retry).
func PairUnreachable(err error) bool {
	return err != nil && (errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "could not reach the hub"))
}

// PairFailed tells of a phone's failed pairing: a toast, with Retry when
// the Hub was not reached.
func (a *App) PairFailed(err error, hub string, retry func()) {
	if PairUnreachable(err) && retry != nil {
		a.ToastAction(PairErrText(err, hub), T("Retry"), retry)
		return
	}
	a.Toast(PairErrText(err, hub))
}

// OpenPairPhone goes to Devices › Phones (the top bar's button, the
// palette, the empty Board, onboarding).
func (a *App) OpenPairPhone() { a.Go(PhonesPath) }

// newlyPaired is the device paired since the code was made, if any.
func (a *App) newlyPaired(w *client.Workspace) *client.Device {
	if w == nil || a.pair.known == nil {
		return nil
	}
	for i, d := range w.Devices {
		if d.Perm != "" && !d.Revoked && !a.pair.known[d.ID] {
			return &w.Devices[i]
		}
	}
	return nil
}

// permMeaning says what a pairing's permission lets the phone do.
var permMeaning = map[string]string{"full": "Can do everything", "approve": "Can answer approvals", "view": "Can only look"}

// countdown is the time a code has left, as m:ss.
func countdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// countdownAt is the code's countdown at now, and how long until it
// changes (TickText): it moves only while the code is drawn.
func countdownAt(expires time.Time) func(now time.Time) (string, time.Duration) {
	return func(now time.Time) (string, time.Duration) {
		left := expires.Sub(now)
		if left <= 0 {
			return countdown(0), 0
		}
		return countdown(left), left%time.Second + time.Millisecond
	}
}

// PairBlock is Pair a phone, kept minimal: the code, large, with one line,
// the permission it gives, a copy-link button and its countdown; the
// steps and where it works behind How to pair. Shown unasked only: why
// it will not work from away (the relay is off). Once a phone pairs with
// it, a check and who for a moment, then a new code.
//
// A code is asked for when the block shows with none. One that runs out
// on screen shows Refresh: nothing asks the Hub for codes while the page
// sits open. One that ran out while the block was away (another page) is
// renewed as the block shows again: the person came back for a code.
func (a *App) PairBlock(c *ui.Context) {
	k := Tok(c)
	w := a.Workspace()
	ok, why := a.CanPairPhone()
	if !ok && why == "" {
		return
	}
	st := &a.pair
	hubName := ""
	joined := w != nil && w.Source == "hub"
	if w != nil {
		hubName = w.Hub.Name
	}
	Card(c).Padding(18, 20).Gap(10).MinWidth(0).Children(func() {
		if !ok {
			ui.Text(c, why).FontSize(FSSm).TextColor(k.Text2)
			return
		}
		paired := a.newlyPaired(w)
		back := st.seenBuild != a.builds-1
		st.seenBuild = a.builds
		expired := st.offer != nil && !time.Now().Before(st.offer.Expires)
		if paired == nil && !st.busy && st.err == "" && (st.offer == nil || expired && back) {
			a.newPairingCode()
		}
		look := PairWaiting
		switch {
		case paired != nil:
			look = PairDone
			if st.pairedAt.IsZero() {
				st.pairedAt = c.Now()
			}
		case st.offer != nil && time.Now().Before(st.offer.Expires):
			look = PairLive
			// One frame as it runs out, for Refresh; the countdown till
			// then moves as a drawing (TickText), not as frames.
			c.After(time.Until(st.offer.Expires) + 10*time.Millisecond)
		case st.offer != nil && !st.busy:
			look = PairExpired
		}
		if paired == nil {
			st.pairedAt = time.Time{}
		}
		url := st.code()
		ui.Box(c).Size(pairDisc, pairDisc).Shrink(0).AlignSelf(ui.Center).Margin(4, 0, 4, 0).Children(func() {
			PairCode(c, url, look, st.pairedAt, pairDisc)
			if look == PairExpired {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
					if Btn(c, T("Refresh"), "arrow.uturn.backward", BtnPrimary, BtnMd).Clicked() {
						a.newPairingCode()
					}
				})
			}
		})
		if paired != nil {
			ui.Text(c, T("Paired with {0}", paired.Name)).FontWeight(600).TextColor(k.GreenFG).AlignSelf(ui.Center)
			if !st.resetting {
				st.resetting = true
				reset := func() { st.resetting = false; a.newPairingCode() }
				if a.opts.Sync || SyncReads {
					return // tests reset by hand
				}
				time.AfterFunc(4*time.Second, func() { a.Update(reset) })
			}
			return
		}
		line := T("Scan with the Paddock app")
		if joined {
			line = T("Scan to pair with {0}", hubName)
		}
		ui.Text(c, line).FontSize(FSSm).TextColor(k.Text).AlignSelf(ui.Center)
		if st.err != "" {
			ErrorText(c, st.err)
		}
		if off := st.offer; off != nil && off.Relay == "" {
			// The one warning: from away it will not work.
			if joined {
				ui.Text(c, T("The phone must be on the same network as {0} · Turn on the relay on {0} to pair from another network", hubName)).FontSize(FSSm).TextColor(k.OrangeFG).TextAlign(ui.Center).AlignSelf(ui.Center)
			} else {
				ui.Row(c).Gap(6).AlignItems(ui.Center).AlignSelf(ui.Center).Children(func() {
					ui.Text(c, T("The phone must be on the same network as {0}", hubName)).FontSize(FSSm).TextColor(k.OrangeFG)
					if Btn(c, T("Turn on the relay"), "", BtnGhost, BtnSm).Clicked() {
						a.Go("/settings")
					}
				})
			}
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Center).Children(func() {
			if st.perm == "" {
				st.perm = "full"
			}
			var opts []Option
			for _, pm := range [][2]string{{"full", "Full"}, {"approve", "Approve"}, {"view", "View only"}} {
				opts = append(opts, Option{Value: pm[0], Label: T(pm[1]), Hint: T(permMeaning[pm[0]])})
			}
			if Dropdown(c, &st.perm, opts, DropdownOpts{Small: true}).Changed() {
				a.newPairingCode()
			}
			if off := st.offer; off != nil && IconBtn(c, "link", T("Copy the link"), 14).Clicked() {
				c.WriteClipboard(st.code())
				a.Toast(T("Copied"))
			}
			if off := st.offer; off != nil {
				TickText(c, FSXs, k.Text3, Mono, countdownAt(off.Expires))
			}
			if IconBtn(c, "arrow.uturn.backward", T("New code"), 12).Clicked() && !st.busy {
				a.newPairingCode()
			}
		})
		if off := st.offer; off != nil && off.Short != "" {
			// Phones before 0.0.8 read only the long code.
			label := T("Older Paddock on the phone? Show the compatibility code")
			if st.compat {
				label = T("Show the short code")
			}
			if Btn(c, label, "", BtnGhost, BtnSm).AlignSelf(ui.Center).Clicked() {
				st.compat = !st.compat
			}
		}
		// The steps float by the button (SPEC §0.3): the code above stays put.
		how := ui.ButtonBase(c).Gap(4).Justify(ui.Start).AlignSelf(ui.Center).Label(T("How to pair"))
		how.Children(func() {
			Icon(c, "suggest", 11).TextColor(k.Text3)
			ui.Text(c, T("How to pair")).FontSize(FSXs).TextColor(k.Text3)
		})
		if how.Clicked() {
			st.how = !st.how
		}
		// Closed once the button scrolls out of view or was not shown (the
		// page was left), as kit.Popover does.
		if r := how.Bounds(); st.how && (r.W == 0 && r.H == 0 || !how.InView()) {
			st.how = false
		}
		ui.PopoverBase(c, how, &st.how, func(panel ui.Element) {
			panel.AttachTo(how, ui.AnchorBottom, ui.AnchorTop).AttachEdgeMargin(8).MarginTop(6).
				Width(300).Padding(12, 14).Gap(4).Radius(RTile).Clip().
				Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).
				Shadow(0, 16, 40, 0, ui.RGBA(30, 40, 80, .18))
			panel.Children(func() {
				for i, s := range []string{"Install Paddock on your phone", "Open it and tap Scan code", "Point it at this code"} {
					ui.Text(c.Key(s), fmt.Sprint(i+1)+". "+T(s)).FontSize(FSXs).TextColor(k.Text2)
				}
				if off := st.offer; off != nil && off.Relay != "" {
					ui.Text(c, T("On another network, the phone connects through the end-to-end encrypted relay.")).FontSize(FSXs).TextColor(k.Text3).Wrap()
				}
			})
		})
	})
}

// code is the link the code shows: the short one unless the compatibility
// code was asked for (or the Hub makes no short one).
func (st *pairState) code() string {
	switch {
	case st.offer == nil:
		return ""
	case st.offer.Short != "" && !st.compat:
		return st.offer.Short
	}
	return st.offer.URL
}

// pairPhoneButton is the top bar's phone button: Devices › Phones from any
// page. Once a phone is paired and the person hid it (Devices › Phones),
// it goes.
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

// HidePairButton is the line under the paired phones that takes the top
// bar's button away, once one is paired, and brings it back.
func (a *App) HidePairButton(c *ui.Context) {
	if PairedPhones(a.Workspace()) == 0 {
		return
	}
	if a.settings.PairButtonOff {
		if Btn(c, T("Show the phone button in the top bar"), "", BtnGhost, BtnSm).Clicked() {
			a.SaveSettings(func(s *Settings) { s.PairButtonOff = false })
		}
		return
	}
	if Btn(c, T("Hide the phone button in the top bar"), "", BtnGhost, BtnSm).Clicked() {
		a.SaveSettings(func(s *Settings) { s.PairButtonOff = true })
		a.Toast(T("Hidden. Show it again in Devices › Phones."))
	}
}
