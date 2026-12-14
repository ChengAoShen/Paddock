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

// ViewerLoad returns an image of a set: whole, or as a thumbnail. While
// it is read it returns nil and loading; nil and not loading when it
// cannot be read. The viewer asks for the image shown, its neighbours and
// the thumbnails in view, never for the whole set.
type ViewerLoad func(ref string, thumb bool) (img ui.ImageSource, loading bool)

// Viewer is a viewer's state, kept by the page that opens it. It follows
// the image shown by its ref, so the set may grow under it (an agent
// still showing images) without the picture changing.
type Viewer struct {
	Open bool
	Ref  string

	scale, x, y float32 // zero scale: Fit, following the window
	shown       string  // the ref the zoom belongs to
	moved       bool    // the press now pans or swipes: its release is no click
	swipeX      float32 // a phone's swipe at Fit, so far
	swipeY      float32
	swiping     bool
}

// Show opens the viewer at ref.
func (v *Viewer) Show(ref string) {
	*v = Viewer{Open: true, Ref: ref}
}

// Close closes the viewer.
func (v *Viewer) Close() { *v = Viewer{} }

// Scale is the zoom: 0 at Fit.
func (v *Viewer) Scale() float32 { return v.scale }

// Pan is how far the zoomed image is moved from the middle.
func (v *Viewer) Pan() (x, y float32) { return v.x, v.y }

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

// ImageViewer shows the viewer while v.Open, over items, at v.Ref.
func ImageViewer(c *ui.Context, p *nui.Page, v *Viewer, items []ViewerItem, o ViewerOpts) {
	if !v.Open {
		return
	}
	i := ViewerIndex(items, v.Ref)
	if i < 0 {
		if len(items) == 0 {
			v.Close()
			return
		}
		i = 0
		v.Ref = items[0].Ref
	}
	if v.shown != v.Ref {
		v.scale, v.x, v.y, v.shown = 0, 0, 0, v.Ref
	}
	k := nui.Tok(c)
	phone := p.Phone
	move := func(d int) {
		if n := i + d; n >= 0 && n < len(items) {
			v.Ref = items[n].Ref
			v.scale, v.x, v.y, v.shown = 0, 0, 0, v.Ref
		}
	}
	// The neighbours are read ahead, so paging does not wait.
	for _, n := range []int{i - 1, i + 1} {
		if n >= 0 && n < len(items) {
			o.Load(items[n].Ref, false)
		}
	}
	nui.GuardDialog(c, &v.Open, nil, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(ui.RGBA(14, 14, 16, 1)).Padding(0)
		ww, wh := c.Size()
		if phone {
			t, r, b, l := c.SafeArea()
			backdrop.Padding(t, r, b, l)
			panel.Size(ww-l-r, wh-t-b).MaxWidth(ww - l - r).MaxHeight(wh - t - b)
		} else {
			panel.Size(ww, wh).MaxWidth(ww).MaxHeight(wh)
		}
		panel.Background(ui.RGBA(14, 14, 16, 1)).Label(nui.T("Image viewer")).TextColor(ui.RGBA(255, 255, 255, .92))
		if v.swiping && v.swipeY > 0 {
			backdrop.Opacity(max(.3, 1-v.swipeY/400))
		}
		if c.Shortcut(0, ui.KeyLeft) {
			move(-1)
		}
		if c.Shortcut(0, ui.KeyRight) {
			move(1)
		}
		it := items[i]
		viewerHead(c, p, v, it, i, len(items), o, closed)
		viewerStage(c, p, v, items, i, o, move, closed)
		if len(items) > 1 {
			viewerStrip(c, v, items, i, o, phone)
		}
		_ = k
	})
	if !v.Open {
		v.Close()
	}
}

// viewerHead is the top line: "3 / 12", the file's name, Fit and 100%,
// the ⋯ and Close.
func viewerHead(c *ui.Context, p *nui.Page, v *Viewer, it ViewerItem, i, n int, o ViewerOpts, closed *bool) {
	h := float32(44)
	if p.Phone {
		h = 48
	}
	ui.Row(c).Height(h).Padding(0, 10, 0, 16).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, fmt.Sprintf("%d / %d", i+1, n)).FontSize(nui.FSSm).FontWeight(600).
			TextColor(ui.RGBA(255, 255, 255, .7)).Shrink(0)
		title := it.Title
		if title == "" {
			title = nui.T("Image")
		}
		ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).SingleLine().Shrink(1).MinWidth(0).Tooltip(title)
		ui.Spacer(c)
		if !p.Phone {
			if viewerTextBtn(c, nui.T("Fit image"), v.scale == 0).Clicked() {
				v.scale, v.x, v.y = 0, 0, 0
			}
			if viewerTextBtn(c, "100%", v.scale == 1).Clicked() {
				v.scale, v.x, v.y = 1, 0, 0
			}
		}
		viewerMore(c, p, v, it, o, closed)
		b := viewerIconBtn(c, "close", nui.T("Close"), 36)
		if b.Clicked() {
			*closed = true
		}
	})
}

func viewerTextBtn(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(8).Center().Label(label).Selected(on).Shrink(0)
	switch {
	case on:
		b.Background(ui.RGBA(255, 255, 255, .22))
	case b.Hovered():
		b.Background(ui.RGBA(255, 255, 255, .12))
	}
	b.Children(func() { ui.Text(c, label).FontSize(nui.FSSm).TextColor(ui.RGBA(255, 255, 255, .92)) })
	return b
}

func viewerIconBtn(c *ui.Context, icon, label string, size float32) ui.Element {
	b := ui.ButtonBase(c).Size(size, size).Radius(size / 2).Center().Shrink(0).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, .14))
	}
	b.Children(func() { nui.Icon(c, icon, 18).TextColor(ui.RGBA(255, 255, 255, .92)) })
	return b
}

// viewerMore is the ⋯: Open in Deliverables, Copy, Show in Finder.
func viewerMore(c *ui.Context, p *nui.Page, v *Viewer, it ViewerItem, o ViewerOpts, closed *bool) {
	id, dlv := strings.CutPrefix(it.Ref, "dlv:")
	openDlv := dlv && !o.InDeliverables
	reveal := it.Path != "" && !p.Phone && revealer(p) != nil
	more := viewerIconBtn(c, "more_horiz", nui.T("More"), 36)
	more.PopoverMenuButton(func(m *ui.Menu) {
		m.MaxWidth(260)
		if openDlv && nui.MenuLine(m.Item(nui.T("Open in Deliverables")).ID("open"), "photo_library", nui.T("Open in Deliverables"), "").Chosen() {
			*closed = true
			p.Go("/deliverables/" + id)
		}
		if nui.MenuLine(m.Item(nui.T("Copy")).ID("copy"), "content_copy", nui.T("Copy"), "").Chosen() {
			copyImage(c, p, it.Ref)
		}
		if reveal {
			label := nui.T("Show in folder")
			if p.App.Platform().OS == "darwin" {
				label = nui.T("Show in Finder")
			}
			if nui.MenuLine(m.Item(label).ID("reveal"), "folder", label, "").Chosen() {
				revealer(p).Reveal(it.Path)
			}
		}
	}, nui.PlainLook(c))
}

func revealer(p *nui.Page) nui.Revealer {
	r, _ := p.App.Backend().(nui.Revealer)
	return r
}

// copyImage puts the image itself on the clipboard, as a PNG; never its
// ref.
func copyImage(c *ui.Context, p *nui.Page, ref string) {
	svc := c.Services()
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
			svc.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, b))))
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

// viewerStage is the image: zoomed and panned, the side arrows over it.
func viewerStage(c *ui.Context, p *nui.Page, v *Viewer, items []ViewerItem, i int, o ViewerOpts, move func(int), closed *bool) {
	ref := items[i].Ref
	view := ui.Box(c).Grow(1).MinHeight(0).Clip().Center().Label(nui.T("Image preview"))
	img, loading := o.Load(ref, false)
	r := view.LayoutBounds()
	hover := view.Hovered()
	view.Children(func() {
		if img == nil {
			if loading {
				ui.Spinner(c).Size(20, 20)
			} else {
				ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
					nui.Icon(c, "image", 28).TextColor(ui.RGBA(255, 255, 255, .5))
					ui.Text(c, nui.T("Could not load the image")).FontSize(nui.FSSm).TextColor(ui.RGBA(255, 255, 255, .6))
				})
			}
		}
	})
	w, h := float32(0), float32(0)
	if img != nil {
		w, h = ui.ImageSize(img)
	}
	fit := float32(1)
	if w > 0 && h > 0 && r.W > 0 && r.H > 0 {
		fit = min(r.W/w, r.H/h, 1)
	}
	scale := func() float32 {
		if v.scale == 0 {
			return fit
		}
		return v.scale
	}
	view.HandleInput(func(ev ui.InputEvent) bool {
		var factor float32
		switch ev.Kind {
		case ui.InputZoom:
			factor = ev.Scale
		case ui.InputScroll:
			factor = float32(math.Exp(-float64(ev.DY) * .004))
		default:
			return false
		}
		if img == nil {
			return true
		}
		old := scale()
		v.scale = max(fit, min(8, old*factor))
		if v.scale == fit {
			v.scale = 0
		}
		x, y := ev.X-r.W/2, ev.Y-r.H/2
		v.x = x - (x-v.x)*scale()/old
		v.y = y - (y-v.y)*scale()/old
		return true
	})
	sw, sh := w*scale(), h*scale()
	xLimit, yLimit := max(0, (sw-r.W)/2), max(0, (sh-r.H)/2)
	pans := xLimit > .5 || yLimit > .5 // not a rounding remainder at Fit
	if dx, dy, ok := view.Dragged(); ok && (dx != 0 || dy != 0) {
		v.moved = true
		if pans {
			v.x += dx
			v.y += dy
		} else if p.Phone {
			v.swiping = true
			v.swipeX += dx
			v.swipeY += dy
		}
	}
	if v.swiping && !view.Pressed() {
		sx, sy := v.swipeX, v.swipeY
		v.swiping, v.swipeX, v.swipeY = false, 0, 0
		switch {
		case abs(sx) > swipePage && abs(sx) > abs(sy):
			if sx < 0 {
				move(1)
			} else {
				move(-1)
			}
		case sy > swipeClose && sy > abs(sx):
			*closed = true
		}
	}
	v.x = max(-xLimit, min(xLimit, v.x))
	v.y = max(-yLimit, min(yLimit, v.y))
	if img != nil && view.DoubleClicked() {
		if v.scale == 0 {
			v.scale = 1
		} else {
			v.scale = 0
		}
		v.x, v.y = 0, 0
	} else if view.Clicked() {
		if !v.moved {
			x, y, _ := view.PointerPosition()
			if img == nil || abs(x-r.W/2-v.x) > sw/2 || abs(y-r.H/2-v.y) > sh/2 {
				*closed = true // a click beside the image is on the backdrop
			}
		}
	}
	if !view.Pressed() {
		v.moved = false
	}
	if pans {
		view.Cursor(ui.CursorGrab)
		if view.Pressed() {
			view.Cursor(ui.CursorGrabbing)
		}
	}
	view.Children(func() {
		if img != nil && r.W > 0 {
			tx, ty := v.x, v.y
			if v.swiping {
				if abs(v.swipeX) > abs(v.swipeY) {
					tx += v.swipeX
				} else if v.swipeY > 0 {
					ty += v.swipeY
				}
			}
			ui.Image(c, img).Absolute().Left((r.W-sw)/2).Top((r.H-sh)/2).Size(sw, sh).Fit(ui.Contain).Translate(tx, ty).IgnoreInput(true)
		}
		if p.Phone || len(items) < 2 {
			return
		}
		arrow := func(key, icon, label string, d int, left bool) {
			n := i + d
			if n < 0 || n >= len(items) {
				return
			}
			b := ui.ButtonBase(c.Key(key)).Size(48, 48).Radius(24).Center().Label(label).Tooltip(label).
				Absolute().Top(max(0, r.H/2-24)).Background(ui.RGBA(0, 0, 0, .45)).Opacity(b2f(hover) * .95)
			if left {
				b.Left(16)
			} else {
				b.Right(16)
			}
			if b.Hovered() {
				b.Background(ui.RGBA(0, 0, 0, .65)).Opacity(1)
			}
			if b.Clicked() {
				move(d)
			}
			b.Children(func() { nui.Icon(c, icon, 26).TextColor(ui.RGBA(255, 255, 255, .95)) })
		}
		arrow("prev", "chevron_left", nui.T("Previous image"), -1, true)
		arrow("next", "chevron_right", nui.T("Next image"), 1, false)
	})
}

// viewerStrip is the row of thumbnails: a click goes to that image, the
// one shown is ringed. Only thumbnails in view are read.
func viewerStrip(c *ui.Context, v *Viewer, items []ViewerItem, i int, o ViewerOpts, phone bool) {
	size := float32(56)
	if phone {
		size = 48
	}
	cur := ViewerIndex(items, v.Ref)
	sc := nui.ScrollX(c, nil).Shrink(0).Height(size + 20).Label(nui.T("Thumbnails"))
	sc.Children(func() {
		ui.Row(c).Gap(6).Padding(10, 16).MinWidthPercent(100).Justify(ui.Center).Children(func() {
			for n, it := range items {
				b := ui.ButtonBase(c.Key(n)).Size(size, size).Shrink(0).Radius(8).Clip().
					Label(nui.T("Image {0} of {1}", n+1, len(items))).Selected(n == cur)
				if n == cur {
					b.Border(2, ui.RGBA(255, 255, 255, .95))
				} else {
					b.Border(1, ui.RGBA(255, 255, 255, .18)).Opacity(.7)
					if b.Hovered() {
						b.Opacity(1)
					}
				}
				if b.Clicked() {
					v.Ref = it.Ref
					v.scale, v.x, v.y, v.shown = 0, 0, 0, it.Ref
				}
				var img ui.ImageSource
				if b.InView() || n == cur {
					img, _ = o.Load(it.Ref, true)
				}
				b.Children(func() {
					if img != nil {
						ui.Image(c, img).Fit(ui.Cover).Size(size, size)
					} else {
						ui.Box(c).Size(size, size).Background(ui.RGBA(255, 255, 255, .08))
					}
				})
				if n == cur && b.Bounds().W == 0 {
					b.ScrollIntoView()
				}
			}
		})
	})
	_ = i
}

func abs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// DeliverableFile is a deliverable's file when it is on this machine
// (the desktop app, its Hub here, the file there and not gone), for Show
// in Finder; "" otherwise.
func DeliverableFile(p *nui.Page, w *client.Workspace, d client.Deliverable) string {
	pl := p.App.Platform()
	if w == nil || pl.Phone || pl.Browser || w.Hub.Link != "local" || d.Missing ||
		(d.Device != "" && d.Device != w.Hub.Name) ||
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
