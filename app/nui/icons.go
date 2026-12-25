package nui

import (
	"embed"
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/shellicons"
)

// Icons are Material Symbols Rounded (Apache-2.0) named by meaning
// ("board", "gearshape", "chevron.right"…) in icons_gen.go, in symbols/ in
// three variants: weight 400, weight 300 ("-light") and filled ("-fill").
// A new icon is its three SVGs from @material-symbols/svg-400 and svg-300
// (rounded; "-fill" is svg-400's <name>-fill.svg) added to symbols/, and
// its name added to iconNames.
//
//	nui.Icon("gearshape", 16)          // weight 400 (300 at 13 and under)
//	nui.IconFill("board", 16)          // filled: the selected state
//	nui.Icon("folder", 15).Style(s.TextColor(k.Text3))
//
// Size is the glyph's size as the pages give it: Material Symbols leave a
// margin inside their box, so the box is 1.22 times larger and the
// element takes the negative margin back, as ui.tsx's Icon does. The icon
// is in the text color it inherits.

//go:embed symbols/*.svg
var symbolFS embed.FS

var (
	iconMu    sync.Mutex
	iconCache = map[string]*ui.SVG{}
)

// Glyph returns the SVG of an icon name (or of a Material Symbol's own
// name), variant "" (400), "light" (300) or "fill"; nil when unknown.
func Glyph(name, variant string) *ui.SVG {
	n, ok := iconNames[name]
	if !ok {
		n = name
	}
	file := n
	if variant != "" {
		file += "-" + variant
	}
	iconMu.Lock()
	defer iconMu.Unlock()
	if s, ok := iconCache[file]; ok {
		return s
	}
	var s *ui.SVG
	if b, err := symbolFS.ReadFile("symbols/" + file + ".svg"); err == nil {
		s, _ = ui.ParseSVG(b)
	}
	iconCache[file] = s
	return s
}

// Icon draws an icon by its meaning at a glyph size (15 is the pages'
// default): weight 400, or 300 at 13 and under, next to small text. name
// may be a function or signal, which the icon follows.
func Icon[V ui.StringValue](name V, size float32) ui.Element {
	v := ""
	if size <= 13 {
		v = "light"
	}
	return iconOf(name, v, size)
}

// IconFill draws the filled variant: the selected sidebar item, a toggle
// that is on.
func IconFill[V ui.StringValue](name V, size float32) ui.Element {
	return iconOf(name, "fill", size)
}

// InspectMissingIcon reports fallbacks to the headless page sweep.
var InspectMissingIcon func(name, variant string)

func iconOf[V ui.StringValue](name V, variant string, size float32) ui.Element {
	px := float32(math.Round(float64(size) * 1.22))
	box := style.Of(style.Width(px), style.Height(px), style.Margin((size-px)/2))
	glyph := func(n string) *ui.SVG {
		s := Glyph(n, variant)
		if s == nil && InspectMissingIcon != nil {
			InspectMissingIcon(n, variant)
		}
		return s
	}
	if n, ok := any(name).(string); ok {
		s := glyph(n)
		if s == nil {
			return ui.Box().Style(style.Width(size), style.Height(size))
		}
		return ui.Icon(s).Style(box)
	}
	n := StringOf(name)
	return ui.Icon(func() *ui.SVG { return glyph(n()) }).Style(box)
}

// ── Vendor logos ────────────────────────────────────────────

// Logo draws a vendor's or agent program's official logo by its icon key
// (client.Agent.Icon, Program.Icon, ModelIcon: LobeHub's names, the files
// of shellicons/logos), in its own colors; a key without a file shows the
// name's first letter on a gray tile, as ui.tsx's Logo does.
func Logo(icon, name string, size float32) ui.Element {
	if s := shellicons.Logo(icon); s != nil {
		var e ui.Element
		if mono(icon) {
			// Single-color logos follow the text color (theme.css's
			// .logo.mono-icon).
			e = ui.Icon(s).Style(style.Width(size), style.Height(size), style.TextColor(Tok().Text))
		} else {
			e = ui.Image(s).Style(style.Width(size), style.Height(size))
		}
		if name != "" {
			e.Label(name)
		}
		return e
	}
	letter := strings.ToUpper(firstRune(name, icon))
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size*0.3), style.Background(Tok().Gray), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Text(letter).Style(style.FontSize(size*0.5), style.FontWeight(style.Bold), style.TextColor(style.RGB(255, 255, 255)))
	}).Label(name)
}

// markBG is a Mark's tile.
var markBG = style.LightDark(style.RGB(255, 255, 255), style.RGBA(255, 255, 255, .94))

// Mark is a logo on a small white tile (ui.tsx's Mark): agents in the
// project tree, the breadcrumb, node cards. size is the tile's.
func Mark(icon, name string, size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(float32(math.Round(float64(size)*0.3))), style.Background(markBG), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: style.RGBA(0, 0, 0, .06)}, style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(0, 0, 0, .06)}), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		inner := float32(math.Round(float64(size) * 0.62))
		if s := shellicons.Logo(icon); s != nil {
			if mono(icon) {
				ui.Icon(s).Style(style.Width(inner), style.Height(inner), style.TextColor(style.Hex("#1d1d1f")))
			} else {
				ui.Image(s).Style(style.Width(inner), style.Height(inner))
			}
		} else {
			ui.Text(strings.ToUpper(firstRune(name, icon))).Style(style.FontSize(inner*0.8), style.FontWeight(style.Bold), style.TextColor(style.Hex("#3a3a3c")))
		}
	}).Label(name)
}

var (
	monoMu sync.Mutex
	monos  = map[string]bool{}
)

// mono tells a logo drawn in currentColor (one color, the text's).
func mono(icon string) bool {
	monoMu.Lock()
	defer monoMu.Unlock()
	if v, ok := monos[icon]; ok {
		return v
	}
	v := shellicons.LogoMono(icon)
	monos[icon] = v
	return v
}

func firstRune(ss ...string) string {
	for _, s := range ss {
		s = strings.TrimSpace(s)
		for _, r := range s {
			return string(r)
		}
	}
	return "?"
}
