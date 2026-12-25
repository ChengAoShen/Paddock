package kit_test

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// viewerRig is a viewer over n images of 800×600 in a window of w×h,
// counting what it asks the loader for.
type viewerRig struct {
	tt    *ui.Tester
	v     *kit.Viewer
	items []kit.ViewerItem
	loads map[string]int
}

func newViewerRig(t *testing.T, n int, phone bool, w, h float32) *viewerRig {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "darwin", Sample: true, ShellVersion: "test", Phone: phone})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/", Sync: true})
	t.Cleanup(a.Close)
	r := &viewerRig{v: kit.NewViewer(), loads: map[string]int{}}
	for i := range n {
		r.items = append(r.items, kit.ViewerItem{Ref: fmt.Sprintf("att:%d", i), Title: fmt.Sprintf("pic-%d.png", i)})
	}
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 800, 600)))
	load := func(ref string, thumb bool) func() (ui.ImageSource, bool) {
		if !thumb {
			r.loads[ref]++
		}
		return func() (ui.ImageSource, bool) { return bmp, false }
	}
	p := &nui.Page{App: a, Phone: phone}
	r.tt = ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Button("OPEN").OnClick(func() {
				r.v.Show(r.items[2].Ref)
			})
		})
		kit.ImageViewer(p, r.v, func() []kit.ViewerItem { return r.items }, kit.ViewerOpts{Load: load})
	}, w, h)
	frames(r.tt)
	return r
}

func (r *viewerRig) open(t *testing.T) {
	t.Helper()
	r.v.Show(r.items[2].Ref)
	frames(r.tt)
	if !r.tt.HasText("3 / 12") && len(r.items) == 12 {
		t.Fatalf("the viewer shows no \"3 / 12\": %q", r.tt.Texts())
	}
}

func (r *viewerRig) at() int { return kit.ViewerIndex(r.items, r.v.Ref()) }

// The top row is below the title bar, clear of the window's buttons.
func TestViewerBelowTitleBar(t *testing.T) {
	r := newViewerRig(t, 12, false, 1440, 900)
	r.tt.SetTitleBar(ui.TitleBar{Height: 52, Left: 78})
	r.open(t)
	c, ok := r.tt.AccessByRole(ui.RoleButton, "Close")
	if !ok || c.Bounds.Y < 52 {
		t.Fatalf("Close at %+v, in the title bar", c.Bounds)
	}
	if v, ok := r.tt.AccessNamed("Image viewer"); !ok || v.Bounds.Y+v.Bounds.H > 900 {
		t.Fatalf("the viewer %+v does not fit the window", v.Bounds)
	}
}

// ← and → and the side arrows page; the ends stop.
func TestViewerPagesWithKeysAndButtons(t *testing.T) {
	r := newViewerRig(t, 12, false, 1440, 900)
	r.open(t)
	if !r.tt.HasText("pic-2.png") {
		t.Fatal("no file name at the top")
	}
	r.tt.Key(0, ui.KeyRight)
	frames(r.tt)
	if r.at() != 3 || !r.tt.HasText("4 / 12") {
		t.Fatalf("→: at %d, texts %q", r.at(), r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyLeft)
	r.tt.Key(0, ui.KeyLeft)
	frames(r.tt)
	if r.at() != 1 {
		t.Fatalf("← twice: at %d, want 1", r.at())
	}
	r.tt.MoveTo(ui.Point{X: 720, Y: 450}) // the arrows show on hover
	frames(r.tt)
	if err := r.tt.Click("Next image"); err != nil {
		t.Fatal(err)
	}
	frames(r.tt)
	if r.at() != 2 {
		t.Fatalf("Next image: at %d, want 2", r.at())
	}
	if err := r.tt.Click("Previous image"); err != nil {
		t.Fatal(err)
	}
	frames(r.tt)
	if r.at() != 1 {
		t.Fatalf("Previous image: at %d, want 1", r.at())
	}
	r.tt.Key(0, ui.KeyLeft)
	r.tt.Key(0, ui.KeyLeft)
	frames(r.tt)
	if r.at() != 0 {
		t.Fatalf("past the start: at %d, want 0", r.at())
	}
	if err := r.tt.Click("Image 7 of 12"); err != nil {
		t.Fatal(err)
	}
	frames(r.tt)
	if r.at() != 6 {
		t.Fatalf("thumbnail 7: at %d, want 6", r.at())
	}
}

// Escape closes it.
func TestViewerEscCloses(t *testing.T) {
	r := newViewerRig(t, 12, false, 1440, 900)
	r.open(t)
	r.tt.Key(0, ui.KeyEscape)
	frames(r.tt)
	if r.v.IsOpen() || r.tt.HasText("3 / 12") {
		t.Fatal("Escape left the viewer open")
	}
}

// A click beside the image closes it; one on the image does not.
func TestViewerBackdropCloses(t *testing.T) {
	r := newViewerRig(t, 12, false, 1440, 900)
	r.open(t)
	r.tt.ClickAt(ui.Point{X: 720, Y: 450})
	frames(r.tt)
	if !r.v.IsOpen() {
		t.Fatal("a click on the image closed the viewer")
	}
	r.tt.ClickAt(ui.Point{X: 200, Y: 200})
	frames(r.tt)
	if r.v.IsOpen() {
		t.Fatal("a click beside the image left the viewer open")
	}
}

// 100% and a double click zoom; paging goes back to Fit.
func TestViewerZoomResetsOnChange(t *testing.T) {
	r := newViewerRig(t, 12, false, 1440, 900)
	r.open(t)
	if err := r.tt.Click("100%"); err != nil {
		t.Fatal(err)
	}
	frames(r.tt)
	if r.v.Scale() != 1 {
		t.Fatalf("100%%: scale %v", r.v.Scale())
	}
	r.tt.Key(0, ui.KeyRight)
	frames(r.tt)
	if r.v.Scale() != 0 {
		t.Fatalf("paging kept the zoom: scale %v", r.v.Scale())
	}
	r.tt.Wheel(ui.Point{X: 720, Y: 450}, 0, -200, true, 0)
	frames(r.tt)
	if r.v.Scale() == 0 {
		t.Fatal("the wheel did not zoom")
	}
	if err := r.tt.Click("Image 1 of 12"); err != nil {
		t.Fatal(err)
	}
	frames(r.tt)
	if r.v.Scale() != 0 {
		t.Fatalf("a thumbnail kept the zoom: scale %v", r.v.Scale())
	}
}

// Only the image shown and its neighbours are read, not the whole set.
func TestViewerLoadsLazily(t *testing.T) {
	r := newViewerRig(t, 50, false, 1440, 900)
	r.open(t)
	for ref := range r.loads {
		i := kit.ViewerIndex(r.items, ref)
		if i < 1 || i > 3 {
			t.Errorf("read %s (index %d) whole at opening index 2", ref, i)
		}
	}
}

// On the phone a swipe pages and a pull down closes.
func TestViewerPhoneSwipe(t *testing.T) {
	r := newViewerRig(t, 12, true, 390, 844)
	r.open(t)
	drag := func(x0, y0, x1, y1 float32) {
		r.tt.MoveTo(ui.Point{X: x0, Y: y0})
		r.tt.Frame()
		r.tt.Press(ui.Point{X: x0, Y: y0}, 0)
		r.tt.Frame()
		for s := float32(1); s <= 6; s++ {
			r.tt.MoveTo(ui.Point{X: x0 + (x1-x0)*s/6, Y: y0 + (y1-y0)*s/6})
			r.tt.Frame()
		}
		r.tt.Release(ui.Point{X: x1, Y: y1})
		frames(r.tt)
	}
	drag(300, 420, 80, 425)
	if r.at() != 3 {
		t.Fatalf("swipe left: at %d, want 3", r.at())
	}
	drag(80, 420, 300, 425)
	if r.at() != 2 {
		t.Fatalf("swipe right: at %d, want 2", r.at())
	}
	if !r.v.IsOpen() {
		t.Fatal("a swipe closed the viewer")
	}
	drag(195, 300, 200, 560)
	if r.v.IsOpen() {
		t.Fatal("a pull down left the viewer open")
	}
}
