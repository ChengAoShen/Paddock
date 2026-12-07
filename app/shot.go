package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// saveShot writes the window as a PNG for design reviews, where the
// screen cannot be recorded. The page is transparent where the desktop
// shows through; the capture lays it over PADDOCK_WALLPAPER (if set)
// under an approximation of the under-window material: the wallpaper
// blurred, under a tint of the appearance. Shown in the View menu only
// when PADDOCK_SHOT names the file.
func (d *desktopShell) saveShot(path string) {
	go func() {
		b, err := d.win.CapturePage()
		if err != nil {
			log.Printf("shot: %v", err)
			return
		}
		page, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			log.Printf("shot: %v", err)
			return
		}
		r := page.Bounds()
		// The scale comes from PADDOCK_SHOT_SCALE, or from a file named like
		// the capture plus ".scale", so a running app can switch to @2x.
		sc, _ := strconv.Atoi(os.Getenv("PADDOCK_SHOT_SCALE"))
		if b, err := os.ReadFile(path + ".scale"); err == nil {
			sc, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if sc > 1 {
			done := make(chan struct{})
			captureScaled(d.win, r.Dx(), sc, func(b []byte, err error) {
				defer close(done)
				if err == nil {
					if p, err2 := png.Decode(bytes.NewReader(b)); err2 == nil {
						page = p
						return
					}
				}
				log.Printf("shot: @%dx: %v", sc, err)
			})
			<-done
			r = page.Bounds()
		}
		out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		dark := isDarkNow()
		if wp := os.Getenv("PADDOCK_WALLPAPER"); wp != "" {
			if f, err := os.Open(wp); err == nil {
				if img, _, err := image.Decode(f); err == nil {
					material(out, img, dark)
				}
				f.Close()
			}
		}
		xdraw.Draw(out, out.Bounds(), page, r.Min, xdraw.Over)
		var buf bytes.Buffer
		_ = png.Encode(&buf, out)
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			log.Printf("shot: %v", err)
		}
		log.Printf("shot: wrote %s", path)
	}()
}

// material draws the wallpaper as the window's material shows it: covered,
// heavily blurred (a small copy scaled up), under the appearance's tint.
func material(dst *image.RGBA, wall image.Image, dark bool) {
	db, wb := dst.Bounds(), wall.Bounds()
	// Cover: crop the wallpaper to the window's aspect.
	ar := float64(db.Dx()) / float64(db.Dy())
	cw, ch := wb.Dx(), int(float64(wb.Dx())/ar)
	if ch > wb.Dy() {
		ch, cw = wb.Dy(), int(float64(wb.Dy())*ar)
	}
	crop := image.Rect(wb.Min.X+(wb.Dx()-cw)/2, wb.Min.Y+(wb.Dy()-ch)/2, 0, 0)
	crop.Max = crop.Min.Add(image.Pt(cw, ch))
	small := image.NewRGBA(image.Rect(0, 0, 48, int(48/ar)))
	xdraw.BiLinear.Scale(small, small.Bounds(), wall, crop, xdraw.Src, nil)
	xdraw.CatmullRom.Scale(dst, db, small, small.Bounds(), xdraw.Src, nil)
	tint := color.NRGBA{236, 236, 240, 150}
	if dark {
		tint = color.NRGBA{30, 30, 32, 165}
	}
	xdraw.Draw(dst, db, &image.Uniform{tint}, image.Point{}, xdraw.Over)
}

func isDarkNow() bool {
	switch settings.get().Theme {
	case "dark":
		return true
	case "light":
		return false
	}
	return os.Getenv("PADDOCK_SHOT_DARK") == "1"
}

// runDebugScript evaluates <PADDOCK_SHOT>.js in the page and writes the
// result to <PADDOCK_SHOT>.out, for inspecting the page from outside.
func (d *desktopShell) runDebugScript(base string) {
	go func() {
		src, err := os.ReadFile(base + ".js")
		if err != nil {
			return
		}
		// "//size W H" resizes the window instead (the layout audits).
		var wd, ht int
		if n, _ := fmt.Sscanf(string(src), "//size %d %d", &wd, &ht); n == 2 {
			d.win.SetSize(wd, ht)
			_ = os.WriteFile(base+".out", []byte("ok"), 0o644)
			return
		}
		if d.win.Page() == nil {
			_ = os.WriteFile(base+".out", []byte("error: the window shows native UI"), 0o644)
			return
		}
		v, err := d.win.Page().Eval(string(src))
		out := []byte(fmt.Sprint(v))
		if err != nil {
			out = []byte("error: " + err.Error())
		}
		_ = os.WriteFile(base+".out", out, 0o644)
	}()
}
