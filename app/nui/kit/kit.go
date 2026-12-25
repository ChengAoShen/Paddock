// Package kit is the app's one set of shared controls (docs/SPEC-界面.md
// §0.6, §10): cards, rows, pills, chips, quota bars, avatars, the empty
// state, segments, and what floats over a page (Popover, Drawer, Sheet).
// Pages draw with these and write no looks of their own; the guard test
// (app/nui/kit_guard_test.go) holds them to it. The looks follow the
// prototype (design/prototype-v4/index.html: .card, .pill, .chip, .bar,
// .av, .pop, .drawer, .sheet).
//
// kit builds on nui's tokens, icons and materials; nui does not import kit.
package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// ── Cards and rows ──────────────────────────────────────────

// Card is a card (.card): frost, a hairline rim, rounded 14, padded 14×16,
// its children a column 10 apart. Change the padding or gap where a page
// needs to; never its background or corners.
func Card() ui.Element {
	return nui.Card().Style(style.Padding(14, 16), style.Gap(10), style.MinWidth(0))
}

// CardButton is a card that is one button: the whole card clicks (a
// quota account opening its details). Its texts name it.
func CardButton() ui.Element {
	k := nui.Tok()
	return nui.Frost(ui.ButtonBase().Style(style.Radius(nui.RCard), style.Overflow(style.Clip))).
		Style(style.Padding(14, 16), style.Gap(10), style.MinWidth(0), style.Direction(style.Vertical), style.Justify(style.Start), style.Align(style.Stretch), style.Hover(style.BorderColor(k.AccentLine)))
}

// Row is a row of a card or list (.row): its children in a line, 8
// apart, centered across.
func Row() ui.Element {
	return ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0))
}

// ── Pills and chips ─────────────────────────────────────────

// State is a pill's state (.pill.run …).
type State string

const (
	Run  State = "run"
	Wait State = "wait"
	Err  State = "err"
	Done State = "done"
	Idle State = "idle"
)

// Tone is the state's nui tone: its one color table (nui/status.go).
func (s State) Tone() nui.Tone {
	switch s {
	case Run:
		return nui.ToneOK
	case Wait:
		return nui.ToneWarn
	case Err:
		return nui.ToneError
	case Done:
		return nui.ToneAccent
	}
	return nui.ToneGray
}

// Pill says a state in its color (.pill): 19 high, rounded 6, bold 11.
func Pill[V ui.StringValue](text V, s State) ui.Element {
	fg, bg := nui.ToneFG(s.Tone()), nui.ToneBG(s.Tone())
	return ui.Row().Style(style.Height(19), style.Padding(0, 7), style.Gap(4), style.Radius(6), style.Background(bg), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.FontSize(nui.FS2xs), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
	})
}

// Chip is a small gray tag (.chip): a plan, a role, an attribute.
func Chip[V ui.StringValue](text V) ui.Element {
	return nui.Chip("", text)
}

// ── Quota bars ──────────────────────────────────────────────

// QuotaLevel is how much of a window is left, as its bar's color says
// (nui.QuotaLevel, the one place its bounds are set).
func QuotaLevel(left int) nui.Tone { return nui.QuotaLevel(left) }

// QuotaBar is the one bar of what is left of a window (nui.QuotaBar).
func QuotaBar(left int) ui.Element { return nui.QuotaBar(left) }

// QuotaLine is one window on a line: its name, the bar, the percent
// left (red under 25) and, when reset is not "", when it resets.
func QuotaLine(name string, left int, reset string) ui.Element {
	k := nui.Tok()
	return ui.Column().Style(style.Gap(4), style.MinWidth(0)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(name).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true))
			ui.Spacer()
			col := k.Text
			if QuotaLevel(left) == nui.ToneError {
				col = nui.ToneFG(nui.ToneError)
			}
			ui.Textf("%d%%", left).Style(style.NoShrink(true), style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(col), style.SingleLine(true))
		})
		QuotaBar(left)
		if reset != "" {
			ui.Text(reset).Style(style.FontSize(nui.FS2xs), style.TextColor(k.Text3), style.SingleLine(true))
		}
	})
}

// ── Avatars ─────────────────────────────────────────────────

// Avatar is a program's or vendor's logo on a white square (.av): size
// is the tile's (22 in lists).
func Avatar(icon, name string, size float32) ui.Element {
	return nui.Mark(icon, name, size)
}

// SecretaryAvatar is the Secretary Bot's avatar (.av.bot): the white
// Paddock mark on a near-black square (nui.SecretaryAvatar). It has no
// other look.
func SecretaryAvatar(size float32) ui.Element { return nui.SecretaryAvatar(size) }

// SecretaryColor is the Secretary Bot's tile color (#1d1d1f), for where a
// color stands for it (a widget kind's).
var SecretaryColor = style.Hex("#1d1d1f")

// ── States and choices ──────────────────────────────────────

// Empty says there is nothing here and what to do: more builds what goes
// under the title, or nil.
func Empty[V ui.StringValue](title V, more func()) ui.Element { return nui.Empty(title, more) }

// Segmented is a segmented control (.seg) choosing one of options: value is
// the one on, set runs with the one chosen (nil: value is a
// *ui.Signal[string], which it sets).
func Segmented[V ui.StringValue](value V, options []nui.Option, set func(string)) ui.Element {
	return nui.Seg(value, options, set)
}

// Choice is one of a few ways to go on, a card each, one of them on: its
// icon ("" for none), what it is, a line on it, and a mark at its end.
// pick runs with a press.
func Choice(on func() bool, icon, title, sub string, pick func()) ui.Element {
	k := nui.Tok()
	rim := style.Of(style.BorderColor(k.Accent), style.Shadow(style.BoxShadow{Spread: 1, Color: k.Accent}))
	return CardButton().Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(14), style.Overflow(style.Visible), style.When(on, rim, style.Hover(rim))).
		Label(title).AccessSelected(on).OnClick(pick).Children(func() {
		if icon != "" {
			nui.Icon(icon, 20).Style(style.TextColor(k.Text), style.NoShrink(true))
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontWeight(600), style.TextColor(k.Text))
			ui.Text(sub).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text2))
		})
		ui.Box().Style(style.Width(16), style.Height(16), style.Radius(8), style.NoShrink(true), style.BorderWidth(1.5), style.BorderColor(k.BtnBorder),
			style.When(on, style.BorderWidth(5), style.BorderColor(k.Accent)))
	})
}

// SegmentedFull is Segmented across its column's width (a phone's view
// switch).
func SegmentedFull[V ui.StringValue](value V, options []nui.Option, set func(string)) ui.Element {
	return nui.SegFull(value, options, set)
}
