package nui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// What closes a dialog by accident: the click that brings the window to
// the front (the owner goes to the browser and comes back by clicking the
// window, and the click lands on the scrim), and a click outside a dialog
// with work in it. The dialogs of this package and of the pages go through
// GuardDialog, which keeps both from closing it.

// activationGrace is how long after the window is active again a click
// outside a dialog is the click that brought it back, not one to close it.
const activationGrace = 600 * time.Millisecond

var guard struct {
	away  bool      // the window was seen inactive, since it was last active
	since time.Time // when it became active again
}

// justActivated reports whether the window became active again a moment
// ago, or is not active: a click outside a dialog now is not meant to
// close it. Call it once in a frame that builds a dialog.
func justActivated(c *ui.Context) bool {
	if !c.WindowActive() {
		guard.away = true
		return true
	}
	if guard.away {
		guard.away, guard.since = false, c.Now()
	}
	return !guard.since.IsZero() && c.Now().Sub(guard.since) < activationGrace
}

// DialogOpt is a setting of a dialog: Busy, EscapeAsks.
type DialogOpt func(*dialogCfg)

type dialogCfg struct {
	busy, locked bool
	asks         func()
}

// Busy marks a dialog with work in it: a sign-in waiting, a code shown,
// text typed, an import running. A click outside it does not close it; the
// Close button and Escape do.
func Busy(busy bool) DialogOpt { return func(g *dialogCfg) { g.busy = busy } }

// EscapeAsks makes Escape, in a dialog marked Busy, call ask instead of
// closing it: the dialog shows its question, and closes if it is answered
// so.
func EscapeAsks(ask func()) DialogOpt { return func(g *dialogCfg) { g.asks = ask } }

// Locked keeps a dialog open until one of its own buttons closes it: no
// Close button, no click outside, and Escape only calls EscapeAsks's ask
// (a sign-in waiting, whose one way out is its Cancel).
func Locked(locked bool) DialogOpt { return func(g *dialogCfg) { g.locked = locked } }

func dialogOpts(opts []DialogOpt) dialogCfg {
	var g dialogCfg
	for _, o := range opts {
		o(&g)
	}
	return g
}

// GuardDialog is ui.DialogBase that a click bringing the window to the
// front does not close, nor, with Busy, any click outside. Close-buttons
// set *closed (the dialog's own, set in fn) rather than *open.
func GuardDialog(c *ui.Context, open *bool, opts []DialogOpt, fn func(backdrop, panel ui.Element, closed *bool)) ui.Element {
	g := dialogOpts(opts)
	if !*open {
		return ui.Element{}
	}
	protect := justActivated(c)
	o, closed := true, false
	p := ui.DialogBase(c, &o, func(backdrop, panel ui.Element) {
		phoneFit(c, backdrop, panel)
		prevCloser := sheetCloser
		sheetCloser = nil
		if !g.busy && !g.locked {
			// A swipe down closes it as a click outside does.
			sheetCloser = func() { closed = true }
		}
		fn(backdrop, panel, &closed)
		sheetCloser = prevCloser
	})
	switch {
	case closed:
		*open = false
	case !o:
		// Dismissed from outside: Escape, or a click on the scrim.
		if c.KeyDown(ui.KeyEscape) {
			if (g.busy || g.locked) && g.asks != nil {
				g.asks()
			} else if !g.locked {
				*open = false
			}
		} else if !g.busy && !g.locked && !protect {
			*open = false
		}
	}
	return p
}

// phoneFit keeps a dialog in a phone's window inside what the system
// leaves free (the bars, the home indicator, the keyboard; the dialogs
// draw over the whole window), and no wider than the window. fn may change
// both after (PhoneSheet does).
func phoneFit(c *ui.Context, backdrop, panel ui.Element) {
	ww, _ := c.Size()
	if ww > phoneSheetW {
		return
	}
	t, r, b, l := c.SafeArea()
	backdrop.Padding(t, r, b, l)
	panel.MaxWidth(ww - r - l - 32)
}

// PhoneSheet makes a dialog a sheet from the bottom of a phone's window:
// the window's width, its top corners round, its background reaching the
// bottom edge and its content above what the system draws there (the home
// indicator, the keyboard), as the conversation's composer is.
func PhoneSheet(c *ui.Context, backdrop, panel ui.Element) {
	ww, _ := c.Size()
	_, r, b, l := c.SafeArea()
	backdrop.Justify(ui.End).AlignItems(ui.Stretch).PaddingBottom(0)
	panel.Width(ww-r-l).MaxWidth(ww-r-l).Radius(18, 18, 0, 0).PaddingBottom(b)
	// A swipe down from its top edge closes it (sheetgrip.go): under what
	// the sheet holds, so a button at its top still takes its taps.
	SheetGrip(c, panel, sheetCloser)
}
