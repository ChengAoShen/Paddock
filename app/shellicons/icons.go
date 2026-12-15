// Package shellicons holds the native shell's icons: vendor and agent
// logos from LobeHub's icon set (@lobehub/icons-static-svg 1.107.0, MIT),
// keyed by the "icon" field of the provider presets and the agent catalog
// (factory.svg, kilo.svg and omp.svg are from Orca's agent icons, MIT),
// and the pages' Phosphor icons where the system has no SF Symbols
// (glyph.go).
package shellicons

import (
	"bytes"
	"embed"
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

// LogoMono tells whether a logo is drawn in one color, the text's
// (currentColor), as single-color marks are: draw it as an icon so that
// it follows the text color.
func LogoMono(key string) bool {
	if key == "" {
		return false
	}
	b, err := logos.ReadFile("logos/" + key + ".svg")
	return err == nil && bytes.Contains(b, []byte("currentColor"))
}
