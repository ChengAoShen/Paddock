//go:build !js

package pagetest

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A page is laid out right the first time it shows: the frame drawn as it
// opens is the frame drawn after it settled. Layouts that follow a width
// measured the frame before (card grids, the request-flow diagram) drew a
// guess first and jumped to the real layout a moment later: Subscriptions
// went from three columns to four, the diagram from narrow to wide.
// NOFLASH_SHOTS=<dir> saves a page's two frames when they differ.
func TestPagesDoNotRelayoutOnOpen(t *testing.T) {
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	pages := []string{"/quotas", "/routing", "/plan", "/deliverables", "/agents", "/library", "/devices", "/sessions", "/settings", "/library/browser"}
	for _, width := range []int{1340, 1000} {
		for _, rail := range []bool{true, false} {
			if testing.Short() && rail != (width < 1180) {
				continue // -short: each width as it opens (1340 expanded, 1000 on the rail)
			}
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: "/board", Sync: true})
			tt := ui.NewTester(a.View, float32(width), 900)
			tt.Frame()
			if rail == (width >= 1180) { // 1340 starts expanded, 1000 on the rail
				a.ToggleNav()
			}
			for i := 0; i < 3; i++ {
				tt.Frame()
			}
			for _, path := range pages {
				a.Go(path)
				tt.Frame()
				first := clone(tt.Image())
				for i := 0; i < 4; i++ {
					tt.Frame()
				}
				settled := tt.Image()
				if n := differing(first, settled); n > 0 {
					t.Errorf("%s at %d wide (rail %v): %d pixels move after the first frame", path, width, rail, n)
					if dir := os.Getenv("NOFLASH_SHOTS"); dir != "" {
						name := fmt.Sprintf("%s-%d-rail%v", path[1:], width, rail)
						nuitest.SavePNG(t, filepath.Join(dir, name+"-1.png"), first)
						nuitest.SavePNG(t, filepath.Join(dir, name+"-2.png"), settled)
					}
				}
			}
			a.Close()
			b.Close()
		}
	}
}

func clone(m *image.RGBA) *image.RGBA {
	c := image.NewRGBA(m.Bounds())
	copy(c.Pix, m.Pix)
	return c
}

// differing counts the pixels of the page's area (under the top bar) that
// differ by more than a little: a caret or a spinner is not a layout.
func differing(a, b *image.RGBA) int {
	if a.Bounds() != b.Bounds() {
		return a.Bounds().Dx() * a.Bounds().Dy()
	}
	n := 0
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	for y := h / 9; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*a.Stride + x*4
			d := 0
			for k := 0; k < 3; k++ {
				v := int(a.Pix[i+k]) - int(b.Pix[i+k])
				if v < 0 {
					v = -v
				}
				d += v
			}
			if d > 48 {
				n++
			}
		}
	}
	if n < 400 { // a caret, a dot
		return 0
	}
	return n
}
