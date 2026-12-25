package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The rows of a phone's pages (SPEC §9): a card of whole-width rows, each
// one thing to tap, its words in two sizes. Every page's are these.

// Sizes of a phone's text: what a row is, and the line under it.
const (
	PhoneTitle = 15
	PhoneSub   = 13
)

// PhoneRow is a row to tap, at least a finger high (nui.PhoneTap); its
// children in a line. label names it; give it OnClick.
func PhoneRow[V ui.StringValue](label V) ui.Element {
	return ui.ButtonBase().Style(s.MinHeight(nui.PhoneTap), s.Padding(6, 14), s.Gap(12), s.Justify(s.Start), s.Align(s.Center), s.Width(s.Fill),
		s.Hover(s.Background(nui.Tok().Hover))).Label(label)
}

// PhoneText is a line of a row, cut with "…".
func PhoneText[V ui.StringValue, C s.ColorValue](text V, size float32, col C) ui.Element {
	return ui.Text(text).Style(s.FontSize(size), s.TextColor(col), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
}

// PhoneHead is a row's first line.
func PhoneHead[V ui.StringValue](text V) ui.Element {
	return PhoneText(text, PhoneTitle, nui.Tok().Text).Style(s.FontWeight(600))
}

// PhoneLine is the line under it.
func PhoneLine[V ui.StringValue](text V) ui.Element {
	return PhoneText(text, PhoneSub, nui.Tok().Text2)
}

// PhoneTwo are a row's lines, one under the other, in the room its icon and
// its end leave.
func PhoneTwo(lines func()) ui.Element {
	return ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(lines)
}

// PhoneMore is the chevron at the end of a row that opens something.
func PhoneMore() { nui.Icon("chevron.right", 14).Style(s.TextColor(nui.Tok().Text3), s.NoShrink(true)) }

// PhoneGroup is a card of rows under its name ("" for none).
func PhoneGroup[V ui.StringValue](label V, rows func()) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		PhoneLine(label).Style(s.FontWeight(600), s.Padding(4, 14, 0, 14))
		nui.CardList(rows)
	})
}

// PhoneSetting is a row that says a setting and its value, and opens what
// changes it.
func PhoneSetting[V, W ui.StringValue](name V, value W) ui.Element {
	return PhoneRow(name).Style(s.MinHeight(48)).Children(func() {
		k := nui.Tok()
		PhoneText(name, 16, k.Text).Style(s.NoShrink(true))
		PhoneText(value, PhoneTitle, k.Text2).Style(s.Grow(1), s.Basis(0), s.TextAlign(s.End))
		PhoneMore()
	})
}

// PhoneBtn is a button of a phone's card or sheet: a finger high, its row
// shared equally.
func PhoneBtn[V ui.StringValue](label V, kind nui.BtnKind) ui.Element {
	return nui.Btn(label, "", kind, nui.BtnMd).Style(s.Height(nui.PhoneTap), s.Radius(nui.RTile), s.FontSize(PhoneTitle), s.Grow(1), s.Basis(0), s.MinWidth(0))
}

// PhoneLink is a quieter button beside those: words in the accent.
func PhoneLink[V ui.StringValue](label V) ui.Element {
	return ui.ButtonBase().Style(s.Height(nui.PhoneTap), s.MinWidth(nui.PhoneTap), s.NoShrink(true)).Label(label).Children(func() {
		PhoneText(label, 14, nui.Tok().AccentInk).Style(s.FontWeight(500))
	})
}

// PhoneRound is a round button of a phone's composer: a finger's target
// around a smaller disc; main is the one that does it, in the accent.
func PhoneRound[V ui.StringValue](icon string, label V, main bool) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(s.Width(nui.PhoneTap), s.Height(nui.PhoneTap), s.NoShrink(true), s.Disabled(s.Opacity(.35))).Label(label).Children(func() {
		c := ui.Row().Style(s.Width(36), s.Height(36), s.Radius(18), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text2))
		if main {
			c.Style(s.Background(k.Accent), s.TextColor(k.AccentFG))
		}
		c.Children(func() {
			if icon == "stop" {
				nui.IconFill(icon, 18)
			} else {
				nui.Icon(icon, 20)
			}
		})
	})
}

// PhoneStatH is the most a phone's 1×1 widget's body may be tall: its least
// cell (98) less what StatH leaves out.
const PhoneStatH = 44

// PhoneStat is a phone's 1×1 widget: the number and whose it is, and a line
// under them.
func PhoneStat[V ui.StringValue, C s.ColorValue](num V, col C, name, line func() string) {
	k := nui.Tok()
	ui.Column().Style(s.MinWidth(0), s.Gap(1)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.Height(27)).Children(func() {
			ui.Text(num).Style(s.FontSize(24), s.FontWeight(700), s.LineHeight(1), s.TextColor(k.Text), s.TextColor(col), s.SingleLine(true), s.NoShrink(true))
			PhoneText(name, PhoneSub, k.Text).Style(s.FontWeight(600))
		})
		PhoneText(line, 12, k.Text2)
	})
}
