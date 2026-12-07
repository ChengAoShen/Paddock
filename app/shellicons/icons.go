// Package shellicons holds the native shell's icons: vendor and agent
// logos from LobeHub's icon set (@lobehub/icons-static-svg 1.107.0, MIT),
// keyed by the "icon" field of the provider presets and the agent catalog,
// and line icons drawn where the system has no SF Symbols.
package shellicons

import (
	"embed"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed logos/*.svg
var logos embed.FS

var (
	mu    sync.Mutex
	cache = map[string]*ui.SVG{}
)

// Logo returns the official logo for an icon key, or nil.
func Logo(key string) *ui.SVG {
	if key == "" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if s, ok := cache[key]; ok {
		return s
	}
	var s *ui.SVG
	if b, err := logos.ReadFile("logos/" + key + ".svg"); err == nil {
		s, _ = ui.ParseSVG(b)
	}
	cache[key] = s
	return s
}

func line(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

// Line icons, by the SF Symbol they stand in for.
var Line = map[string]*ui.SVG{
	"square.grid.2x2":              line(`<rect x="3.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="3.5" y="13.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="13.5" width="7" height="7" rx="1.5"/>`),
	"bubble.left.and.bubble.right": line(`<path d="M4 5h11a1.5 1.5 0 0 1 1.5 1.5v6A1.5 1.5 0 0 1 15 14H9l-4 3v-3H4a1.5 1.5 0 0 1-1.5-1.5v-6A1.5 1.5 0 0 1 4 5z"/><path d="M19.5 9H20a1.5 1.5 0 0 1 1.5 1.5v6A1.5 1.5 0 0 1 20 18h-1v3l-4-3h-3"/>`),
	"photo.on.rectangle":           line(`<rect x="3" y="5" width="15" height="12" rx="2"/><circle cx="8" cy="9.5" r="1.5"/><path d="M18 14l-4-4-7 7"/><path d="M21 8v10a2 2 0 0 1-2 2H7"/>`),
	"terminal":                     line(`<rect x="2.5" y="4" width="19" height="16" rx="2.5"/><path d="M7 9.5l3 2.5-3 2.5M12.5 15H17"/>`),
	"gauge":                        line(`<path d="M4.5 17a8.5 8.5 0 1 1 15 0"/><path d="M12 13l3.5-4"/><circle cx="12" cy="13" r="1.2"/>`),
	"arrow.triangle.branch":        line(`<circle cx="6" cy="5.5" r="2"/><circle cx="6" cy="18.5" r="2"/><circle cx="18" cy="8.5" r="2"/><path d="M6 7.5v9M18 10.5c0 4-6 3-11 6"/>`),
	"cpu":                          line(`<rect x="6" y="6" width="12" height="12" rx="2"/><rect x="9.5" y="9.5" width="5" height="5" rx="1"/><path d="M9 3v3M15 3v3M9 18v3M15 18v3M3 9h3M3 15h3M18 9h3M18 15h3"/>`),
	"laptopcomputer.and.iphone":    line(`<rect x="3.5" y="5" width="13" height="9" rx="1.5"/><path d="M1.5 17.5h14"/><rect x="17.5" y="9" width="5" height="10" rx="1.2"/>`),
	"books.vertical":               line(`<rect x="3.5" y="4" width="4" height="16" rx="1"/><rect x="9" y="4" width="4" height="16" rx="1"/><path d="M15 5.2l3.6-1 3.4 14.6-3.6 1z"/>`),
	"gearshape":                    line(`<circle cx="12" cy="12" r="3"/><path d="M12 2.5v2.2M12 19.3v2.2M4.7 4.7l1.6 1.6M17.7 17.7l1.6 1.6M2.5 12h2.2M19.3 12h2.2M4.7 19.3l1.6-1.6M17.7 6.3l1.6-1.6"/>`),
	"magnifyingglass":              line(`<circle cx="10.5" cy="10.5" r="6.5"/><path d="M15.5 15.5l5 5"/>`),
	"plus":                         line(`<path d="M12 5v14M5 12h14"/>`),
	"sidebar.right":                line(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M15 4.5v15"/>`),
	"checkmark.shield":             line(`<path d="M12 3l7.5 3v5.5c0 4.5-3.2 8-7.5 9.5-4.3-1.5-7.5-5-7.5-9.5V6z"/><path d="M8.8 12l2.3 2.3 4.3-4.6"/>`),
	"circle.hexagongrid":           line(`<circle cx="12" cy="12" r="2.2"/><circle cx="5" cy="7" r="2"/><circle cx="19" cy="7" r="2"/><circle cx="12" cy="20" r="2"/><path d="M6.8 8l3.4 2.6M17.2 8l-3.4 2.6M12 14.2V18"/>`),
	"chart.bar.xaxis":              line(`<path d="M3.5 20.5h17"/><rect x="5" y="11" width="3" height="7" rx=".8"/><rect x="10.5" y="6" width="3" height="12" rx=".8"/><rect x="16" y="13" width="3" height="5" rx=".8"/>`),
	"rectangle.split.3x1":          line(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M9 4.5v15M15 4.5v15"/>`),
	"xmark":                        line(`<path d="M6 6l12 12M18 6L6 18"/>`),
	"arrow.uturn.backward":         line(`<path d="M9 14L4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11"/>`),
	"arrow.down.circle":            line(`<circle cx="12" cy="12" r="9"/><path d="M12 7.5v8M8.5 12.5L12 16l3.5-3.5"/>`),
	"bolt":                         line(`<path d="M13 2.5L5 13.5h6l-1 8 8-11h-6z"/>`),
	"person.crop.circle":           line(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="10" r="3"/><path d="M6.5 18.2c1.2-2 3.2-3 5.5-3s4.3 1 5.5 3"/>`),
	"list.bullet":                  line(`<path d="M9 6h11M9 12h11M9 18h11"/><circle cx="4.5" cy="6" r="1"/><circle cx="4.5" cy="12" r="1"/><circle cx="4.5" cy="18" r="1"/>`),
}

// Glyph returns the line icon for a symbol name.
func Glyph(name string) *ui.SVG {
	if s, ok := Line[name]; ok {
		return s
	}
	return Line[strings.SplitN(name, ".", 2)[0]]
}
