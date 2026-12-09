package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// In a narrow window the navigation opens over the page. It is solid
// there: the panel's glass is see-through, and the page's title and
// controls showed through it. The same strip of the panel (its right
// padding, where no row draws) is the same over two unlike pages.
func TestNavOverPageIsSolid(t *testing.T) {
	strip := func(route string) []uint32 {
		b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
		t.Cleanup(func() { b.Close() })
		a := nui.New(b, nui.Options{Start: route, Sync: true})
		t.Cleanup(a.Close)
		tt := ui.NewTester(a.View, 900, 800)
		tt.Frame()
		a.ToggleNav() // a narrow window: the navigation over the page
		tt.Frame()
		tt.Frame()
		if !tt.HasText("Hide sidebar") && !tt.HasText("Team board") {
			t.Fatalf("the navigation did not open: %q", tt.Texts())
		}
		img := tt.Image()
		scale := float32(img.Bounds().Dx()) / 900
		x := int((nui.InsetPx + nui.NavW - 4) * scale)
		var out []uint32
		for y := int((nui.BarH + nui.InsetPx + 24) * scale); y < int((800-nui.InsetPx-24)*scale); y += 3 {
			c := img.RGBAAt(x, y)
			out = append(out, uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B))
		}
		return out
	}
	a, b := strip("/settings"), strip("/deliverables")
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("strips of %d and %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("the page shows through the navigation: at step %d %06x over Settings, %06x over Deliverables", i, a[i], b[i])
		}
	}
}
