package kit

import (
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
func Well(c *ui.Context, e ui.Element, r ...float32) ui.Element {
	return e.Radius(r...).Background(nui.Tok(c).Well)
}

// Field gives e a field's material (.input): the field color and its
// hairline, rounded r. For a row that holds a field's parts.
func Field(c *ui.Context, e ui.Element, r ...float32) ui.Element {
	k := nui.Tok(c)
	return e.Radius(r...).Background(k.FieldBG).Border(1, k.FieldBorder)
}

// Frost gives e the frosted material of a card and its rim, rounded r
// (kit.Card is the card itself; this is for a panel of another shape).
func Frost(c *ui.Context, e ui.Element, r ...float32) ui.Element {
	return nui.Frost(c, e.Radius(r...))
}

// DialogPanel is the panel of a dialog drawn by its page (.sheet): the
// sheet color, the glass rim and its shadow, rounded r.
func DialogPanel(c *ui.Context, e ui.Element, r ...float32) ui.Element {
	k := nui.Tok(c)
	return e.Radius(r...).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow)
}

// Fill gives e one color, rounded r: a dot, a swatch, a mark on a time
// line, a progress bar's track and fill, a tinted note or badge, a button
// in its own color.
func Fill(e ui.Element, col ui.Color, r ...float32) ui.Element {
	return e.Radius(r...).Background(col)
}
