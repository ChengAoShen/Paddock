package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// ── Surfaces ────────────────────────────────────────────────
//
// A page's element that is drawn on a surface of its own (a code block,
// a tag, a field-like row, a dialog's panel, a dot) gets its surface
// here, so that no page sets a background and corners itself (the guard
// test, app/nui/kit_guard_test.go). Each takes the element and gives it
// back: its size, padding and children stay the page's.

// Well puts e on the well color (an inset: code, a note, a tag, a
// thumbnail's place), rounded r (one radius, or the four corners).
func Well(e ui.Element, r ...float32) ui.Element { return Fill(e, nui.Tok().Well, r...) }

// Field gives e a field's material (.input): the field color and its
// hairline, rounded r. For a row that holds a field's parts.
func Field(e ui.Element, r ...float32) ui.Element {
	k := nui.Tok()
	return Fill(e, k.FieldBG, r...).Style(s.BorderWidth(1), s.BorderColor(k.FieldBorder))
}

// Frost gives e the frosted material of a card and its rim, rounded r
// (kit.Card is the card itself; this is for a panel of another shape).
func Frost(e ui.Element, r ...float32) ui.Element { return nui.Frost(e.Style(radius(r))) }

// DialogPanel is the panel of a dialog drawn by its page (.sheet): the
// sheet color, the glass rim and its shadow, rounded r.
func DialogPanel(e ui.Element, r ...float32) ui.Element {
	k := nui.Tok()
	return Fill(e, k.SheetBG, r...).Style(s.BorderWidth(1), s.BorderColor(k.GlassBorder), s.Shadow(s.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow}))
}

// Fill gives e one color (or one it follows), rounded r: a dot, a swatch, a
// mark on a time line, a progress bar's track and fill, a tinted note or
// badge, a button in its own color.
func Fill[C s.ColorValue](e ui.Element, col C, r ...float32) ui.Element {
	return e.Style(radius(r), s.Background(col))
}

// radius is one radius, or the four corners'.
func radius(r []float32) s.Attr {
	switch len(r) {
	case 0:
		return s.Attr{}
	case 4:
		return s.Radius(r[0], r[1], r[2], r[3])
	}
	return s.Radius(r[0])
}
