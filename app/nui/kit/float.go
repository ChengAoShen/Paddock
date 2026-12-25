package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// What opens over a page (SPEC §0.3): nothing that opens is put in the
// page's flow, pushing what is under it down. Details and menus float by
// the button that opened them (Popover), editors slide in from the right
// (Drawer), and on a phone both come up from the bottom (Sheet).

// PopoverOpts place and size a Popover (nui.PopoverOpts).
type PopoverOpts = nui.PopoverOpts

// Popover shows body in a floating panel by anchor while open (.pop): the
// one floating panel of the app (nui.Popover). A sheet at a phone's width.
func Popover(anchor ui.Element, open *ui.Signal[bool], opts PopoverOpts, body func(done func())) {
	nui.Popover(anchor, open, opts, body)
}

// DrawerW is a drawer's width (.drawer).
const DrawerW = 380

// Drawer slides a panel in at the window's right edge while open
// (.drawer): its title and a Close button, body scrolling under them and
// foot's buttons at its bottom (foot may be nil). Escape, the Close button
// or a press on the dimmed page closes it, except with nui.Busy (unsaved
// input), which only Escape and Close close. On a phone it is a Sheet.
// body and foot run as it opens, and get done, which closes it. nui.Wide
// makes it wider than DrawerW.
func Drawer[V ui.StringValue](open *ui.Signal[bool], title V, body, foot func(done func()), opts ...nui.DialogOpt) {
	phone, size, w := nui.PhoneWidth(), ui.Current().Size(), nui.WidthOf(opts, DrawerW)
	nui.GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		panel.Label(title)
		if ui.Untrack(phone) {
			nui.PhoneSheet(backdrop, panel)
		} else {
			k := nui.Tok()
			// The backdrop is a column: the panel, the window's height, sits
			// at its right end.
			backdrop.Style(s.Background(k.ScrimSoft), s.Justify(s.Start), s.Align(s.End), s.Padding(0))
			h := func() float32 { return size.Get().Height }
			// Opaque: at .97 the page's text showed through the form.
			panel.Style(s.Width(func() float32 { return min(w, size.Get().Width-32) }), s.Height(h), s.MaxHeight(h), s.Background(k.SheetBG),
				s.Shadow(s.BoxShadow{X: -10, Blur: 40, Color: s.RGBA(30, 40, 80, .15)}))
		}
		floatBody(nui.StringOf(title), body, foot, done)
	}, opts...)
}

// Sheet shows a panel from the bottom of the window while open: the
// phone's dialogs (SPEC §9), whatever the width. It closes as Drawer does.
func Sheet[V ui.StringValue](open *ui.Signal[bool], title V, body, foot func(done func()), opts ...nui.DialogOpt) {
	nui.GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		panel.Label(title)
		nui.PhoneSheet(backdrop, panel)
		nui.SheetHandle()
		floatBody(nui.StringOf(title), body, foot, done)
	}, opts...)
}

// floatBody is a drawer's or sheet's content: the head with the title and
// Close, the body scrolling, the foot.
func floatBody(title func() string, body, foot func(done func()), done func()) {
	nui.SheetHead(title, done)
	nui.Scroll().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(6, 18-nui.ScrollGutter, 18, 18), s.Gap(12)).Children(func() { body(done) })
	})
	if foot != nil {
		ui.Row().Style(s.Padding(12, 18, 16, 18), s.Gap(8), s.Justify(s.End), s.NoShrink(true)).Children(func() { foot(done) })
	}
}
