package session

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// A zero scale follows the viewport's fit as the window resizes.
type imageTransform struct {
	scale, x, y float32
}

func (st *state) openImage(refs []string, index int) {
	st.zoom, st.zoomRefs, st.zoomIndex = refs[index], refs, index
	st.imageView = imageTransform{}
}

func imageDialog(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	open := true
	move := func(delta int) {
		next := st.zoomIndex + delta
		if next >= 0 && next < len(st.zoomRefs) {
			st.openImage(st.zoomRefs, next)
		}
	}
	var deliverable string
	nui.GuardDialog(c, &open, nil, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(k.Scrim)
		if p.Phone {
			t, r, b, l := c.SafeArea()
			backdrop.Padding(t, r, b, l)
			ww, wh := c.Size()
			panel.Size(ww-l-r, wh-t-b).MaxWidth(ww - l - r).MaxHeight(wh - t - b)
		} else {
			panel.Fill().MaxWidthPercent(92).MaxHeightPercent(90).Radius(16).Clip().Border(1, k.GlassBorder)
		}
		panel.Background(k.SheetBG).Label(nui.T("Image"))
		if c.Shortcut(0, ui.KeyLeft) {
			move(-1)
		}
		if c.Shortcut(0, ui.KeyRight) {
			move(1)
		}
		ui.Row(c).Padding(4, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			if nui.Btn(c, nui.T("Fit image"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 36)).Clicked() {
				st.imageView = imageTransform{}
			}
			if nui.Btn(c, nui.T("100%"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 36)).Clicked() {
				st.imageView = imageTransform{scale: 1}
			}
			ui.Spacer(c)
			b := ui.ButtonBase(c).Size(rowHeight(p, 36), rowHeight(p, 36)).Radius(8).Center().Label(nui.T("Close")).Tooltip(nui.T("Close"))
			if b.Clicked() {
				*closed = true
			}
			b.Children(func() { nui.Icon(c, "xmark", 15).TextColor(k.Text) })
		})
		imageViewport(c, p, st, closed)
		if len(st.zoomRefs) > 1 {
			ui.Row(c).Padding(4, 8).Gap(4).Children(func() {
				if nui.Btn(c, nui.T("Previous image"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 36)).Disabled(st.zoomIndex == 0).Clicked() {
					move(-1)
				}
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Next image"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 36)).Disabled(st.zoomIndex == len(st.zoomRefs)-1).Clicked() {
					move(1)
				}
			})
		}
		if id, ok := strings.CutPrefix(st.zoom, "dlv:"); ok {
			ui.Row(c).Padding(4, 8).Justify(ui.Center).Children(func() {
				if nui.Btn(c, nui.T("Open in Deliverables"), "", nui.BtnGhost, nui.BtnSm).Height(rowHeight(p, 32)).Clicked() {
					deliverable = id
					*closed = true
				}
			})
		}
	})
	if !open {
		st.zoom, st.zoomRefs, st.zoomIndex = "", nil, 0
		st.imageView = imageTransform{}
	}
	if deliverable != "" {
		p.Go("/deliverables/" + deliverable)
	}
}

func imageViewport(c *ui.Context, p *nui.Page, st *state, closed *bool) {
	k := nui.Tok(c)
	view := ui.Box(c).Grow(1).MinHeight(0).Clip().Center().Background(k.Well).Label(nui.T("Image preview"))
	pic := pictureOf(p, st.zoom)
	if pic.bmp == nil {
		view.Children(func() { picView(c, p, st.zoom, 0, 240) })
		return
	}
	w, h := ui.ImageSize(pic.bmp)
	r := view.LayoutBounds()
	if w <= 0 || h <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	fit := min(r.W/w, r.H/h, 1)
	v := &st.imageView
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
		old := scale()
		v.scale = max(fit, min(8, old*factor))
		x, y := ev.X-r.W/2, ev.Y-r.H/2
		v.x = x - (x-v.x)*v.scale/old
		v.y = y - (y-v.y)*v.scale/old
		return true
	})
	if dx, dy, ok := view.Dragged(); ok {
		v.x += dx
		v.y += dy
	}
	sw, sh := w*scale(), h*scale()
	xLimit, yLimit := max(0, (sw-r.W)/2), max(0, (sh-r.H)/2)
	v.x = max(-xLimit, min(xLimit, v.x))
	v.y = max(-yLimit, min(yLimit, v.y))
	if view.Clicked() {
		x, y, _ := view.PointerPosition()
		if math.Abs(float64(x-r.W/2-v.x)) > float64(sw/2) || math.Abs(float64(y-r.H/2-v.y)) > float64(sh/2) {
			*closed = true
		}
	}
	if xLimit > 0 || yLimit > 0 {
		view.Cursor(ui.CursorGrab)
		if view.Pressed() {
			view.Cursor(ui.CursorGrabbing)
		}
	}
	view.Children(func() {
		ui.Image(c, pic.bmp).Absolute().Left((r.W-sw)/2).Top((r.H-sh)/2).Size(sw, sh).Fit(ui.Contain).Translate(v.x, v.y)
	})
}
