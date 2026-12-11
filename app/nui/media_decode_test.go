package nui

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDecodePictureBitmapAndSVG(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2000, 1000))); err != nil {
		t.Fatal(err)
	}
	thumb, size, err := DecodePicture(b.Bytes(), 400)
	if err != nil || thumb == nil {
		t.Fatalf("scaled png: err=%v img=%v", err, thumb)
	}
	if w, h := ui.ImageSize(thumb); w > 400 || h > 400 {
		t.Errorf("scaled png size = %.0fx%.0f, want <= 400", w, h)
	}
	if size <= 0 || size > 400*400*4 {
		t.Errorf("scaled png bytes = %d", size)
	}

	full, fsize, err := DecodePicture(b.Bytes(), 0)
	if err != nil || full == nil {
		t.Fatalf("full png: err=%v img=%v", err, full)
	}
	if w, h := ui.ImageSize(full); w != 2000 || h != 1000 {
		t.Errorf("full png size = %.0fx%.0f, want 2000x1000", w, h)
	}
	if fsize < 2000*1000*4 {
		t.Errorf("full png bytes = %d", fsize)
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="640" height="320" viewBox="0 0 640 320"><rect width="640" height="320" fill="#eee"/><text x="20" y="40" font-size="16">Hello</text></svg>`)
	for _, side := range []int{0, 480, 1120} {
		img, sz, err := DecodePicture(svg, side)
		if err != nil || img == nil {
			t.Fatalf("svg (side=%d): err=%v img=%v", side, err, img)
		}
		if w, h := ui.ImageSize(img); w != 640 || h != 320 {
			t.Errorf("svg (side=%d) size = %.0fx%.0f, want 640x320", side, w, h)
		}
		if sz != int64(len(svg)) {
			t.Errorf("svg (side=%d) bytes = %d, want %d", side, sz, len(svg))
		}
	}

	if img, _, err := DecodePicture([]byte("not an image"), 480); err == nil || img != nil {
		t.Errorf("invalid input succeeded: img=%v err=%v", img, err)
	}
}
