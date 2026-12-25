package kit

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	stdimage "image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The image viewer (SPEC §11.1): one for the whole app. A conversation,
// the deliverables page and the Overview's deliverables widget open it
// over their set of images. It pages with the side arrows (shown on hover
// on the desktop), ← and →, a swipe on the phone and the thumbnail strip;
// it zooms with Fit and 100%, the wheel or a pinch, and a double click;
// a drag pans. Escape, a click on the backdrop or, on the phone, a pull
// down closes it. Open in Deliverables, Copy and Show in Finder are in
// its ⋯.

// ViewerItem is one image of a viewer's set.
type ViewerItem struct {
	Ref   string // where its bytes come from: "att:…", "dlv:…", "data:…"
	Title string // the file's name, shown at the top
	Path  string // the file on this machine, for Show in Finder ("" none)
}

// ViewerLoad reads an image of a set: whole, or as a thumbnail. It is
// called once in the component that shows the image (nui.Load), and returns
// what the image is, followed: nil and loading while it is read, nil and
// not loading when it cannot be. The viewer asks for the image shown, its
// neighbours and the thumbnails in view, never for the whole set.
type ViewerLoad func(ref string, thumb bool) func() (img ui.ImageSource, loading bool)

// Viewer is a viewer's state, kept by the page that opens it. It follows
// the image shown by its ref, so the set may grow under it (an agent
// still showing images) without the picture changing.
type Viewer struct {
	open  *ui.Signal[bool]
	ref   *ui.Signal[string]
	scale *ui.Signal[float32] // 0: Fit, following the window
	pan   *ui.Signal[ui.Point]
}

// NewViewer makes a closed viewer.
func NewViewer() *Viewer {
	return &Viewer{open: ui.NewSignal(false), ref: ui.NewSignal(""), scale: ui.NewSignal[float32](0), pan: ui.NewSignal(ui.Point{})}
}

// Show opens the viewer at ref.
func (v *Viewer) Show(ref string) {
	v.turn(ref)
	v.open.Set(true)
}

// Close closes the viewer.
func (v *Viewer) Close() { v.open.Set(false) }

// IsOpen and Ref say, followed, whether it shows and which image.
func (v *Viewer) IsOpen() bool { return v.open.Get() }
func (v *Viewer) Ref() string  { return v.ref.Get() }

// Scale is the zoom: 0 at Fit.
func (v *Viewer) Scale() float32 { return v.scale.Get() }

// Pan is how far the zoomed image is moved from the middle.
func (v *Viewer) Pan() (x, y float32) { p := v.pan.Get(); return p.X, p.Y }

// turn shows another image, at Fit.
func (v *Viewer) turn(ref string) {
	v.ref.Set(ref)
	v.zoom(0)
}

func (v *Viewer) zoom(scale float32) {
	v.scale.Set(scale)
	v.pan.Set(ui.Point{})
}

// ViewerIndex is where ref is in items; -1 when it is not there.
func ViewerIndex(items []ViewerItem, ref string) int {
	for i, it := range items {
		if it.Ref == ref {
			return i
		}
	}
	return -1
}

// ViewerOpts are what a page adds to its viewer.
type ViewerOpts struct {
	// Load reads the set's images (required).
	Load ViewerLoad
	// InDeliverables: opened on the deliverables page, which has no
	// "Open in Deliverables".
	InDeliverables bool
}

// swipe distances on the phone: to page, and to close.
const (
	swipePage  = 70
	swipeClose = 110
)

var (
	viewerBG   = style.RGB(14, 14, 16)
	viewerInk  = style.RGBA(255, 255, 255, .92)
	viewerSoft = func(a float32) style.Color { return style.RGBA(255, 255, 255, a) }
)

// viewer is one showing of a Viewer.
type viewer struct {
	*Viewer
	p     *nui.Page
	o     ViewerOpts
	items func() []ViewerItem
	done  func()
	// swipe is a phone's swipe at Fit, so far.
	swipe *ui.Signal[ui.Point]
}

// at is where the image shown is in the set; the first when it is gone.
func (v *viewer) at() int { return max(ViewerIndex(v.items(), v.ref.Get()), 0) }

func (v *viewer) item() ViewerItem {
	if l := v.items(); len(l) > 0 {
		return l[v.at()]
	}
	return ViewerItem{}
}

func (v *viewer) can(d int) bool { n := v.at() + d; return n >= 0 && n < len(v.items()) }

func (v *viewer) move(d int) {
	if v.can(d) {
		v.turn(v.items()[v.at()+d].Ref)
	}
}

// ImageViewer shows the viewer while it is open, over items (followed), at
// its ref. Make it once in the page.
func ImageViewer(p *nui.Page, v *Viewer, items func() []ViewerItem, o ViewerOpts) {
	size, safe, bar := ui.Current().Size(), ui.Current().SafeArea(), ui.Current().TitleBar()
	nui.GuardDialog(v.open, func(backdrop, panel ui.Element, done func()) {
		x := &viewer{Viewer: v, p: p, o: o, items: items, done: done, swipe: ui.NewSignal(ui.Point{})}
		ui.Watch(func() bool { return len(items()) == 0 }, func(none, _ bool) {
			if none {
				done()
			}
		})
		backdrop.Style(style.Background(viewerBG), style.Opacity(func() float32 { return max(.3, 1-max(x.swipe.Get().Y, 0)/400) }))
		inset := func() ui.Insets {
			if p.Phone {
				return safe.Get()
			}
			// Below the title bar, which the system's buttons are on and
			// which drags the window.
			return ui.Insets{Top: bar.Get().Height}
		}
		w := func() float32 { in := inset(); return size.Get().Width - in.Left - in.Right }
		h := func() float32 { in := inset(); return size.Get().Height - in.Top - in.Bottom }
		backdrop.Style(style.Padding(func() style.Edges { in := inset(); return style.Pad(in.Top, in.Right, in.Bottom, in.Left) }))
		panel.Style(style.Width(w), style.Height(h), style.MaxWidth(w), style.MaxHeight(h), style.Background(viewerBG), style.TextColor(viewerInk)).Label(nui.T("Image viewer"))
		ui.Shortcut(0, ui.KeyLeft, func() { x.move(-1) })
		ui.Shortcut(0, ui.KeyRight, func() { x.move(1) })
		x.head()
		x.stage()
		ui.Show(func() bool { return len(items()) > 1 }, x.strip)
		// The neighbours are read ahead, so paging does not wait.
		for _, d := range []int{-1, 1} {
			ui.DynamicOn(func() string {
				if x.can(d) {
					return items()[x.at()+d].Ref
				}
				return ""
			}, func(ref string) {
				if ref != "" {
					o.Load(ref, false)
				}
			})
		}
	})
}

// head is the top line: "3 / 12", the file's name, Fit and 100%, the ⋯ and
// Close.
func (v *viewer) head() {
	h := float32(44)
	if v.p.Phone {
		h = 48
	}
	title := func() string {
		if t := v.item().Title; t != "" {
			return t
		}
		return nui.T("Image")
	}
	ui.Row().Style(style.Height(h), style.Padding(0, 10, 0, 16), style.Gap(10), style.Align(style.Center), style.NoShrink(true), style.FontSize(nui.FSSm)).Children(func() {
		ui.Text(func() string { return fmt.Sprintf("%d / %d", v.at()+1, len(v.items())) }).Style(style.FontWeight(600), style.TextColor(viewerSoft(.7)), style.NoShrink(true))
		ui.Text(title).Style(style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(title)
		ui.Spacer()
		if !v.p.Phone {
			zoom := func(label string, scale float32) {
				on := func() bool { return v.scale.Get() == scale }
				ui.ButtonBase().Style(style.Height(28), style.Padding(0, 10), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Hover(style.Background(viewerSoft(.12))), style.When(on, style.Background(viewerSoft(.22)), style.Hover(style.Background(viewerSoft(.22))))).
					Label(label).AccessSelected(on).Children(func() { ui.Text(label) }).OnClick(func() { v.zoom(scale) })
			}
			zoom(nui.T("Fit image"), 0)
			zoom("100%", 1)
		}
		v.more()
		viewerIconBtn("close", nui.T("Close"), 36).OnClick(v.done)
	})
}

func viewerIconBtn(icon, label string, size float32) ui.Element {
	return ui.ButtonBase().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.TextColor(viewerInk), style.Hover(style.Background(viewerSoft(.14)))).
		Label(label).Tooltip(label).Children(func() { nui.Icon(icon, 18) })
}

// more is the ⋯: Open in Deliverables, Copy, Show in Finder.
func (v *viewer) more() {
	nui.MenuButton(viewerIconBtn("more_horiz", nui.T("More"), 36), func(m *nui.Menu) {
		it := v.item()
		m.MaxWidth(260)
		if id, dlv := strings.CutPrefix(it.Ref, "dlv:"); dlv && !v.o.InDeliverables {
			m.Item(nui.T("Open in Deliverables")).ID("open").Icon("photo_library").OnClick(func() {
				v.done()
				v.p.Go("/deliverables/" + id)
			})
		}
		m.Item(nui.T("Copy")).ID("copy").Icon("content_copy").OnClick(func() { copyImage(v.p, it.Ref) })
		if r := revealer(v.p); r != nil && it.Path != "" && !v.p.Phone {
			label := nui.T("Show in folder")
			if v.p.App.Platform().OS == "darwin" {
				label = nui.T("Show in Finder")
			}
			m.Item(label).ID("reveal").Icon("folder").OnClick(func() { r.Reveal(it.Path) })
		}
	})
}

func revealer(p *nui.Page) nui.Revealer {
	r, _ := p.App.Backend().(nui.Revealer)
	return r
}

// copyImage puts the image itself on the clipboard, as a PNG; never its
// ref.
func copyImage(p *nui.Page, ref string) {
	clip := ui.Current().Clipboard()
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		b, err := imageBytes(ctx, s, ref)
		if err == nil {
			b, err = asPNG(b)
		}
		if err != nil {
			p.App.Update(func() { p.App.Toast(nui.T("Could not copy the image")) })
			return nil
		}
		p.App.Update(func() {
			clip.SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, b))))
			p.App.Toast(nui.T("Copied"))
		})
		return nil
	}, nil)
}

func imageBytes(ctx context.Context, s client.Source, ref string) ([]byte, error) {
	if strings.HasPrefix(ref, "data:") {
		_, data, ok := strings.Cut(ref, ",")
		if !ok {
			return nil, fmt.Errorf("bad data URL")
		}
		return base64.StdEncoding.DecodeString(data)
	}
	_, b, err := s.File(ctx, ref)
	return b, err
}

// asPNG is b as a PNG: as it is when it is one.
func asPNG(b []byte) ([]byte, error) {
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return b, nil
	}
	img, _, err := stdimage.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// stage is the image: zoomed and panned, the side arrows over it.
func (v *viewer) stage() {
	var view ui.Element
	ui.Box().Ref(&view).Group().Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Label(nui.T("Image preview")).Children(func() {
		ui.DynamicOn(func() string { return v.item().Ref }, func(ref string) {
			if ref != "" {
				v.picture(view, ref)
			}
		})
		if v.p.Phone {
			return
		}
		// They show as the pointer is over the image.
		arrow := func(icon, label string, d int, side style.Attr) {
			ui.Show(func() bool { return v.can(d) }, func() {
				ui.ButtonBase().Style(style.Width(48), style.Height(48), style.Radius(24), style.Align(style.Center), style.Justify(style.Center), style.Position(style.Absolute), style.Top(style.Percent(50)), style.Margin(-24, 0, 0, 0), side,
					style.Background(style.RGBA(0, 0, 0, .45)), style.TextColor(viewerSoft(.95)), style.Opacity(0), style.GroupHover(style.Opacity(.95)), style.Hover(style.Background(style.RGBA(0, 0, 0, .65)), style.Opacity(1))).
					Label(label).Tooltip(label).Children(func() { nui.Icon(icon, 26) }).OnClick(func() { v.move(d) })
			})
		}
		arrow("chevron_left", nui.T("Previous image"), -1, style.Left(16))
		arrow("chevron_right", nui.T("Next image"), 1, style.Right(16))
	})
}

// picture is image ref in view, with what the pointer and a finger do.
func (v *viewer) picture(view ui.Element, ref string) {
	load := v.o.Load(ref, false)
	img := func() ui.ImageSource { im, _ := load(); return im }
	size := view.Size()
	// box is how the image shows: the size it has in the view, the scale
	// that fits it, and how far it pans.
	type box struct{ w, h, fit, xLimit, yLimit float32 }
	shown := func() box {
		var b box
		im, r := img(), size.Get()
		if im == nil {
			return b
		}
		w, h := ui.ImageSize(im)
		b.fit = 1
		if w > 0 && h > 0 && r.Width > 0 && r.Height > 0 {
			b.fit = min(r.Width/w, r.Height/h, 1)
		}
		scale := v.scale.Get()
		if scale == 0 {
			scale = b.fit
		}
		b.w, b.h = w*scale, h*scale
		b.xLimit, b.yLimit = max(0, (b.w-r.Width)/2), max(0, (b.h-r.Height)/2)
		return b
	}
	pans := func() bool { b := shown(); return b.xLimit > .5 || b.yLimit > .5 } // not a rounding remainder at Fit
	pan := func(x, y float32) {
		b := shown()
		v.pan.Set(ui.Point{X: max(-b.xLimit, min(b.xLimit, x)), Y: max(-b.yLimit, min(b.yLimit, y))})
	}
	// zoomAt keeps what is under (x, y) of the view there.
	zoomAt := func(x, y, factor float32) {
		if img() == nil {
			return
		}
		b, old := shown(), v.scale.Peek()
		if old == 0 {
			old = b.fit
		}
		to := max(b.fit, min(8, old*factor))
		at := v.pan.Peek()
		r := size.Get()
		x, y = x-r.Width/2, y-r.Height/2
		if v.scale.Set(to); to == b.fit {
			v.scale.Set(0)
		}
		pan(x-(x-at.X)*to/old, y-(y-at.Y)*to/old)
	}
	ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Show(func() bool { return img() != nil }, func() {
			part := func(fn func(b box, r ui.Size) float32) func() float32 {
				return func() float32 { return fn(shown(), size.Get()) }
			}
			ui.Image(img).Fit(ui.Contain).Style(style.Position(style.Absolute),
				style.Width(part(func(b box, _ ui.Size) float32 { return b.w })), style.Height(part(func(b box, _ ui.Size) float32 { return b.h })),
				style.Left(part(func(b box, r ui.Size) float32 { return (r.Width - b.w) / 2 })), style.Top(part(func(b box, r ui.Size) float32 { return (r.Height - b.h) / 2 })),
				style.X(func() float32 {
					if sw := v.swipe.Get(); abs(sw.X) > abs(sw.Y) {
						return v.pan.Get().X + sw.X
					}
					return v.pan.Get().X
				}), style.Y(func() float32 {
					if sw := v.swipe.Get(); abs(sw.X) <= abs(sw.Y) && sw.Y > 0 {
						return v.pan.Get().Y + sw.Y
					}
					return v.pan.Get().Y
				})).IgnoreInput(true)
		}, func() {
			ui.Show(func() bool { _, loading := load(); return loading }, func() {
				ui.Spinner().Style(style.Width(20), style.Height(20))
			}, func() {
				ui.Column().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					nui.Icon("image", 28).Style(style.TextColor(viewerSoft(.5)))
					ui.Text(nui.T("Could not load the image")).Style(style.FontSize(nui.FSSm), style.TextColor(viewerSoft(.6)))
				})
			})
		})
	}).Style(style.Cursor(func() style.CursorShape {
		if pans() {
			return style.CursorGrab
		}
		return style.CursorDefault
	}), style.Pressed(style.Cursor(style.CursorGrabbing))).
		OnScroll(func(ev ui.ScrollEvent) bool {
			zoomAt(ev.X, ev.Y, float32(math.Exp(-float64(ev.DY)*.004)))
			return true
		}).
		OnPinch(func(ev ui.Pinch) { zoomAt(ev.X, ev.Y, ev.Scale) }).
		OnPointer(v.drags(img, func() (float32, float32) { b := shown(); return b.w, b.h }, size, pans, pan))
}

// drags is what a press on the image does: a drag pans it, or on a phone
// swipes at Fit; a double click zooms; a click beside it closes.
func (v *viewer) drags(img func() ui.ImageSource, box func() (w, h float32), size ui.Reader[ui.Size], pans func() bool, pan func(x, y float32)) func(ui.PointerEvent) {
	const slop = 3 // a press that moved less is a click
	var from, start ui.Point
	var moved, doubled bool
	return func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			from, start, moved, doubled = ev.Window, v.pan.Peek(), false, false
			if ev.Clicks == 2 && img() != nil {
				doubled = true
				if v.scale.Peek() == 0 {
					v.zoom(1)
				} else {
					v.zoom(0)
				}
			}
		case ui.PointerMove:
			dx, dy := ev.Window.X-from.X, ev.Window.Y-from.Y
			moved = moved || abs(dx) > slop || abs(dy) > slop
			switch {
			case !moved || doubled:
			case pans():
				pan(start.X+dx, start.Y+dy)
			case v.p.Phone:
				v.swipe.Set(ui.Point{X: dx, Y: dy})
			}
		case ui.PointerCancel:
			v.swipe.Set(ui.Point{})
		case ui.PointerRelease:
			sw := v.swipe.Peek()
			v.swipe.Set(ui.Point{})
			w, h := box()
			r, at := size.Get(), v.pan.Peek()
			switch {
			case abs(sw.X) > swipePage && abs(sw.X) > abs(sw.Y):
				if sw.X < 0 {
					v.move(1)
				} else {
					v.move(-1)
				}
			case sw.Y > swipeClose && sw.Y > abs(sw.X):
				v.done()
			case moved || doubled:
			case img() == nil || abs(ev.X-r.Width/2-at.X) > w/2 || abs(ev.Y-r.Height/2-at.Y) > h/2:
				v.done() // a click beside the image is on the backdrop
			}
		}
	}
}

// strip is the row of thumbnails: a click goes to that image, the one
// shown is ringed. Only thumbnails in view are read.
func (v *viewer) strip() {
	size := float32(56)
	if v.p.Phone {
		size = 48
	}
	square := style.Of(style.Width(size), style.Height(size))
	type thumb struct {
		ViewerItem
		n, of int
	}
	thumbs := func() []thumb {
		l := v.items()
		out := make([]thumb, len(l))
		for i, it := range l {
			out[i] = thumb{it, i + 1, len(l)}
		}
		return out
	}
	nui.ScrollX(nil).Style(style.NoShrink(true), style.Height(size+20)).Label(nui.T("Thumbnails")).Children(func() {
		ui.Row().Style(style.Gap(6), style.Padding(10, 16), style.MinWidth(style.Percent(100)), style.Justify(style.Center)).Children(func() {
			ui.For(thumbs, func(t thumb) string { return t.Ref }, func(t thumb) {
				on := func() bool { return v.item().Ref == t.Ref }
				b := ui.ButtonBase().Style(square, style.NoShrink(true), style.Radius(8), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(viewerSoft(.18)), style.Opacity(.7), style.Hover(style.Opacity(1)),
					style.When(on, style.BorderWidth(2), style.BorderColor(viewerSoft(.95)), style.Opacity(1))).
					Label(nui.T("Image {0} of {1}", t.n, t.of)).AccessSelected(on).OnClick(func() { v.turn(t.Ref) })
				seen := b.InView(ui.InViewOptions{})
				once := false // seen, it stays read
				b.Children(func() {
					ui.Show(func() bool { once = seen.Get() || on() || once; return once }, func() {
						load := v.o.Load(t.Ref, true)
						ui.Show(func() bool { im, _ := load(); return im != nil }, func() {
							ui.Image(func() ui.ImageSource { im, _ := load(); return im }).Fit(ui.Cover).Style(square)
						}, func() { ui.Box().Style(square, style.Background(viewerSoft(.08))) })
					}, func() { ui.Box().Style(square, style.Background(viewerSoft(.08))) })
				})
				c := ui.Current()
				ui.Watch(on, func(on, _ bool) {
					if on {
						c.After(0, func() { b.ScrollIntoView(ui.ScrollIntoViewOptions{}) })
					}
				})
			})
		})
	})
}

func abs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

// DeliverableFile is a deliverable's file when it is on this machine
// (the desktop app on the machine that made it, the file there and not
// gone), for Show in Finder; "" otherwise.
func DeliverableFile(p *nui.Page, w *client.Workspace, d client.Deliverable) string {
	if !nui.FilesHere(p.App, w, d.Device) || d.Missing ||
		d.Path == "" || d.Kind == "url" || strings.Contains(d.Path, "://") {
		return ""
	}
	fp := d.Path
	if !filepath.IsAbs(fp) && !strings.HasPrefix(fp, "~/") {
		fp = ""
		for _, a := range w.Agents {
			if a.ID == d.SessionID && a.Dir != "" {
				fp = filepath.Join(a.Dir, d.Path)
			}
		}
	}
	return expandHome(fp)
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}
