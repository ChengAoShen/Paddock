package nui

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// SendSide is the longest edge an image is sent at. Claude scales an image
// over 1568 px down itself, and takes at most 2000 px when a conversation
// holds many images; GPT models look at 2048 px at most. A Retina
// screenshot (5120 px, 10 MB) went up whole: over the relay that was the
// slow part of sending it.
const SendSide = 2000

// shrinkForSend returns a PNG or JPEG image scaled so neither edge is
// over SendSide, in its own format, and whether it changed. Other images,
// and those already small enough, are kept as they are.
func shrinkForSend(mime string, b []byte) ([]byte, bool) {
	if mime != "image/png" && mime != "image/jpeg" {
		return b, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= SendSide && cfg.Height <= SendSide {
		return b, false
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return b, false
	}
	w, h := cfg.Width, cfg.Height
	if w >= h {
		w, h = SendSide, max(1, h*SendSide/w)
	} else {
		w, h = max(1, w*SendSide/h), SendSide
	}
	var dst draw.Image = image.NewRGBA(image.Rect(0, 0, w, h))
	if _, gray := src.(*image.Gray); gray {
		dst = image.NewGray(image.Rect(0, 0, w, h))
	}
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if mime == "image/jpeg" {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, dst)
	}
	if err != nil || out.Len() >= len(b) {
		return b, false
	}
	return out.Bytes(), true
}
