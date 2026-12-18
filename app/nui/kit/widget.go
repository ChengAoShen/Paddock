package kit

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The Overview's widget looks (design/prototype-v4: .wg, .wh, .wi, .wn,
// .big): the card every widget is drawn in, its head, and the big number
// of a 1×1 widget. Pages draw what is in a widget with the rest of kit.

// WidgetCard is a widget's card (.wg): a card padded 12×14, its children a
// column 8 apart, clipped to its corners.
func WidgetCard(c *ui.Context) ui.Element {
	return nui.Card(c).Padding(12, 14).Gap(8).MinWidth(0).MinHeight(0).Clip()
}

// WidgetTile is a widget's icon (.wi): a white symbol on a rounded square
// of its color, or the Secretary Bot's avatar for nui.WidgetSecretaryIcon.
func WidgetTile(c *ui.Context, icon string, color ui.Color, size float32) ui.Element {
	if icon == nui.WidgetSecretaryIcon {
		return SecretaryAvatar(c, size)
	}
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.3).Background(color).Center().Children(func() {
		nui.IconFill(c, icon, size*0.62).TextColor(ui.RGB(255, 255, 255))
	})
}

// WidgetHead is a widget's head (.wh): its tile, its name and, wider than
// one cell, its count and whatever extra builds at the right end.
func WidgetHead(c *ui.Context, icon string, color ui.Color, name string, n int, wide bool, extra func()) (title ui.Element) {
	k := nui.Tok(c)
	ui.Row(c).Gap(7).AlignItems(ui.Center).MinWidth(0).Shrink(0).Height(22).Children(func() {
		// The icon and the name are the widget's link to its page (0.0.23,
		// C11): only they open it; the rest of the widget works in place.
		title = ui.ButtonBase(c.Key("title")).Row().Gap(7).AlignItems(ui.Center).MinWidth(0).Shrink(1).Label(name)
		if title.Hovered() {
			title.Cursor(ui.CursorPointer)
		}
		title.Children(func() {
			WidgetTile(c, icon, color, 20)
			ui.Text(c, name).FontSize(nui.FSSm + 1).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
		})
		if !wide {
			return
		}
		if n > 0 {
			ui.Text(c, fmt.Sprint(n)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text3).Shrink(0)
		}
		if extra != nil {
			ui.Spacer(c)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).TextColor(k.Text3).FontSize(nui.FSXs).Children(extra)
		}
	})
	return title
}

// Muted is a line in the second text color, one line, cut with "…".
func Muted(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text2).SingleLine().MinWidth(0)
}

// Faint is a small line in the third text color, one line.
func Faint(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(nui.FSXs).TextColor(nui.Tok(c).Text3).SingleLine().MinWidth(0)
}

// ListRow is a row in a widget's list that acts on its item (.row.r): a
// button 30 high, its children in a line, hover-tinted. Read Clicked.
func ListRow(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).MinHeight(30).Padding(3, 8).Gap(8).Radius(nui.RTile - 3).AlignItems(ui.Center).MinWidth(0).Row()
	if b.Hovered() {
		b.Background(k.Hover)
	}
	return b
}

// ColorBar is a short upright bar of an item's color (.plan's color bar).
func ColorBar(c *ui.Context, col ui.Color, h float32) ui.Element {
	return ui.Box(c).Size(3, h).Radius(2).Background(col).Shrink(0)
}

// Panel is a light inset area in a widget (a suggestion, a thumbnail
// frame): a soft accent wash, rounded 11.
func Panel(c *ui.Context, col ui.Color) ui.Element {
	if col == (ui.Color{}) {
		col = nui.Tok(c).Well
	}
	return ui.Column(c).Padding(10, 12).Gap(4).Radius(11).Background(col).MinWidth(0).MinHeight(0).Clip()
}

// Node is a box of a small diagram in a widget (the organization's
// members, the request flow's nodes): a white tile rounded 9 with a
// hairline, or an orange rim when warn; a button (read Clicked). Its
// place is the caller's (Absolute, Left, Top, Size).
func Node(c *ui.Context, warn bool) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Padding(0, 8).Gap(6).Radius(9).AlignItems(ui.Center).Row().MinWidth(0).
		Background(k.SheetBG.Alpha(.96)).Shadow(0, 1, 3, 0, ui.RGBA(30, 40, 80, .05))
	if warn {
		b.Border(1.5, k.Orange)
	} else {
		b.Border(1, k.GlassBorder)
	}
	if b.Hovered() {
		b.BorderColor(k.AccentLine)
	}
	return b
}

// MapControl is a small button of a diagram's corner control (−, fit, +).
func MapControl(c *ui.Context, icon, label string) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).Center().Row().Gap(3).
		Background(k.SheetBG.Alpha(.94)).Border(1, k.GlassBorder).TextColor(k.Text2).Label(label).Tooltip(label)
	if b.Hovered() {
		b.TextColor(k.Text)
	}
	return b.Children(func() {
		if icon != "" {
			nui.Icon(c, icon, 12)
		} else {
			ui.Text(c, label).FontSize(nui.FS2xs).FontWeight(600).SingleLine()
		}
	})
}

// Thumb is a deliverable's tile in a widget: a soft colored frame,
// rounded 10, its children at its bottom. A button (read Clicked).
func Thumb(c *ui.Context, col ui.Color) ui.Element {
	b := ui.ButtonBase(c).Padding(8).Radius(10).Background(col).Column().Justify(ui.End).
		AlignItems(ui.Stretch).MinWidth(0).MinHeight(0).Clip()
	if b.Hovered() {
		b.Opacity(.9)
	}
	return b
}

// WidgetRemove is a widget's remove button in edit mode (.wg .rm): a
// white − on a round gray badge, 22 across. Place it.
func WidgetRemove(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Size(22, 22).Radius(11).Background(k.Text2).Center().
		Label(nui.T("Remove")).Tooltip(nui.T("Remove"))
	b.Children(func() { nui.Icon(c, "remove", 13).TextColor(ui.RGB(255, 255, 255)) })
	return b
}

// StatH is the most a 1×1 widget's body may be tall: a cell (86) less
// the card's padding (12 + 12), its head (22) and the gap under it (8).
const StatH = 32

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
// the number's color (the text's when zero).
func Stat(c *ui.Context, num string, col ui.Color, lines ...string) ui.Element {
	k := nui.Tok(c)
	if col == (ui.Color{}) {
		col = k.Text
	}
	size := StatSize(num)
	// A long number is drawn smaller (StatSize) and the row clips: it never
	// runs out of a 1×1 cell.
	return ui.Row(c).Gap(7).AlignItems(ui.Center).MinWidth(0).Shrink(0).Clip().Children(func() {
		// The number keeps its width: the lines beside it give way first
		// (a phone's half-width cell cut "3/4" to "3…" for a long label).
		ui.Text(c, num).FontSize(size).FontWeight(700).LineHeight(1).TextColor(col).SingleLine().Shrink(0)
		if len(lines) == 0 {
			return
		}
		ui.Column(c).Gap(1).Shrink(1).MinWidth(0).Children(func() {
			for i, s := range lines[:min(2, len(lines))] {
				t := ui.Text(c, s).FontSize(nui.FSXs).LineHeight(1.25).SingleLine().MinWidth(0)
				if i == 0 {
					t.TextColor(k.Text2).FontWeight(550)
				} else {
					t.TextColor(k.Text3)
				}
			}
		})
	})
}

// WidgetEmpty is a widget's empty state ("No reports yet"): one small
// line in the middle of the cell, as the Secretary's off card has its line
// (0.0.23). On a phone it stays at the start, as that card's does.
func WidgetEmpty(c *ui.Context, phone bool, s string) ui.Element {
	col := ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Justify(ui.Center)
	if !phone {
		col = col.AlignItems(ui.Center)
	}
	return col.Children(func() {
		t := nui.Note(c, s).MinWidth(0)
		if !phone {
			t.TextAlign(ui.Center)
		}
	})
}
