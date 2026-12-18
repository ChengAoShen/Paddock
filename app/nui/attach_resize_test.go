package nui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// A Retina screenshot attached is sent at SendSide on its longer edge, in
// its own format; a small one, and a type not scaled, go as they are.
func TestAttachmentScaledForSend(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 5120, 2880))
	for y := 0; y < 2880; y += 9 {
		for x := 0; x < 5120; x++ {
			m.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var p, j bytes.Buffer
	if err := png.Encode(&p, m); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, m, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		b    []byte
		kind string
	}{{"shot.png", p.Bytes(), "png"}, {"shot.jpg", j.Bytes(), "jpeg"}} {
		at := NewAttachment(tc.name, tc.b)
		b, _ := base64.StdEncoding.DecodeString(at.Data)
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || kind != tc.kind || cfg.Width != SendSide || cfg.Height != 2880*SendSide/5120 {
			t.Fatalf("%s: %dx%d %s %v", tc.name, cfg.Width, cfg.Height, kind, err)
		}
		if at.Size != int64(len(b)) || at.Size >= int64(len(tc.b)) {
			t.Fatalf("%s: size %d of %d", tc.name, at.Size, len(tc.b))
		}
	}
	small := image.NewRGBA(image.Rect(0, 0, 64, 64))
	var s bytes.Buffer
	_ = png.Encode(&s, small)
	if at := NewAttachment("small.png", s.Bytes()); at.Size != int64(s.Len()) {
		t.Fatalf("a small image changed: %d of %d", at.Size, s.Len())
	}
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	if at := NewAttachment("a.gif", gif); at.Size != int64(len(gif)) {
		t.Fatalf("a GIF changed")
	}
}
