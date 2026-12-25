package kit

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The Overview's widget looks (design/prototype-v4: .wg, .wh, .wi, .wn,
// .big): the card every widget is drawn in, its head, and the big number
// of a 1×1 widget. Pages draw what is in a widget with the rest of kit.

// WidgetCard is a widget's card (.wg): a card padded 12×14, its children a
// column 8 apart, clipped to its corners.
func WidgetCard() ui.Element {
	return nui.Card().Style(style.Padding(12, 14), style.Gap(8), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip))
}

// WidgetTile is a widget's icon (.wi): a white symbol on a rounded square
// of its color, or the Secretary Bot's avatar for nui.WidgetSecretaryIcon.
func WidgetTile(icon string, color style.Color, size float32) ui.Element {
	if icon == nui.WidgetSecretaryIcon {
		return SecretaryAvatar(size)
	}
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(size*0.3), style.Background(color), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		nui.IconFill(icon, size*0.62).Style(style.TextColor(style.RGB(255, 255, 255)))
	})
}

// WidgetHead is a widget's head (.wh): its tile, its name and, wider than
// one cell, its count (nil for none) and whatever extra builds at the right
// end. It returns the title, the widget's link to its page: give it
// OnClick.
func WidgetHead[V ui.StringValue](icon string, color style.Color, name V, n func() int, wide bool, extra func()) (title ui.Element) {
	k := nui.Tok()
	ui.Row().Style(style.Gap(7), style.Align(style.Center), style.MinWidth(0), style.NoShrink(true), style.Height(22)).Children(func() {
		// The icon and the name are the widget's link to its page (0.0.23,
		// C11): only they open it; the rest of the widget works in place.
		title = ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(7), style.Align(style.Center), style.MinWidth(0), style.Shrink(1), style.Cursor(style.CursorPointer)).Label(name).Children(func() {
			WidgetTile(icon, color, 20)
			ui.Text(name).Style(style.FontSize(nui.FSSm+1), style.FontWeight(650), style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
		if !wide {
			return
		}
		if n != nil {
			ui.Show(func() bool { return n() > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(n()) }).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text3), style.NoShrink(true))
			})
		}
		if extra != nil {
			ui.Spacer()
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0), style.TextColor(k.Text3), style.FontSize(nui.FSXs)).Children(extra)
		}
	})
	return title
}

// Muted is a line in the second text color, one line, cut with "…".
func Muted[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(nui.FSSm), style.TextColor(nui.Tok().Text2), style.SingleLine(true), style.MinWidth(0))
}

// Faint is a small line in the third text color, one line.
func Faint[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(nui.FSXs), style.TextColor(nui.Tok().Text3), style.SingleLine(true), style.MinWidth(0))
}

// ListRow is a row in a widget's list that acts on its item (.row.r): a
// button 30 high, its children in a line, hover-tinted. Give it OnClick.
func ListRow() ui.Element {
	return ui.ButtonBase().Style(style.MinHeight(30), style.Padding(3, 8), style.Gap(8), style.Radius(nui.RTile-3), style.Align(style.Center), style.MinWidth(0), style.Direction(style.Horizontal), style.Hover(style.Background(nui.Tok().Hover)))
}

// ColorBar is a short upright bar of an item's color (.plan's color bar).
func ColorBar(col style.Color, h float32) ui.Element {
	return ui.Box().Style(style.Width(3), style.Height(h), style.Radius(2), style.Background(col), style.NoShrink(true))
}

// Panel is a light inset area in a widget (a suggestion, a thumbnail
// frame): a soft accent wash, rounded 11.
func Panel(col style.Color) ui.Element {
	if !col.IsSet() {
		col = nui.Tok().Well
	}
	return ui.Column().Style(style.Padding(10, 12), style.Gap(4), style.Radius(11), style.Background(col), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip))
}

// Node is a box of a small diagram in a widget (the organization's
// members, the request flow's nodes): a white tile rounded 9 with a
// hairline, or an orange rim while warn; a button (give it OnClick). Its
// place is the caller's (Absolute, Left, Top, Width, Height).
func Node[V ui.BoolValue](warn V) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(style.Padding(0, 8), style.Gap(6), style.Radius(9), style.Align(style.Center), style.Direction(style.Horizontal), style.MinWidth(0), style.Background(k.SheetBG.Alpha(.96)),
		style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: style.RGBA(30, 40, 80, .05)}), style.BorderWidth(1), style.BorderColor(k.GlassBorder),
		style.When(nui.BoolOf(warn), style.BorderWidth(1.5), style.BorderColor(k.Orange)), style.Hover(style.BorderColor(k.AccentLine)))
}

// MapControl is a small button of a diagram's corner control (−, fit, +).
func MapControl(icon, label string) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(style.Height(22), style.Padding(0, 6), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Direction(style.Horizontal), style.Gap(3), style.Background(k.SheetBG.Alpha(.94)), style.BorderWidth(1), style.BorderColor(k.GlassBorder),
		style.TextColor(k.Text2), style.Hover(style.TextColor(k.Text))).Label(label).Tooltip(label).Children(func() {
		if icon != "" {
			nui.Icon(icon, 12)
		} else {
			ui.Text(label).Style(style.FontSize(nui.FS2xs), style.FontWeight(600), style.SingleLine(true))
		}
	})
}

// Thumb is a deliverable's tile in a widget: a soft colored frame,
// rounded 10, its children at its bottom. A button (give it OnClick).
func Thumb(col style.Color) ui.Element {
	return ui.ButtonBase().Style(style.Padding(8), style.Radius(10), style.Background(col), style.Direction(style.Vertical), style.Justify(style.End), style.Align(style.Stretch), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip), style.Hover(style.Opacity(.9)))
}

// WidgetRemove is a widget's remove button in edit mode (.wg .rm): a
// white − on a round gray badge, 22 across. Place it.
func WidgetRemove() ui.Element {
	return ui.ButtonBase().Style(style.Width(22), style.Height(22), style.Radius(11), style.Background(nui.Tok().Text2), style.Align(style.Center), style.Justify(style.Center)).
		Label(nui.T("Remove")).Tooltip(nui.T("Remove")).
		Children(func() { nui.Icon("remove", 13).Style(style.TextColor(style.RGB(255, 255, 255))) })
}

// StatH is the most a 1×1 widget's body may be tall: a cell (86) less
// the card's padding (12 + 12), its head (22) and the gap under it (8).
const StatH = 32

// BodyH is how tall the body of a widget h cells high is: its cells and the
// gaps between them, less the card's padding and head. What a widget lists
// goes by it.
func BodyH(h int) float32 { return float32(h)*86 + float32(h-1)*14 - 54 }

// PhoneRows is how many rows least high a phone's widget h cells high has
// room for.
func PhoneRows(h int, least float32) int { return max(1, int(BodyH(h)/least)) }

// StatSize is the number's size in a Stat: smaller the longer it is.
func StatSize(num string) float32 {
	switch n := len([]rune(num)); {
	case n > 7:
		return 15
	case n > 4:
		return 18
	}
	return 24
}

// Stat is a 1×1 widget's body (.wg.xs .wb): the big number and, beside it,
// up to two short lines (the first in the second text color, the second
// fainter), each cut with "…", so it fits in StatH whatever the cell's
// width or the language. A long number (a time) is drawn smaller. col is
// the number's color (the text's when zero), or one it follows.
func Stat[V ui.StringValue, C style.ColorValue](num V, col C, lines ...func() string) ui.Element {
	k := nui.Tok()
	text := nui.StringOf(num)
	// A long number is drawn smaller (StatSize) and the row clips: it never
	// runs out of a 1×1 cell.
	return ui.Row().Style(style.Gap(7), style.Align(style.Center), style.MinWidth(0), style.NoShrink(true), style.Overflow(style.Clip)).Children(func() {
		// The number keeps its width: the lines beside it give way first
		// (a phone's half-width cell cut "3/4" to "3…" for a long label).
		ui.Text(text).Style(style.FontSize(func() float32 { return StatSize(text()) }), style.FontWeight(700), style.LineHeight(1), style.TextColor(k.Text), style.TextColor(col), style.SingleLine(true), style.NoShrink(true))
		if len(lines) == 0 {
			return
		}
		ui.Column().Style(style.Gap(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
			for i, line := range lines[:min(2, len(lines))] {
				look := style.Of(style.TextColor(k.Text3))
				if i == 0 {
					look = style.Of(style.TextColor(k.Text2), style.FontWeight(550))
				}
				ui.Text(line).Style(style.FontSize(nui.FSXs), style.LineHeight(1.25), style.SingleLine(true), style.MinWidth(0), look)
			}
		})
	})
}

// WidgetEmpty is a widget's empty state ("No reports yet"): one small
// line in the middle of the cell, as the Secretary's off card has its line
// (0.0.23). On a phone it stays at the start, as that card's does.
func WidgetEmpty[V ui.StringValue](phone bool, s V) ui.Element {
	at, words := style.Center, style.Center
	if phone {
		at, words = style.Stretch, style.Start
	}
	return ui.Column().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Justify(style.Center), style.Align(at)).Children(func() {
		nui.Note(s).Style(style.MinWidth(0), style.TextAlign(words))
	})
}
