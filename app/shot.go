package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
)

// saveShot writes the window as one PNG: the native shell (sidebar,
// toolbar) captured by MyGo, with the page's own capture laid under it.
// Design reviews use it where the screen cannot be recorded; the glass
// itself (NSGlassEffectView) is drawn by the window server and is not in
// either capture. Shown in the View menu only when PADDOCK_SHOT names the
// file.
func (d *desktopShell) saveShot(path string) {
	go func() {
		native, err := d.win.CapturePage()
		if err != nil {
			log.Printf("shot: %v", err)
			return
		}
		nimg, err := png.Decode(bytes.NewReader(native))
		if err != nil {
			log.Printf("shot: %v", err)
			return
		}
		var wimg image.Image
		if d.page != nil && d.term == nil {
			if web, err := d.page.CapturePage(); err == nil {
				wimg, _ = png.Decode(bytes.NewReader(web))
			}
		}
		out := image.NewRGBA(nimg.Bounds())
		// The sidebar's material is see-through in the capture: lay it on
		// a flat tone of the system's sidebar for the appearance, which
		// the page's background tells.
		under := color.RGBA{0xec, 0xec, 0xee, 0xff}
		probe := nimg
		if wimg != nil {
			probe = wimg
		}
		pb := probe.Bounds()
		if c := color.RGBAModel.Convert(probe.At(pb.Max.X-3, pb.Max.Y-3)).(color.RGBA); int(c.R)+int(c.G)+int(c.B) < 300 {
			under = color.RGBA{0x2a, 0x2a, 0x2d, 0xff}
		}
		draw.Draw(out, out.Bounds(), &image.Uniform{under}, image.Point{}, draw.Src)
		draw.Draw(out, out.Bounds(), nimg, image.Point{}, draw.Over)
		if wimg != nil {
			composite(out, nimg, wimg)
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, out)
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			log.Printf("shot: %v", err)
		}
		log.Printf("shot: wrote %s", path)
	}()
}

// composite puts the page under the native capture: the page fills the
// right of the window, at full height; native pixels that differ from the
// window's background (toolbar text, capsules) stay on top.
func composite(out *image.RGBA, native, web image.Image) {
	nb, wb := native.Bounds(), web.Bounds()
	scale := float64(nb.Dy()) / float64(wb.Dy())
	ww := int(float64(wb.Dx()) * scale)
	x0 := nb.Dx() - ww
	bg := color.RGBAModel.Convert(native.At(nb.Dx()-3, nb.Dy()-3)).(color.RGBA)
	near := func(c color.RGBA) bool {
		if c.A < 8 {
			return true
		}
		d := func(a, b uint8) int {
			if a > b {
				return int(a - b)
			}
			return int(b - a)
		}
		return d(c.R, bg.R)+d(c.G, bg.G)+d(c.B, bg.B) < 12
	}
	for y := 0; y < nb.Dy(); y++ {
		for x := x0; x < nb.Dx(); x++ {
			n := color.RGBAModel.Convert(native.At(x, y)).(color.RGBA)
			if !near(n) {
				continue
			}
			wx := wb.Min.X + int(float64(x-x0)/scale)
			wy := wb.Min.Y + int(float64(y)/scale)
			out.Set(x, y, web.At(wx, wy))
		}
	}
}

// runDebugScript evaluates <PADDOCK_SHOT>.js in the page and writes the
// result to <PADDOCK_SHOT>.out, for inspecting the page from outside.
func (d *desktopShell) runDebugScript(base string) {
	go func() {
		src, err := os.ReadFile(base + ".js")
		if err != nil || d.page == nil {
			return
		}
		v, err := d.page.Page().Eval(string(src))
		out := []byte(fmt.Sprint(v))
		if err != nil {
			out = []byte("error: " + err.Error())
		}
		_ = os.WriteFile(base+".out", out, 0o644)
	}()
}
