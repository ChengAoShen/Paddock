package nui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// searchPick is a field showing a choice that opens a list with a search
// box over it: the model picker's, the time zone's.
type searchPick struct {
	Label  string // names the field
	Width  float32
	Least  float32 // the list's least width
	Hint   string  // the search box's placeholder
	Anchor ui.Element
	Place  ui.Placement
	Face   func() // what the field shows, before its chevron
	// Rows makes the list for what is typed; done closes it.
	Rows func(q *ui.Signal[string], done func())
	Open *ui.Signal[bool]
	// Trig, when given, is what opens it instead of a field (a phone's row).
	Trig ui.Element
}

func (o searchPick) draw() ui.Element {
	if o.Open == nil {
		o.Open = ui.NewSignal(false)
	}
	open := o.Open
	if o.Trig.Valid() {
		o.sheet(open)
		return o.Trig.OnClick(func() { open.Set(true) })
	}
	trig := ui.ButtonBase().Style(s.Height(32), s.Padding(0, 10), s.Gap(6), s.Radius(RBtn), s.Background(tokens.FieldBG), s.BorderWidth(1), s.BorderColor(tokens.FieldBorder), s.Width(o.Width), s.NoShrink(true), s.Justify(s.Start), s.TextColor(tokens.Text),
		s.When(open, s.BorderColor(tokens.Accent), s.Shadow(s.BoxShadow{Spread: 3, Color: tokens.AccentSoft}))).Label(o.Label).Children(func() {
		o.Face()
		Icon("chevron.down", 11).Style(s.TextColor(tokens.Text3))
	}).OnClick(func() { flip(open) })
	anchor := trig
	if o.Anchor.Valid() {
		anchor = o.Anchor
	}
	if o.Place.Offset == 0 {
		o.Place.Offset = 4
	}
	o.Place.EdgeMargin = popEdge
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		q := ui.NewSignal("")
		MenuGlass(panel).Style(s.Padding(4), s.Gap(4), s.Width(max(o.Width, o.Least)))
		TextBox(q, o.Hint).AutoFocus()
		Scroll().Style(s.MaxHeight(260), s.Shrink(1), s.MinHeight(0), s.Gap(1)).Children(func() { o.Rows(q, func() { open.Set(false) }) })
	}, o.Place)
	return trig
}

// sheet is the list on a phone's sheet; its keyboard waits to be asked for.
func (o searchPick) sheet(open *ui.Signal[bool]) {
	size := ui.Current().Size()
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		q := ui.NewSignal("")
		panel.Label(o.Label)
		PhoneSheet(backdrop, panel)
		SheetHandle()
		SheetHead(func() string { return o.Label }, done)
		ui.Column().Style(s.Padding(0, 12, 12, 12), s.Gap(6), s.Shrink(1), s.MinHeight(0), s.Height(func() float32 { return size.Get().Height * .6 })).Children(func() {
			TextBox(q, o.Hint).Style(s.Height(PhoneTap), s.FontSize(15))
			Scroll().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(1)).Children(func() { o.Rows(q, done) })
		})
	})
}

// pickRow is a row of such a list; on is the one chosen.
func pickRow(on func() bool, pick func()) ui.Element {
	h := float32(28)
	if ui.Untrack(PhoneWidth()) {
		h = PhoneTap
	}
	return ui.ButtonBase().Style(s.MinHeight(h), s.Padding(0, 8), s.Gap(6), s.Radius(6), s.Justify(s.Start), s.NoShrink(true), s.FontSize(FSSm), s.TextColor(tokens.Text), s.Hover(s.Background(tokens.Hover)),
		s.When(on, s.Background(tokens.AccentSoft), s.Hover(s.Background(tokens.AccentSoft)))).OnClick(pick)
}
