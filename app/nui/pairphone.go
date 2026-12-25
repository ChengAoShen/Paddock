package nui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	perm   *ui.Signal[string] // what the next code gives: full, approve or view
	offer  *ui.Signal[*PairingOffer]
	err    *ui.Signal[string]
	busy   *ui.Signal[bool]
	known  map[string]bool  // the devices paired when the code was made
	compat *ui.Signal[bool] // the long code shows, for phones before 0.0.8
	phone  phonePairing     // pair_card.go: a phone pairing itself with a Hub
}

func (p *pairState) init() {
	p.perm, p.offer, p.err = ui.NewSignal("full"), ui.NewSignal[*PairingOffer](nil), ui.NewSignal("")
	p.busy, p.compat = ui.NewSignal(false), ui.NewSignal(false)
	p.phone.init()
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
	if !ok || a.pair.busy.Peek() {
		return
	}
	a.pair.busy.Set(true)
	a.pair.err.Set("")
	known := map[string]bool{}
	if w := a.Workspace(); w != nil {
		for _, d := range w.Devices {
			if d.Perm != "" {
				known[d.ID] = true
			}
		}
	}
	perm := a.pair.perm.Peek()
	run := func() {
		off, err := dp.CreatePairingOffer(perm)
		a.Update(func() {
			a.pair.busy.Set(false)
			if err != nil {
				a.pair.err.Set(ErrText(err))
				return
			}
			a.pair.known = known
			a.pair.offer.Set(off)
		})
	}
	if SyncReads {
		run()
		return
	}
	a.Background(run)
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

// newlyPaired is the name of the device paired since the code was made, if
// any.
func (a *App) newlyPaired(w *client.Workspace) (name string, ok bool) {
	if w == nil || a.pair.known == nil {
		return "", false
	}
	for _, d := range w.Devices {
		if d.Perm != "" && !d.Revoked && !a.pair.known[d.ID] {
			return d.Name, true
		}
	}
	return "", false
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
func (a *App) PairBlock(p *Page) {
	c := ui.Current()
	k := Tok()
	st := &a.pair
	ui.DynamicOn(func() string {
		ok, why := a.CanPairPhone()
		if ok {
			return "ok"
		}
		return why
	}, func(why string) {
		if why == "" {
			return
		}
		Card().Style(style.Padding(18, 20), style.Gap(10), style.MinWidth(0)).Children(func() {
			if why != "ok" {
				Note(why)
				return
			}
			hub := Pick(p, func(w *client.Workspace) string { return w.Hub.Name })
			joined := Pick(p, func(w *client.Workspace) bool { return w.Source == "hub" })
			relay := func() bool { off := st.offer.Get(); return off == nil || off.Relay != "" }

			// now moves only as a code runs out; till then the countdown
			// moves as a drawing (TickText).
			now := ui.NewSignal(c.Now())
			ui.Watch(st.offer.Get, func(off, _ *PairingOffer) {
				now.Set(c.Now())
				if off != nil {
					ui.OnCleanup(c.After(off.Expires.Sub(c.Now())+10*time.Millisecond, func() { now.Set(c.Now()) }))
				}
			})
			paired := ui.NewMemo(func() string {
				st.offer.Get() // known changes with it
				name, _ := a.newlyPaired(p.Workspace())
				return name
			})
			look := ui.NewMemo(func() PairLook {
				off := st.offer.Get()
				switch {
				case paired.Get() != "":
					return PairDone
				case off != nil && now.Get().Before(off.Expires):
					return PairLive
				case off != nil && !st.busy.Get():
					return PairExpired
				}
				return PairWaiting
			})
			// Shown, or shown again: a code, when there is none that lives.
			ui.Watch(p.Route.Active, func(on, _ bool) {
				if off := st.offer.Peek(); on && paired.Peek() == "" && st.err.Peek() == "" && (off == nil || !c.Now().Before(off.Expires)) {
					a.newPairingCode()
				}
			})
			// Paired: a check and who for a moment, then a new code.
			since := ui.NewSignal(time.Time{})
			ui.Watch(paired.Get, func(name, _ string) {
				if name == "" {
					since.Set(time.Time{})
					return
				}
				since.Set(c.Now())
				ui.OnCleanup(c.After(4*time.Second, a.newPairingCode))
			})

			ui.Box().Style(style.Width(pairDisc), style.Height(pairDisc), style.NoShrink(true), style.AlignSelf(style.Center), style.Margin(4, 0, 4, 0)).Children(func() {
				PairCode(st.code, look.Get, since.Get, pairDisc)
				ui.Show(func() bool { return look.Get() == PairExpired }, func() {
					ui.Box().Style(fillAll, style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						Btn(T("Refresh"), "arrow.uturn.backward", BtnPrimary, BtnMd).OnClick(a.newPairingCode)
					})
				})
			})
			ui.Show(func() bool { return paired.Get() != "" }, func() {
				ui.Text(func() string { return T("Paired with {0}", paired.Get()) }).Style(style.FontWeight(600), style.TextColor(k.GreenFG), style.AlignSelf(style.Center))
			}, func() {
				center := style.AlignSelf(style.Center)
				Note(func() string {
					if joined.Get() {
						return T("Scan to pair with {0}", hub.Get())
					}
					return T("Scan with the Paddock app")
				}).Style(style.TextColor(k.Text), center)
				shownText(st.err.Get, func() ui.Element { return ErrorText(st.err) })
				// The one warning: from away it will not work.
				ui.Show(func() bool { return !relay() }, func() {
					warn := func(say string) ui.Element {
						return Note(func() string { return T(say, hub.Get()) }).Style(style.TextColor(k.OrangeFG), style.TextAlign(style.Center))
					}
					ui.Show(joined, func() {
						warn("The phone must be on the same network as {0} · Turn on the relay on {0} to pair from another network").Style(center)
					}, func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center), center).Children(func() {
							warn("The phone must be on the same network as {0}")
							Btn(T("Turn on the relay"), "", BtnGhost, BtnSm).OnClick(func() { a.Go("/settings") })
						})
					})
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center), center).Children(func() {
					var opts []Option
					for _, pm := range [][2]string{{"full", "Full"}, {"approve", "Approve"}, {"view", "View only"}} {
						opts = append(opts, Option{Value: pm[0], Label: T(pm[1]), Hint: T(permMeaning[pm[0]])})
					}
					Dropdown(st.perm, opts, DropdownOpts{Small: true}, func(v string) {
						st.perm.Set(v)
						a.newPairingCode()
					})
					ui.DynamicOn(st.offer.Get, func(off *PairingOffer) {
						if off == nil {
							return
						}
						IconBtn("link", T("Copy the link"), 14).OnClick(func() {
							c.WriteClipboard(st.code())
							a.Toast(T("Copied"))
						})
						TickText(FSXs, k.Text3, Mono, countdownAt(off.Expires))
					})
					IconBtn("arrow.uturn.backward", T("New code"), 12).Disabled(st.busy).OnClick(a.newPairingCode)
				})
				ui.Show(func() bool { off := st.offer.Get(); return off != nil && off.Short != "" }, func() {
					// Phones before 0.0.8 read only the long code.
					Btn(func() string {
						if st.compat.Get() {
							return T("Show the short code")
						}
						return T("Older Paddock on the phone? Show the compatibility code")
					}, "", BtnGhost, BtnSm).Style(center).OnClick(func() { flip(st.compat) })
				})
				// The steps float by the button (SPEC §0.3): the code above
				// stays put.
				open := ui.NewSignal(false)
				how := ui.ButtonBase().Style(style.Gap(4), center, style.FontSize(FSXs), style.TextColor(k.Text3)).Label(T("How to pair")).Children(func() {
					Icon("suggest", 11)
					ui.Text(T("How to pair"))
				}).OnClick(func() { flip(open) })
				Popover(how, open, PopoverOpts{Width: 300, Align: style.Center}, func(func()) {
					for i, step := range []string{"Install Paddock on your phone", "Open it and tap Scan code", "Point it at this code"} {
						ui.Text(fmt.Sprint(i+1) + ". " + T(step)).Style(style.FontSize(FSXs))
					}
					ui.Show(func() bool { return st.offer.Get() != nil && relay() }, func() {
						Faint(T("On another network, the phone connects through the end-to-end encrypted relay."))
					})
				})
			})
		})
	})
}

// code is the link the code shows: the short one unless the compatibility
// code was asked for (or the Hub makes no short one).
func (st *pairState) code() string {
	off := st.offer.Get()
	switch {
	case off == nil:
		return ""
	case off.Short != "" && !st.compat.Get():
		return off.Short
	}
	return off.URL
}

// pairPhoneButton is the top bar's phone button: Devices › Phones from any
// page. Once a phone is paired and the person hid it (Devices › Phones),
// it goes.
func (a *App) pairPhoneButton() {
	k := Tok()
	ui.Show(func() bool {
		ok, _ := a.CanPairPhone()
		return ok && !(a.Settings().PairButtonOff && PairedPhones(a.Workspace()) > 0)
	}, func() {
		Frost(ui.ButtonBase().Style(style.Width(34), style.Height(30), style.Radius(15), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))).
			Style(style.TextColor(k.Text), style.Hover(style.Background(k.SegOn))).Label(T("Pair your phone")).Tooltip(T("Pair your phone")).
			Children(func() { Icon("qrcode", 16) }).OnClick(a.OpenPairPhone)
	})
}

// HidePairButton is the line under the paired phones that takes the top
// bar's button away, once one is paired, and brings it back.
func (a *App) HidePairButton() {
	ui.Show(func() bool { return PairedPhones(a.Workspace()) > 0 }, func() {
		off := func() bool { return a.Settings().PairButtonOff }
		Btn(func() string {
			if off() {
				return T("Show the phone button in the top bar")
			}
			return T("Hide the phone button in the top bar")
		}, "", BtnGhost, BtnSm).OnClick(func() {
			hide := !off()
			a.SaveSettings(func(s *Settings) { s.PairButtonOff = hide })
			if hide {
				a.Toast(T("Hidden. Show it again in Devices › Phones."))
			}
		})
	})
}
