package shellicons

import (
	"embed"
	"strings"

	"github.com/egoist/mygo/ui"
)

//go:generate node ../frontend/scripts/gen-icons.mjs
//go:generate gofmt -w glyphs_gen.go

// The shell's icons are the pages' own: Material Symbols Rounded
// (Apache-2.0), weight 400, copied with the map that names them
// (glyphs_gen.go) by frontend/scripts/gen-icons.mjs from
// frontend/src/icons.ts.

//go:embed symbols/*.svg
var symbols embed.FS

// Glyph returns the icon for a symbol name (an SF Symbol's name, or one of
// the pages' icon names), or nil.
func Glyph(name string) *ui.SVG {
	n, ok := glyphs[name]
	if !ok {
		n, ok = glyphs[strings.SplitN(name, ".", 2)[0]]
	}
	if !ok {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if s, ok := cache["glyph:"+n]; ok {
		return s
	}
	var s *ui.SVG
	if b, err := symbols.ReadFile("symbols/" + n + ".svg"); err == nil {
		s, _ = ui.ParseSVG(b)
	}
	cache["glyph:"+n] = s
	return s
}
