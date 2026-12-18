package agentd

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sync"

	_ "image/gif" // decoded for scaled copies
)

// Scaled copies of stored images: a picture shown small (a thumbnail, an
// image in the conversation) is read at the size shown, not whole. Over
// the relay a 1 MB screenshot was read whole, up to three times, for a
// 76 px thumbnail. Copies are made once and kept in attachments/scaled,
// one per size step.

// scaledSteps are the sizes a copy is made at: the app's thumbnail (480)
// and conversation (1120) sides, and a small one for lists.
var scaledSteps = []int{160, 480, 1120}

// scaledStep is the copy size for a side asked for: the smallest step at
// least as big; 0 (the original) past the last.
func scaledStep(side int) int {
	for _, s := range scaledSteps {
		if side <= s {
			return s
		}
	}
	return 0
}

var scaledMu sync.Mutex

// Scaled returns the path and type of a copy of the stored image hash no
// larger than side on either edge (a step of scaledSteps), made the first
// time. The original is returned when side is 0 or past the last step,
// when the image is already that small, and when it isn't a PNG, JPEG or
// GIF.
func (a *Attachments) Scaled(hash string, side int) (Attachment, error) {
	orig, f, err := a.Open(hash)
	if err != nil {
		return Attachment{}, err
	}
	f.Close()
	step := scaledStep(side)
	switch {
	case step == 0, orig.Mime != "image/png" && orig.Mime != "image/jpeg" && orig.Mime != "image/gif":
		return orig, nil
	}
	dir := filepath.Join(a.dir, "scaled")
	for _, ext := range []string{".jpg", ".png"} {
		p := filepath.Join(dir, fmt.Sprintf("%s-%d%s", hash, step, ext))
		if fi, err := os.Stat(p); err == nil {
			return Attachment{Hash: hash, Mime: mimeOfExt(ext), Size: fi.Size(), Path: p}, nil
		}
	}
	// one copy made at a time: a page asking for ten thumbnails at once
	// doesn't decode ten screenshots at once
	scaledMu.Lock()
	defer scaledMu.Unlock()
	data, err := os.ReadFile(orig.Path)
	if err != nil {
		return Attachment{}, err
	}
	out, ext, ok := ScaleImage(data, step)
	if !ok {
		return orig, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Attachment{}, err
	}
	p := filepath.Join(dir, fmt.Sprintf("%s-%d%s", hash, step, ext))
	if err := writeAtomic(p, out); err != nil {
		return Attachment{}, err
	}
	return Attachment{Hash: hash, Mime: mimeOfExt(ext), Size: int64(len(out)), Path: p}, nil
}

func mimeOfExt(ext string) string {
	if ext == ".png" {
		return "image/png"
	}
	return "image/jpeg"
}

// ScaleImage scales an image's bytes so neither edge is over side: a JPEG
// when it is opaque, else a PNG. ok is false when it can't be decoded or
// is already that small.
func ScaleImage(data []byte, side int) (out []byte, ext string, ok bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || side <= 0 || cfg.Width <= side && cfg.Height <= side {
		return nil, "", false
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	dst := Downscale(src, side)
	var buf bytes.Buffer
	if opaque(dst) {
		err, ext = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}), ".jpg"
	} else {
		err, ext = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, dst), ".png"
	}
	if err != nil {
		return nil, "", false
	}
	return buf.Bytes(), ext, true
}

func opaque(m *image.RGBA) bool {
	for i := 3; i < len(m.Pix); i += 4 {
		if m.Pix[i] != 0xff {
			return false
		}
	}
	return true
}

// Downscale shrinks src so neither edge is over side, each pixel the mean
// of the source pixels it covers (a box filter: sharp for screenshots,
// and fast).
func Downscale(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh
	if sw >= sh && sw > side {
		dw, dh = side, max(1, sh*side/sw)
	} else if sh > side {
		dw, dh = max(1, sw*side/sh), side
	}
	rgba, ok := src.(*image.RGBA)
	if !ok || rgba.Rect.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(rgba, rgba.Rect, src, b.Min, draw.Src)
	}
	if dw == sw && dh == sh {
		return rgba
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	sum := make([]uint32, dw*4)
	cnt := make([]uint32, dw)
	// the source columns each destination column starts at
	x0 := make([]int, dw+1)
	for x := 0; x <= dw; x++ {
		x0[x] = x * sw / dw
	}
	for y := 0; y < dh; y++ {
		clear(sum)
		clear(cnt)
		for sy := y * sh / dh; sy < max((y+1)*sh/dh, y*sh/dh+1); sy++ {
			row := rgba.Pix[sy*rgba.Stride:]
			for x := 0; x < dw; x++ {
				for sx := x0[x]; sx < max(x0[x+1], x0[x]+1); sx++ {
					p := row[sx*4 : sx*4+4]
					s := sum[x*4 : x*4+4]
					s[0] += uint32(p[0])
					s[1] += uint32(p[1])
					s[2] += uint32(p[2])
					s[3] += uint32(p[3])
					cnt[x]++
				}
			}
		}
		out := dst.Pix[y*dst.Stride:]
		for x := 0; x < dw; x++ {
			n := cnt[x]
			for c := 0; c < 4; c++ {
				out[x*4+c] = uint8((sum[x*4+c] + n/2) / n)
			}
		}
	}
	return dst
}
