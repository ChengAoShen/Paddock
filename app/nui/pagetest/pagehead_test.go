//go:build !js

package pagetest

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// headPages are the desktop's top-level pages that show a title: each
// starts its title, the line under it and its content at one place
// (nui.PageColumn, nui.PageHead). The board (its graph fills the panel,
// no title), a conversation (its own bar) and the browser's open tab (the
// page itself, edge to edge) lay out their own; /me is the phone's. The
// browser's page is inside Extensions (/library/browser), under its way
// back: Extensions' head is the one measured.
// /quotas is /routing opened scrolled to its subscriptions (PLAN-整修 (git history)
// 3.6), its head out of view.
var headPages = []string{"/sessions", "/plan", "/routing", "/deliverables", "/agents", "/library", "/devices", "/settings"}

// headBox is where a page's head and content start, in the window's DIPs.
type headBox struct {
	panel       ui.Rect // the page's glass panel
	title, sub  ui.Rect // sub is empty when the page has no line under its title
	trailing    ui.Rect // the head's last control at the right, empty for none
	contentLeft float32 // the leftmost thing drawn under the head
	headBottom  float32 // the bottom of the title, its line and its controls
	contentTop  float32 // the topmost thing drawn under the head
}

// measureHead finds the head of the page a Tester shows: its title by its
// text, right of the sidebar and under the top bar.
func measureHead(t *testing.T, tt *ui.Tester, title string) headBox {
	t.Helper()
	var hb headBox
	all := tt.AccessAll()
	for _, e := range all {
		b := e.Bounds
		if e.Name == title && e.Role == ui.RoleGroup && b.Y >= nui.BarH && b.W > hb.panel.W {
			hb.panel = b // the panel, named after its page
		}
	}
	for _, e := range all {
		b := e.Bounds
		if e.Name != title || e.Role != ui.RoleText || b.W == 0 || b.X < hb.panel.X || b.Y < hb.panel.Y {
			continue
		}
		if hb.title.W == 0 || b.Y < hb.title.Y { // the topmost in the panel
			hb.title = b
		}
	}
	if hb.title.W == 0 || hb.panel.W == 0 {
		t.Fatalf("no title %q (panel %v) in %q", title, hb.panel, tt.Texts())
	}
	bottom := hb.title.Y + hb.title.H
	// The line under the title: the texts that start right under it,
	// at its left.
	for _, e := range all {
		b := e.Bounds
		if e.Role == ui.RoleText && b.W > 0 && math.Abs(float64(b.Y-(hb.title.Y+hb.title.H+4))) < 1.5 && b.X >= hb.title.X-1 && b.X < hb.title.X+hb.title.W {
			if hb.sub.W == 0 || b.X < hb.sub.X {
				hb.sub = b
			}
		}
	}
	if hb.sub.W > 0 {
		bottom = hb.sub.Y + hb.sub.H
	}
	// The head's controls: the rightmost control beside the title (they
	// may stand out a few points above it, centred on it).
	for _, e := range all {
		b := e.Bounds
		if e.Role == ui.RoleText || e.Role == ui.RoleGroup || b.W == 0 || b.Y < hb.title.Y-6 || b.Y > bottom || b.X < hb.title.X+hb.title.W/2 {
			continue
		}
		if b.X+b.W > hb.trailing.X+hb.trailing.W {
			hb.trailing = b
		}
	}
	if hb.trailing.W > 0 && hb.trailing.Y+hb.trailing.H > bottom {
		bottom = hb.trailing.Y + hb.trailing.H
	}
	// Figures in the head's right half (Subscriptions'), on a card: the
	// head ends at the card's lower edge.
	var figs ui.Rect
	for _, e := range all {
		b := e.Bounds
		if e.Role != ui.RoleText || b.W == 0 || b.Y < hb.title.Y-6 || b.Y > bottom || b.X < hb.panel.X+hb.panel.W/2 {
			continue
		}
		if figs.W == 0 || b.Y+b.H > figs.Y+figs.H {
			figs = b
		}
	}
	if figs.W > 0 {
		img := tt.Image()
		x, y0 := int(figs.X+figs.W/2), int(figs.Y+figs.H)+1
		edge := y0
		for y := y0; y < y0+16; y++ {
			if diff(img.RGBAAt(x, y), img.RGBAAt(x, y-1)) > 6 {
				edge = y + 1
			}
		}
		bottom = max(bottom, float32(edge))
	}
	hb.headBottom = bottom
	hb.contentLeft = contentLeft(tt.Image(), hb.panel, bottom)
	hb.contentTop = contentTop(tt.Image(), hb.panel, bottom)
	return hb
}

// contentLeft is the leftmost column of the panel, under its head, that
// differs from the panel's own glass on its row: a card's edge, a text, a
// control (the Tester draws at scale 1).
func contentLeft(img *image.RGBA, panel ui.Rect, from float32) float32 {
	x0, x1 := int(panel.X)+4, int(panel.X+panel.W/2)
	best := x1
	for y := int(from) + 4; y < int(from)+220 && y < int(panel.Y+panel.H)-8; y++ {
		ref := img.RGBAAt(x0, y)
		for x := x0 + 1; x < best; x++ {
			if diff(img.RGBAAt(x, y), ref) > 30 {
				best = x
				break
			}
		}
	}
	return float32(best)
}

// contentTop is the first row of the panel, under its head, that differs
// sharply from the row above it: a card's lit top edge, a control's, a
// text's (the glass and a card's shadow shade by a step or two a row; the
// Tester draws at scale 1).
func contentTop(img *image.RGBA, panel ui.Rect, from float32) float32 {
	x0, x1 := int(panel.X)+4, int(panel.X+panel.W)-8
	for y := int(from) + 3; y < int(panel.Y+panel.H)-8; y++ {
		for x := x0; x < x1; x++ {
			if diff(img.RGBAAt(x, y), img.RGBAAt(x, y-1)) > 10 {
				return float32(y)
			}
		}
	}
	return panel.Y + panel.H
}

func diff(a, b color.RGBA) int {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(a.R, b.R) + d(a.G, b.G) + d(a.B, b.B)
}

// Every page's title, the line under it and its content start at the same
// place, in Chinese and in English, in a wide window and a narrow one: the
// owner saw Rules, Browser and others sit elsewhere than the rest.
// -short measures Chinese at 1440 and English at 1000.
func TestPageHeadsLineUp(t *testing.T) {
	for _, w := range []int{1440, 1000} {
		for _, lang := range []string{"zh", "en"} {
			if testing.Short() && (lang == "zh") != (w == 1440) {
				continue
			}
			var first string
			var want headBox
			for _, path := range headPages {
				a, _ := newApp(t, path)
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				tt := ui.NewTesterWith(a.View, float32(w), 900, ui.TesterOptions{})
				settleHead(tt)
				head, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "?")
				hb := measureHead(t, tt, nui.TitleOf(head))
				where := fmt.Sprintf("%s %d %s", path, w, lang)
				t.Logf("%-28s title %.1f,%.1f h%.1f  sub %.1f,%.1f  content x %.0f gap %.1f  trailing %.1f,%.1f h%.1f right %.1f  panel %.0f,%.0f",
					where, hb.title.X, hb.title.Y, hb.title.H, hb.sub.X, hb.sub.Y, hb.contentLeft, hb.contentTop-hb.headBottom, hb.trailing.X, hb.trailing.Y, hb.trailing.H,
					hb.trailing.X+hb.trailing.W, hb.panel.X, hb.panel.Y)
				// Where the standard puts them in the panel.
				if got, want := hb.title.X-hb.panel.X, float32(1+nui.PageSide); !near(got, want) {
					t.Errorf("%s: title at %.1f from the panel's left, want %.0f", where, got, want)
				}
				if got, want := hb.title.Y-hb.panel.Y, float32(1+nui.PageTop+4); !near(got, want) {
					t.Errorf("%s: title at %.1f from the panel's top, want %.0f", where, got, want)
				}
				if hb.sub.W > 0 {
					if got := hb.sub.Y - (hb.title.Y + hb.title.H); !near(got, 4) {
						t.Errorf("%s: %.1f between the title and the line under it, want 4", where, got)
					}
					if !near(hb.sub.X, hb.title.X) {
						t.Errorf("%s: the line under the title at x %.1f, the title at %.1f", where, hb.sub.X, hb.title.X)
					}
				}
				if !near(hb.contentLeft, hb.title.X) {
					t.Errorf("%s: content starts at x %.0f, the title at %.1f", where, hb.contentLeft, hb.title.X)
				}
				// One gap under every head: its box at PageGap (a text's
				// ink starts a few points under its box).
				if got := hb.contentTop - hb.headBottom; got < nui.PageGap-1.5 || got > nui.PageGap+4 {
					t.Errorf("%s: the first thing under the head is %.1f under it, want %d", where, got, nui.PageGap)
				}
				// The head's controls on the title's row, centred on it
				// (both windows have the room).
				if hb.trailing.W > 0 {
					if got, want := hb.trailing.Y+hb.trailing.H/2, hb.title.Y+hb.title.H/2; !near(got, want) {
						t.Errorf("%s: the head's controls centred at y %.1f, the title at %.1f", where, got, want)
					}
				}
				if hb.trailing.W > 0 {
					if got, want := hb.panel.X+hb.panel.W-(hb.trailing.X+hb.trailing.W), float32(1+nui.PageSide); !near(got, want) {
						t.Errorf("%s: the head's controls end %.1f from the panel's right, want %.0f", where, got, want)
					}
				}
				// And the same as every other page's.
				if first == "" {
					first, want = path, hb
					continue
				}
				if !near(hb.title.X, want.title.X) || !near(hb.title.Y, want.title.Y) || !near(hb.contentLeft, want.contentLeft) {
					t.Errorf("%s: title at %.1f,%.1f, content at %.0f; %s has %.1f,%.1f, %.0f", where,
						hb.title.X, hb.title.Y, hb.contentLeft, first, want.title.X, want.title.Y, want.contentLeft)
				}
				if !near(hb.title.H, want.title.H) {
					t.Errorf("%s: a title %.1f tall, %s's %.1f", where, hb.title.H, first, want.title.H)
				}
			}
		}
	}
}

// settleHead draws a page until it stands still, and closes a dialog another
// test left open (the import dialog of Conversations is the package's).
func settleHead(tt *ui.Tester) {
	for range 4 {
		tt.Frame()
	}
	tt.Key(0, ui.KeyEscape)
	for range 2 {
		tt.Frame()
	}
}

func near(a, b float32) bool { return math.Abs(float64(a-b)) <= 1 }

// TestPageHeadShots draws every page in Chinese at 1440 and a sheet of
// their heads one under another, with a line at the title's left and top,
// to see at a glance that they line up: PAGEHEAD_SHOTS=<dir> go test
// ./nui -run TestPageHeadShots.
func TestPageHeadShots(t *testing.T) {
	dir := os.Getenv("PAGEHEAD_SHOTS")
	if dir == "" {
		t.Skip("PAGEHEAD_SHOTS not set")
	}
	const w, h, band = 1440, 900, 150
	paths := append([]string{"/board"}, headPages...)
	sheet := image.NewRGBA(image.Rect(0, 0, w, band*len(paths)))
	var guideX, guideY int
	for i, path := range paths {
		a, _ := newApp(t, path)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{})
		settleHead(tt)
		name := strings.NewReplacer("/", "", "?", "-", "=", "-").Replace(path)
		img := tt.Image()
		nuitest.SavePNG(t, filepath.Join(dir, name+"-zh-1440.png"), img)
		if path != "/board" && guideX == 0 {
			head, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "?")
			hb := measureHead(t, tt, nui.TitleOf(head))
			guideX, guideY = int(hb.title.X), int(hb.title.Y)
		}
		draw.Draw(sheet, image.Rect(0, i*band, w, (i+1)*band), img, image.Pt(0, 40), draw.Src)
		tt.Resize(1000, 800) // and in a narrow window
		for range 3 {
			tt.Frame()
		}
		nuitest.SavePNG(t, filepath.Join(dir, name+"-zh-1000.png"), tt.Image())
	}
	red := color.RGBA{230, 40, 40, 255}
	for y := 0; y < sheet.Bounds().Dy(); y++ {
		sheet.SetRGBA(guideX, y, red)
	}
	for i := range paths {
		for x := 0; x < w; x++ {
			sheet.SetRGBA(x, i*band+guideY-40, red)
			sheet.SetRGBA(x, (i+1)*band-1, color.RGBA{0, 0, 0, 255})
		}
	}
	nuitest.SavePNG(t, filepath.Join(dir, "heads-sheet-zh-1440.png"), sheet)
}
