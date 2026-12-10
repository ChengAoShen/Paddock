package nui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The design tokens of frontend/src/theme.css, the same names in Go:
// every view reads colors, radii, spacing and type sizes from here and
// hard-codes none. Tok(c) returns the tokens of the frame's appearance
// (light or dark) and the user's accent.
//
//	k := nui.Tok(c)
//	ui.Text(c, "Hello").FontSize(nui.FSSm).TextColor(k.Text2)

// Radii (theme.css --r-*).
const (
	RPanel   = 18 // nav, asides, the stage's glass panels
	RSection = 20 // the board's graph
	RStrip   = 16 // quota strip, node cards
	RCard    = 14 // cards, approval cards
	RTile    = 12 // small cards, fields, menus
	RBtn     = 8
	RBtnLg   = 9
	RItem    = 9 // nav rows
	RTab     = 7 // segments
	RTag     = 6 // chips
)

// Spacing and geometry (theme.css).
const (
	Gap     = 12  // between panels on the stage
	BarH    = 52  // the top bar
	NavW    = 220 // the sidebar, expanded
	RailW   = 64  // the sidebar as an icon rail
	AsideW  = 340 // a page's right panel
	InsetPx = 8   // the frame's margin around panels
)

// Scroll bars: a thin, rounded, translucent thumb (no track) in a gutter
// that scroll views keep clear of content (Scroll, Gutter), so the bar
// never sits over what it scrolls.
const (
	ScrollThumb  = 4 // the thumb's width
	ScrollGutter = 8 // the bar's track: the thumb and 2 DIPs either side
)

// Type sizes (theme.css --fs-*).
const (
	FS     = 13
	FSSm   = 12
	FSXs   = 11
	FS2xs  = 10
	FSH1   = 24
	FSH1Lg = 26
	FSH2   = 14
	FSStat = 20
)

// Mono is the monospaced family (theme.css --mono).
const Mono = "SF Mono, ui-monospace, Menlo, Consolas, monospace"

// Accents are Settings › Accent color's choices (theme.ts), English names.
var Accents = []struct{ Hex, Name string }{
	{"#0a64d8", "Blue"}, {"#5e5ce6", "Indigo"}, {"#30a46c", "Green"}, {"#d97757", "Clay"}, {"#1d2b3a", "Navy"},
}

// DefaultAccent is the design's blue.
const DefaultAccent = "#0a64d8"

// Tokens are theme.css's custom properties for one appearance.
type Tokens struct {
	Dark bool

	Accent, AccentFG ui.Color
	AccentInk        ui.Color // text in the accent: the selected nav item
	AccentSoft       ui.Color // selection
	AccentLine       ui.Color // connectors, the lead's ring
	AccentGlow       ui.Color

	// Materials.
	GlassBG, GlassBorder, GlassHighlight, GlassShadow ui.Color
	FrostBG, FrostBorder, SheetBG                     ui.Color
	FieldBG, FieldBorder, BtnBG, BtnBorder            ui.Color
	SegOn, SegOnShadow                                ui.Color
	Well                                              ui.Color // code, tags, the search field
	Track                                             ui.Color // progress tracks
	Hairline                                          ui.Color // dividers inside panels
	Dash                                              ui.Color
	Hover                                             ui.Color
	// Scrim is behind a dialog or sheet; ScrimSoft behind a drawer or
	// the sidebar shown over the page. Darker in the dark, where a light
	// wash would not show.
	Scrim, ScrimSoft ui.Color
	// WindowTint covers the system's material under the window
	// (vibrancy); Ambient is the background without one (browsers).
	WindowTint ui.Color
	Ambient    [4]ui.Color // the base, then three washes

	// Labels.
	Text, Text2, Text3, Placeholder ui.Color

	// Status: a dot, and a pill whose word says it too.
	Green, GreenFG, GreenBG    ui.Color
	Orange, OrangeFG, OrangeBG ui.Color
	Red, RedFG, RedBG          ui.Color
	Gray, GrayFG, GrayBG       ui.Color
	BlueFG, BlueBG             ui.Color
	DiffAddFG, DiffDelFG       ui.Color
	DiffAdd, DiffDel           ui.Color
	Gold, GoldFG               ui.Color
	Badge                      ui.Color // white text on it reads at 4.5:1
}

var white, black = ui.RGB(255, 255, 255), ui.RGB(0, 0, 0)

// mix is CSS's color-mix(in srgb, a p, b), whose premultiplied alpha
// fades a towards transparent rather than darkening it.
func mix(a ui.Color, p float32, b ui.Color) ui.Color {
	if b.A == 0 {
		return a.Alpha(p)
	}
	return a.Mix(b, 1-p)
}

// NewTokens returns the tokens of an appearance and accent (#rrggbb).
func NewTokens(dark bool, accentHex string) *Tokens {
	accent := ParseHex(accentHex, ui.Hex(DefaultAccent))
	k := &Tokens{Dark: dark, Accent: accent, AccentFG: white}
	clear := ui.Color{}
	if !dark {
		k.AccentInk = mix(accent, .72, black)
		k.AccentSoft = mix(accent, .12, clear)
		k.AccentLine = mix(accent, .35, clear)
		k.GlassBG = ui.RGBA(255, 255, 255, .58)
		k.GlassBorder = ui.RGBA(255, 255, 255, .7)
		k.GlassHighlight = ui.RGBA(255, 255, 255, .9)
		k.GlassShadow = ui.RGBA(30, 40, 80, .12)
		k.FrostBG = ui.RGBA(255, 255, 255, .72)
		k.SheetBG = ui.RGB(246, 246, 248)
		k.FrostBorder = ui.RGBA(255, 255, 255, .8)
		k.FieldBG = ui.RGBA(255, 255, 255, .78)
		k.FieldBorder = ui.RGBA(0, 0, 0, .08)
		k.BtnBG = ui.RGBA(255, 255, 255, .7)
		k.BtnBorder = ui.RGBA(0, 0, 0, .15)
		k.SegOn = white
		k.SegOnShadow = ui.RGBA(0, 0, 0, .12)
		k.Well = ui.RGBA(0, 0, 0, .06)
		k.Track = ui.RGBA(0, 0, 0, .08)
		k.Hairline = ui.RGBA(0, 0, 0, .06)
		k.Dash = ui.RGBA(0, 0, 0, .25)
		k.Hover = ui.RGBA(0, 0, 0, .04)
		k.Scrim, k.ScrimSoft = ui.RGBA(0, 0, 0, .25), ui.RGBA(0, 0, 0, .12)
		k.WindowTint = ui.RGBA(246, 246, 248, .74)
		k.Ambient = [4]ui.Color{ui.Hex("#eef0f4"), ui.Hex("#e9eef7"), ui.Hex("#f6efe4"), ui.Hex("#eaf1ec")}
		k.Text, k.Text2, k.Text3, k.Placeholder = ui.Hex("#1d1d1f"), ui.Hex("#3a3a3c"), ui.Hex("#555555"), ui.Hex("#555555")
		k.GreenFG, k.GreenBG = ui.Hex("#186a32"), ui.RGBA(40, 200, 64, .14)
		k.OrangeFG, k.OrangeBG = ui.Hex("#8a4f00"), ui.RGBA(255, 159, 10, .16)
		k.RedFG, k.RedBG = ui.Hex("#c0362c"), ui.RGBA(255, 59, 48, .12)
		k.GrayFG, k.GrayBG = ui.Hex("#555555"), ui.RGBA(0, 0, 0, .06)
		k.DiffAddFG, k.DiffDelFG = ui.Hex("#1f7a3d"), ui.Hex("#c0362c")
		k.DiffAdd, k.DiffDel = ui.RGBA(40, 200, 64, .12), ui.RGBA(255, 59, 48, .1)
		k.GoldFG = ui.Hex("#7a6236")
	} else {
		k.AccentInk = mix(accent, .45, white)
		k.AccentSoft = mix(accent, .24, clear)
		k.AccentLine = mix(accent, .55, clear)
		k.GlassBG = ui.RGBA(38, 38, 42, .62)
		k.GlassBorder = ui.RGBA(255, 255, 255, .1)
		k.GlassHighlight = ui.RGBA(255, 255, 255, .08)
		k.GlassShadow = ui.RGBA(0, 0, 0, .35)
		k.FrostBG = ui.RGBA(54, 54, 60, .62)
		k.SheetBG = ui.RGB(30, 30, 33)
		k.FrostBorder = ui.RGBA(255, 255, 255, .12)
		k.FieldBG = ui.RGBA(255, 255, 255, .08)
		k.FieldBorder = ui.RGBA(255, 255, 255, .12)
		k.BtnBG = ui.RGBA(255, 255, 255, .07)
		k.BtnBorder = ui.RGBA(255, 255, 255, .16)
		k.SegOn = ui.RGBA(255, 255, 255, .2)
		k.SegOnShadow = ui.RGBA(0, 0, 0, .3)
		k.Well = ui.RGBA(255, 255, 255, .08)
		k.Track = ui.RGBA(255, 255, 255, .12)
		k.Hairline = ui.RGBA(255, 255, 255, .08)
		k.Dash = ui.RGBA(255, 255, 255, .3)
		k.Hover = ui.RGBA(255, 255, 255, .06)
		k.Scrim, k.ScrimSoft = ui.RGBA(0, 0, 0, .55), ui.RGBA(0, 0, 0, .38)
		k.WindowTint = ui.RGBA(24, 24, 26, .8)
		k.Ambient = [4]ui.Color{ui.Hex("#161618"), ui.Hex("#1d2430"), ui.Hex("#2a241c"), ui.Hex("#1a241e")}
		k.Text, k.Text2, k.Text3, k.Placeholder = ui.Hex("#f5f5f7"), ui.Hex("#e2e2e6"), ui.Hex("#c2c2c7"), ui.Hex("#c2c2c7")
		k.GreenFG, k.GreenBG = ui.Hex("#63d97a"), ui.RGBA(40, 200, 64, .2)
		k.OrangeFG, k.OrangeBG = ui.Hex("#ffc061"), ui.RGBA(255, 159, 10, .2)
		k.RedFG, k.RedBG = ui.Hex("#ff958d"), ui.RGBA(255, 59, 48, .2)
		k.GrayFG, k.GrayBG = ui.Hex("#c2c2c7"), ui.RGBA(255, 255, 255, .1)
		k.DiffAddFG, k.DiffDelFG = ui.Hex("#63d97a"), ui.Hex("#ff7b72")
		k.DiffAdd, k.DiffDel = ui.RGBA(40, 200, 64, .16), ui.RGBA(255, 59, 48, .16)
		k.GoldFG = ui.Hex("#dcc394")
		// The navy accent reads as cream on dark glass.
		if strings.EqualFold(accentHex, "#1d2b3a") {
			k.Accent, k.AccentFG = ui.Hex("#f7f2e8"), ui.Hex("#1d2b3a")
			k.AccentInk = mix(k.Accent, .45, white)
			k.AccentSoft = mix(k.Accent, .24, clear)
			k.AccentLine = mix(k.Accent, .55, clear)
		}
	}
	k.AccentGlow = mix(k.Accent, .18, clear)
	k.Green, k.Orange, k.Red, k.Gray = ui.Hex("#28c840"), ui.Hex("#ff9f0a"), ui.Hex("#ff3b30"), ui.Hex("#8e8e93")
	k.BlueFG, k.BlueBG = k.AccentInk, mix(k.Accent, .10, clear)
	k.Gold = ui.Hex("#a88d5e")
	k.Badge = ui.Hex("#b35400")
	return k
}

// ParseHex parses "#rrggbb" (or "#rgb"), else returns def.
func ParseHex(s string, def ui.Color) ui.Color {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return def
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return def
	}
	return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}

// tokens of the frame being built: set by App.applyTheme at the start of
// every frame (on the main thread), read by Tok.
var current = NewTokens(false, DefaultAccent)

// Tok returns the tokens of the frame being built. c is taken so that a
// part of the window themed apart (ui.Themed) can follow its theme's
// appearance.
func Tok(c *ui.Context) *Tokens {
	if c != nil {
		if t := c.Theme(); t != nil && t.Dark != current.Dark {
			return NewTokens(t.Dark, hexOf(current.Accent))
		}
	}
	return current
}

func hexOf(c ui.Color) string {
	const digits = "0123456789abcdef"
	b := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range []uint8{c.R, c.G, c.B} {
		b[1+2*i], b[2+2*i] = digits[v>>4], digits[v&15]
	}
	return string(b)
}

// uiTheme is MyGo's theme for the tokens: the widgets MyGo draws itself
// (text inputs, menus, tooltips, scroll bars) in Paddock's colors.
func uiTheme(base *ui.Theme, k *Tokens) *ui.Theme {
	t := *base.WithAccent(k.Accent)
	t.AccentText = k.AccentFG
	t.FontSize = FS
	t.Radius = RBtn
	t.Text = k.Text
	t.TextMuted = k.Text2
	t.Border = k.BtnBorder
	t.Selection = k.AccentSoft
	if k.Dark {
		t.Background = k.SheetBG
	} else {
		t.Background = ui.RGB(255, 255, 255)
	}
	t.Danger = k.Red
	t.Warning = k.Orange
	t.Success = k.Green
	t.ScrollbarStyle = scrollbarStyle(k)
	return &t
}

// scrollbarStyle is every scroll bar's look, liquid-glass-like: a thin
// rounded thumb of low alpha over no track, a little stronger while the
// pointer is over the bar and while it is dragged.
func scrollbarStyle(k *Tokens) ui.ScrollbarStyle {
	tint := func(a float32) ui.Color { return ui.RGBA(0, 0, 0, a) }
	if k.Dark {
		tint = func(a float32) ui.Color { return ui.RGBA(255, 255, 255, a) }
	}
	return ui.ScrollbarStyle{
		TrackWidth: ScrollGutter, ThumbWidth: ScrollThumb, MinLength: 28,
		Thumb: tint(.2), Hover: tint(.34), Active: tint(.44),
	}
}

// Scroll is the app's vertical scroll view: ui.Scroll with its gutter,
// which a gesture down over what scrolls sideways in it moves (Vertical).
// Set the right padding with Gutter when the view pads itself.
//
//	nui.Scroll(c).Grow(1).Children(func() { … })
func Scroll(c *ui.Context) ui.Element {
	return Vertical(ui.Scroll(c), nil).PaddingRight(ScrollGutter)
}

// Gutter is a right (or, for a horizontal view, bottom) padding of a
// scroll view that keeps at least ScrollGutter clear for its bar.
func Gutter(pad float32) float32 { return max(pad, ScrollGutter) }
