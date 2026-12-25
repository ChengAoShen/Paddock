package nui

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The design tokens of theme.css, the same names in Go: every view reads
// colors, radii, spacing and type sizes from here and hard-codes none.
// Tok's colors follow the window's appearance and the user's accent as
// they paint: a style holds one as a plain value, with no binding.
//
//	k := nui.Tok()
//	ui.Text("Hello").Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))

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

// Tokens are theme.css's custom properties.
type Tokens struct {
	Accent, AccentFG style.Color
	AccentInk        style.Color // text in the accent: the selected nav item
	AccentSoft       style.Color // selection
	AccentLine       style.Color // connectors, the lead's ring
	AccentGlow       style.Color

	// Materials.
	GlassBG, GlassBorder, GlassHighlight, GlassShadow style.Color
	FrostBG, FrostBorder, SheetBG                     style.Color
	FieldBG, FieldBorder, BtnBG, BtnBorder            style.Color
	SegOn, SegOnShadow                                style.Color
	Well                                              style.Color // code, tags, the search field
	Track                                             style.Color // progress tracks
	Hairline                                          style.Color // dividers inside panels
	Dash                                              style.Color
	Hover                                             style.Color
	// Scrim is behind a dialog or sheet; ScrimSoft behind a drawer or
	// the sidebar shown over the page. Darker in the dark, where a light
	// wash would not show.
	Scrim, ScrimSoft style.Color
	// WindowTint covers the system's material under the window
	// (vibrancy); Ambient is the background without one (browsers).
	WindowTint style.Color
	Ambient    [4]style.Color // the base, then three washes

	// Labels.
	Text, Text2, Text3, Placeholder style.Color

	// Status: a dot, and a pill whose word says it too.
	Green, GreenFG, GreenBG    style.Color
	Orange, OrangeFG, OrangeBG style.Color
	Red, RedFG, RedBG          style.Color
	Gray, GrayFG, GrayBG       style.Color
	BlueFG, BlueBG             style.Color
	DiffAddFG, DiffDelFG       style.Color
	DiffAdd, DiffDel           style.Color
	Gold, GoldFG               style.Color
	Badge                      style.Color // white text on it reads at 4.5:1
}

var white, black = style.RGB(255, 255, 255), style.RGB(0, 0, 0)

// mix is CSS's color-mix(in srgb, a p, b), whose premultiplied alpha
// fades a towards transparent rather than darkening it.
func mix(a style.Color, p float32, b style.Color) style.Color {
	if b.A == 0 {
		return a.Alpha(p)
	}
	return a.Mix(b, 1-p)
}

// tokensOf are the tokens of one appearance and accent (#rrggbb), as
// plain colors.
func tokensOf(dark bool, accentHex string) *Tokens {
	accent := ParseHex(accentHex, style.Hex(DefaultAccent))
	k := &Tokens{Accent: accent, AccentFG: white}
	clear := style.Color{}
	if !dark {
		k.AccentInk = mix(accent, .72, black)
		k.AccentSoft = mix(accent, .12, clear)
		k.AccentLine = mix(accent, .35, clear)
		k.GlassBG = style.RGBA(255, 255, 255, .58)
		k.GlassBorder = style.RGBA(255, 255, 255, .7)
		k.GlassHighlight = style.RGBA(255, 255, 255, .9)
		k.GlassShadow = style.RGBA(30, 40, 80, .12)
		k.FrostBG = style.RGBA(255, 255, 255, .72)
		k.SheetBG = style.RGB(246, 246, 248)
		k.FrostBorder = style.RGBA(255, 255, 255, .8)
		k.FieldBG = style.RGBA(255, 255, 255, .78)
		k.FieldBorder = style.RGBA(0, 0, 0, .08)
		k.BtnBG = style.RGBA(255, 255, 255, .7)
		k.BtnBorder = style.RGBA(0, 0, 0, .15)
		k.SegOn = white
		k.SegOnShadow = style.RGBA(0, 0, 0, .12)
		k.Well = style.RGBA(0, 0, 0, .06)
		k.Track = style.RGBA(0, 0, 0, .08)
		k.Hairline = style.RGBA(0, 0, 0, .06)
		k.Dash = style.RGBA(0, 0, 0, .25)
		k.Hover = style.RGBA(0, 0, 0, .04)
		k.Scrim, k.ScrimSoft = style.RGBA(0, 0, 0, .25), style.RGBA(0, 0, 0, .12)
		k.WindowTint = style.RGBA(246, 246, 248, .74)
		k.Ambient = [4]style.Color{style.Hex("#eef0f4"), style.Hex("#e9eef7"), style.Hex("#f6efe4"), style.Hex("#eaf1ec")}
		k.Text, k.Text2, k.Text3, k.Placeholder = style.Hex("#1d1d1f"), style.Hex("#3a3a3c"), style.Hex("#555555"), style.Hex("#555555")
		k.GreenFG, k.GreenBG = style.Hex("#186a32"), style.RGBA(40, 200, 64, .14)
		k.OrangeFG, k.OrangeBG = style.Hex("#8a4f00"), style.RGBA(255, 159, 10, .16)
		k.RedFG, k.RedBG = style.Hex("#c0362c"), style.RGBA(255, 59, 48, .12)
		k.GrayFG, k.GrayBG = style.Hex("#555555"), style.RGBA(0, 0, 0, .06)
		k.DiffAddFG, k.DiffDelFG = style.Hex("#1f7a3d"), style.Hex("#c0362c")
		k.DiffAdd, k.DiffDel = style.RGBA(40, 200, 64, .12), style.RGBA(255, 59, 48, .1)
		k.GoldFG = style.Hex("#7a6236")
	} else {
		k.AccentInk = mix(accent, .45, white)
		k.AccentSoft = mix(accent, .24, clear)
		k.AccentLine = mix(accent, .55, clear)
		k.GlassBG = style.RGBA(38, 38, 42, .62)
		k.GlassBorder = style.RGBA(255, 255, 255, .1)
		k.GlassHighlight = style.RGBA(255, 255, 255, .08)
		k.GlassShadow = style.RGBA(0, 0, 0, .35)
		k.FrostBG = style.RGBA(54, 54, 60, .62)
		k.SheetBG = style.RGB(30, 30, 33)
		k.FrostBorder = style.RGBA(255, 255, 255, .12)
		k.FieldBG = style.RGBA(255, 255, 255, .08)
		k.FieldBorder = style.RGBA(255, 255, 255, .12)
		k.BtnBG = style.RGBA(255, 255, 255, .07)
		k.BtnBorder = style.RGBA(255, 255, 255, .16)
		k.SegOn = style.RGBA(255, 255, 255, .2)
		k.SegOnShadow = style.RGBA(0, 0, 0, .3)
		k.Well = style.RGBA(255, 255, 255, .08)
		k.Track = style.RGBA(255, 255, 255, .12)
		k.Hairline = style.RGBA(255, 255, 255, .08)
		k.Dash = style.RGBA(255, 255, 255, .3)
		k.Hover = style.RGBA(255, 255, 255, .06)
		k.Scrim, k.ScrimSoft = style.RGBA(0, 0, 0, .55), style.RGBA(0, 0, 0, .38)
		k.WindowTint = style.RGBA(24, 24, 26, .8)
		k.Ambient = [4]style.Color{style.Hex("#161618"), style.Hex("#1d2430"), style.Hex("#2a241c"), style.Hex("#1a241e")}
		k.Text, k.Text2, k.Text3, k.Placeholder = style.Hex("#f5f5f7"), style.Hex("#e2e2e6"), style.Hex("#c2c2c7"), style.Hex("#c2c2c7")
		k.GreenFG, k.GreenBG = style.Hex("#63d97a"), style.RGBA(40, 200, 64, .2)
		k.OrangeFG, k.OrangeBG = style.Hex("#ffc061"), style.RGBA(255, 159, 10, .2)
		k.RedFG, k.RedBG = style.Hex("#ff958d"), style.RGBA(255, 59, 48, .2)
		k.GrayFG, k.GrayBG = style.Hex("#c2c2c7"), style.RGBA(255, 255, 255, .1)
		k.DiffAddFG, k.DiffDelFG = style.Hex("#63d97a"), style.Hex("#ff7b72")
		k.DiffAdd, k.DiffDel = style.RGBA(40, 200, 64, .16), style.RGBA(255, 59, 48, .16)
		k.GoldFG = style.Hex("#dcc394")
		// The navy accent reads as cream on dark glass.
		if strings.EqualFold(accentHex, "#1d2b3a") {
			k.Accent, k.AccentFG = style.Hex("#f7f2e8"), style.Hex("#1d2b3a")
			k.AccentInk = mix(k.Accent, .45, white)
			k.AccentSoft = mix(k.Accent, .24, clear)
			k.AccentLine = mix(k.Accent, .55, clear)
		}
	}
	k.AccentGlow = mix(k.Accent, .18, clear)
	k.Green, k.Orange, k.Red, k.Gray = style.Hex("#28c840"), style.Hex("#ff9f0a"), style.Hex("#ff3b30"), style.Hex("#8e8e93")
	k.BlueFG, k.BlueBG = k.AccentInk, mix(k.Accent, .10, clear)
	k.Gold = style.Hex("#a88d5e")
	k.Badge = style.Hex("#b35400")
	return k
}

// ParseHex parses "#rrggbb" (or "#rgb"), else returns def.
func ParseHex(s string, def style.Color) style.Color {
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
	return style.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}

// tokens are Tok's: each color a pair, light and dark, that the window's
// theme chooses from as it paints. Those made of the accent are of the
// theme's own colors (uiTheme), so that they follow the accent too.
var tokens = adaptiveTokens()

func adaptiveTokens() *Tokens {
	light, dark := tokensOf(false, DefaultAccent), tokensOf(true, DefaultAccent)
	k := &Tokens{}
	l, d, out := reflect.ValueOf(light).Elem(), reflect.ValueOf(dark).Elem(), reflect.ValueOf(k).Elem()
	pair := func(l, d, out reflect.Value) {
		out.Set(reflect.ValueOf(style.LightDark(l.Interface().(style.Color), d.Interface().(style.Color))))
	}
	for i := range out.NumField() {
		if f := out.Field(i); f.Kind() == reflect.Array {
			for j := range f.Len() {
				pair(l.Field(i).Index(j), d.Field(i).Index(j), f.Index(j))
			}
			continue
		}
		pair(l.Field(i), d.Field(i), out.Field(i))
	}
	p := style.Palette
	k.Accent, k.AccentFG, k.AccentInk = p.Accent, p.AccentText, p.AccentPressed
	k.AccentSoft = style.LightDark(p.Accent.Alpha(.12), p.Accent.Alpha(.24))
	k.AccentLine = style.LightDark(p.Accent.Alpha(.35), p.Accent.Alpha(.55))
	k.AccentGlow, k.BlueFG, k.BlueBG = p.Accent.Alpha(.18), k.AccentInk, p.Accent.Alpha(.10)
	return k
}

// Tok returns the tokens. They mix as colors of LightDark do (Mix, Over,
// Alpha), but those of the accent only take Alpha.
func Tok() *Tokens { return tokens }

// uiTheme is MyGo's theme for the tokens of base's appearance and an
// accent: the widgets MyGo draws itself (text inputs, menus, tooltips,
// scroll bars) in Paddock's colors. AccentPressed holds AccentInk, which
// has no place of its own in a theme (no widget of the app uses it as a
// pressed button's).
func uiTheme(base *ui.Theme, accent string) *ui.Theme {
	k := tokensOf(base.Dark, accent)
	t := *base.WithAccent(k.Accent)
	t.AccentText = k.AccentFG
	t.AccentPressed = k.AccentInk
	t.InactiveAccent = t.Accent // the same in a window behind others
	t.FontSize = FS
	t.Radius = RBtn
	t.Text = k.Text
	t.TextMuted = k.Text2
	t.Border = k.BtnBorder
	t.Selection = k.AccentSoft
	t.Background = style.RGB(255, 255, 255)
	if base.Dark {
		t.Background = k.SheetBG
	}
	t.Danger = k.Red
	t.Warning = k.Orange
	t.Success = k.Green
	t.ScrollbarStyle = scrollbarStyle(base.Dark)
	return &t
}

// scrollbarStyle is every scroll bar's look, liquid-glass-like: a thin
// rounded thumb of low alpha over no track, a little stronger while the
// pointer is over the bar and while it is dragged.
func scrollbarStyle(dark bool) ui.ScrollbarStyle {
	tint := func(a float32) style.Color { return style.RGBA(0, 0, 0, a) }
	if dark {
		tint = func(a float32) style.Color { return style.RGBA(255, 255, 255, a) }
	}
	return ui.ScrollbarStyle{
		TrackWidth: ScrollGutter, ThumbWidth: ScrollThumb, MinLength: 28,
		Thumb: tint(.2), Hover: tint(.34), Active: tint(.44),
	}
}

// Scroll is the app's vertical scroll view: a ui.ScrollView with its gutter,
// which a gesture down over what scrolls sideways in it moves (Vertical).
// Set the right padding with Gutter when the view pads itself.
//
//	nui.Scroll().Style(s.Grow(1)).Children(func() { … })
func Scroll() ui.Element {
	return Vertical(ui.ScrollView(), nil).Style(style.Padding(0, ScrollGutter, 0, 0))
}

// Gutter is a right (or, for a horizontal view, bottom) padding of a
// scroll view that keeps at least ScrollGutter clear for its bar.
func Gutter(pad float32) float32 { return max(pad, ScrollGutter) }
