package nui

import (
	"embed"
	"math"
	"strings"
	"sync"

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
//	nui.Icon(c, "gearshape", 16)          // weight 400 (300 at 13 and under)
//	nui.IconFill(c, "board", 16)          // filled: the selected state
//	nui.Icon(c, "folder", 15).TextColor(k.Text3)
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
// default): weight 400, or 300 at 13 and under, next to small text.
func Icon(c *ui.Context, name string, size float32) ui.Element {
	v := ""
	if size <= 13 {
		v = "light"
	}
	return iconOf(c, name, v, size)
}

// IconFill draws the filled variant: the selected sidebar item, a toggle
// that is on.
func IconFill(c *ui.Context, name string, size float32) ui.Element {
	return iconOf(c, name, "fill", size)
}

// inspectMissingIcon reports fallbacks to the headless page sweep.
var inspectMissingIcon func(name, variant string)

func iconOf(c *ui.Context, name, variant string, size float32) ui.Element {
	px := float32(math.Round(float64(size) * 1.22))
	s := Glyph(name, variant)
	if s == nil {
		if inspectMissingIcon != nil {
			inspectMissingIcon(name, variant)
		}
		return ui.Box(c).Size(size, size)
	}
	m := (size - px) / 2
	return ui.Icon(c, s).Size(px, px).Margin(m)
}

// ── Vendor logos ────────────────────────────────────────────

// Logo draws a vendor's or agent program's official logo by its icon key
// (client.Agent.Icon, Program.Icon, ModelIcon: LobeHub's names, the files
// of shellicons/logos), in its own colors; a key without a file shows the
// name's first letter on a gray tile, as ui.tsx's Logo does.
func Logo(c *ui.Context, icon, name string, size float32) ui.Element {
	if s := shellicons.Logo(icon); s != nil {
		var e ui.Element
		if mono(icon) {
			// Single-color logos follow the text color (theme.css's
			// .logo.mono-icon).
			e = ui.Icon(c, s).Size(size, size).TextColor(Tok(c).Text)
		} else {
			e = ui.Image(c, s).Size(size, size)
		}
		if name != "" {
			e.Label(name)
		}
		return e
	}
	letter := strings.ToUpper(firstRune(name, icon))
	return ui.Box(c).Size(size, size).Radius(size * 0.3).Background(Tok(c).Gray).Center().Children(func() {
		ui.Text(c, letter).FontSize(size * 0.5).Bold().TextColor(ui.RGB(255, 255, 255))
	}).Label(name)
}

// Mark is a logo on a small white tile (ui.tsx's Mark): agents in the
// project tree, the breadcrumb, node cards. size is the tile's.
func Mark(c *ui.Context, icon, name string, size float32) ui.Element {
	k := Tok(c)
	bg := ui.RGB(255, 255, 255)
	if k.Dark {
		bg = ui.RGBA(255, 255, 255, .94)
	}
	return ui.Box(c).Size(size, size).Shrink(0).Radius(float32(math.Round(float64(size)*0.3))).Background(bg).
		Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, .06)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .06)).Center().Children(func() {
		inner := float32(math.Round(float64(size) * 0.62))
		if s := shellicons.Logo(icon); s != nil {
			if mono(icon) {
				ui.Icon(c, s).Size(inner, inner).TextColor(ui.Hex("#1d1d1f"))
			} else {
				ui.Image(c, s).Size(inner, inner)
			}
		} else {
			ui.Text(c, strings.ToUpper(firstRune(name, icon))).FontSize(inner * 0.8).Bold().TextColor(ui.Hex("#3a3a3c"))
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
