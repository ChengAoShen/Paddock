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
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/shellicons"
)

// ── Cards and rows ──────────────────────────────────────────

// Card is a card (.card): frost, a hairline rim, rounded 14, padded 14×16,
// its children a column 10 apart. Change the padding or gap where a page
// needs to; never its background or corners.
func Card(c *ui.Context) ui.Element {
	return nui.Card(c).Padding(14, 16).Gap(10).MinWidth(0)
}

// CardButton is a card that is one button: the whole card clicks (a
// quota account opening its details). label names it for assistive
// technology.
func CardButton(c *ui.Context, label string) ui.Element {
	k := nui.Tok(c)
	b := nui.Frost(c, ui.ButtonBase(c).Radius(nui.RCard).Clip()).Padding(14, 16).Gap(10).MinWidth(0).
		Column().Justify(ui.Start).AlignItems(ui.Stretch).Label(label)
	if b.Hovered() {
		b.BorderColor(k.AccentLine)
	}
	return b
}

// CardHead is a card's head row (.wh): an icon (a symbol name; "" for
// none), the name, a count (shown when n > 0) and, at the right end,
// whatever extra builds (nil for nothing).
func CardHead(c *ui.Context, icon, name string, n int, extra func()) ui.Element {
	k := nui.Tok(c)
	return ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
		if icon != "" {
			nui.Icon(c, icon, 15).TextColor(k.Text2).Shrink(0)
		}
		ui.Text(c, name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
		if n > 0 {
			ui.Text(c, fmt.Sprint(n)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text3).Shrink(0)
		}
		if extra != nil {
			ui.Spacer(c)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(extra)
		}
	})
}

// Row is a row of a card or list (.row): its children in a line, 8
// apart, centered across.
func Row(c *ui.Context) ui.Element {
	return ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0)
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
func Pill(c *ui.Context, text string, s State) ui.Element {
	fg, bg := nui.ToneFG(c, s.Tone()), nui.ToneBG(c, s.Tone())
	return ui.Row(c).Height(19).Padding(0, 7).Gap(4).Radius(6).Background(bg).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(nui.FS2xs).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// Chip is a small gray tag (.chip): a plan, a role, an attribute.
func Chip(c *ui.Context, text string) ui.Element {
	return nui.Chip(c, "", text)
}

// ── Quota bars ──────────────────────────────────────────────

// QuotaLevel is how much of a window is left, as its bar's color says:
// at least 50% green, 25–50 orange, under 25 red. The one place these
// bounds are set.
func QuotaLevel(left int) nui.Tone {
	switch {
	case left >= 50:
		return nui.ToneOK
	case left >= 25:
		return nui.ToneWarn
	}
	return nui.ToneError
}

// QuotaColor is the bar color of what is left (QuotaLevel).
func QuotaColor(c *ui.Context, left int) ui.Color { return nui.ToneDot(c, QuotaLevel(left)) }

// QuotaBar is a thin bar of what is left of a window (.bar): 5 high,
// percent left 0…100, colored by QuotaLevel.
func QuotaBar(c *ui.Context, left int) ui.Element {
	left = max(0, min(100, left))
	return nui.FillBar(c, float32(left)/100, QuotaColor(c, left), 5).Grow(1).MinWidth(24)
}

// QuotaLine is one window on a line: its name, the bar, the percent
// left (red under 25) and, when reset is not "", when it resets.
func QuotaLine(c *ui.Context, name string, left int, reset string) ui.Element {
	k := nui.Tok(c)
	return ui.Column(c).Gap(4).MinWidth(0).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Spacer(c)
			col := k.Text
			if QuotaLevel(left) == nui.ToneError {
				col = nui.ToneFG(c, nui.ToneError)
			}
			ui.Text(c, fmt.Sprintf("%d%%", left)).FontSize(nui.FSXs).FontWeight(600).TextColor(col).SingleLine()
		})
		QuotaBar(c, left)
		if reset != "" {
			ui.Text(c, reset).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
		}
	})
}

// ── Avatars ─────────────────────────────────────────────────

// Avatar is a program's or vendor's logo on a white square (.av): size
// is the tile's (22 in lists).
func Avatar(c *ui.Context, icon, name string, size float32) ui.Element {
	return nui.Mark(c, icon, name, size)
}

// SecretaryColor is the Secretary Bot's tile: near black.
var SecretaryColor = ui.Hex("#1d1d1f")

// SecretaryAvatar is the Secretary Bot's avatar (.av.bot): the white
// Paddock mark on a near-black square. It has no other look.
func SecretaryAvatar(c *ui.Context, size float32) ui.Element {
	inner := size * 0.72
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.27).Background(SecretaryColor).Center().Label(nui.T("Secretary Bot")).Children(func() {
		if s := shellicons.Logo("paddock"); s != nil {
			ui.Icon(c, s).Size(inner, inner).TextColor(ui.RGB(255, 255, 255))
		}
	})
}

// ── States and choices ──────────────────────────────────────

// Empty says there is nothing here and what to do: more builds what goes
// under the title, or nil.
func Empty(c *ui.Context, title string, more func()) ui.Element { return nui.Empty(c, title, more) }

// Segmented is a segmented control (.seg) choosing one of options into
// *value; Changed reports a choice.
func Segmented(c *ui.Context, value *string, options []nui.Option) ui.Element {
	return nui.Seg(c, value, options)
}
