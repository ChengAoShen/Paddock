package nui

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A click on an attached image's thumbnail shows it large; Close shuts it.
func TestAttachmentViewLarge(t *testing.T) {
	l := &Attachments{List: []Attachment{{Name: "shot.png", Mime: "image/png", Bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 40, 30)))}}}
	tt := ui.NewTester(func(c *ui.Context) { AttachmentsView(c, l) }, 800, 600)
	tt.Frame()
	if err := tt.Click("View image"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if l.viewing != 1 || !tt.HasText("shot.png") {
		t.Fatalf("not shown large: %d %q", l.viewing, tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if l.viewing != 0 {
		t.Fatal("Close left it open")
	}
}
