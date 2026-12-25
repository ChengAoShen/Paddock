package nui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A click on an attached image's thumbnail shows it large; Close shuts it.
func TestAttachmentViewLarge(t *testing.T) {
	SetLang("en")
	l := NewAttachments()
	l.Add(Attachment{Name: "shot.png", Mime: "image/png", Bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 40, 30)))})
	l.Add(Attachment{Name: "notes.txt", Mime: "text/plain", Size: 12})
	tt := ui.NewTester(func() { AttachmentsView(l) }, 800, 600)
	tt.Frame()
	if err := tt.Click("View image"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if !tt.HasText("shot.png") {
		t.Fatalf("not shown large: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("shot.png") {
		t.Fatal("Close left it open")
	}
	// Each has its own remove button.
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	if ats := l.List.Peek(); len(ats) != 1 || ats[0].Name != "notes.txt" {
		t.Fatalf("left %+v", ats)
	}
}

// The large view shows the image itself, not its thumbnail, and its Close
// button, clear of the title bar that drags the window, takes the click.
func TestAttachmentLargeIsTheImage(t *testing.T) {
	SetLang("en")
	was := SyncReads
	SyncReads = true
	defer func() { SyncReads = was }()
	// Stripes one pixel wide: a thumbnail blurs them to gray.
	src := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := range 400 {
		for x := range 600 {
			v := uint8(x % 2 * 255)
			src.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	l := NewAttachments()
	l.Add(NewAttachment("shot.png", b.Bytes()))
	if w, _ := l.List.Peek()[0].Bmp.Size(); w > composerThumb {
		t.Fatalf("the thumbnail is %d wide", w)
	}
	const barH = 52
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(barH)).DragWindow()
		ui.Box().Style(s.Height(300))
		AttachmentsView(l)
	}, 632, 400+barH+48+24) // the image at its own size
	tt.SetTitleBar(ui.TitleBar{Height: barH, Left: 78})
	if err := tt.Click("View image"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	pic := tt.Image()
	sharp := 0
	for x := 200; x < 400; x++ {
		c, _, _, _ := pic.At(x, 300).RGBA()
		if c>>8 < 60 || c>>8 > 195 {
			sharp++
		}
	}
	if sharp < 180 {
		t.Errorf("the large view is not the image itself: %d of 200 pixels are its black or white", sharp)
	}
	btn, ok := tt.Find("Close")
	if !ok || btn.Y < barH || btn.W > 40 {
		t.Fatalf("the Close button is at %v, the title bar %v tall", btn, barH)
	}
	tt.ClickAt(ui.Point{X: btn.X + btn.W/2, Y: btn.Y + btn.H/2})
	tt.Advance(time.Second)
	if tt.HasText("shot.png") {
		t.Error("a click on Close left it open")
	}
	if n := tt.WindowDrags(); n != 0 {
		t.Errorf("the click dragged the window %d times", n)
	}
}
