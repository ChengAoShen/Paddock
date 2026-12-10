package session

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Images of the conversation ──────────────────────────────

// picture is an image read from the source, decoded once.
type picture struct {
	bmp     *ui.Bitmap
	err     bool
	loading bool
	size    int64     // bytes it holds once read (pixels, and data kept)
	used    time.Time // last asked for
}

// picCache keeps the pictures shown, by key, up to max bytes, the least
// recently shown let go first. It was a map kept for the process: every
// image a conversation ever showed stayed decoded at full size. A picture
// shown in the last picKeep is never let go (it would be read again in the
// next frame), so the cache can pass max while that many show at once.
type picCache struct {
	m     map[string]*picture
	bytes int64
	max   int64
}

const (
	picMax  = 96 << 20
	picKeep = 2 * time.Second
	// thumbSide is the most a thumbnail (shown at most 240 points wide)
	// is decoded to on either side: twice that for a Retina screen.
	thumbSide = 480
	// inlineSide is the same for an image shown in the conversation.
	inlineSide = 1120
)

// pictures are the images shown, by ref ("att:<hash>", "dlv:<id>", or a
// data: URL), and thumbRef of a ref for its thumbnail.
var pictures = &picCache{m: map[string]*picture{}, max: picMax}

func (pc *picCache) get(key string, now time.Time) *picture {
	pic := pc.m[key]
	if pic != nil {
		pic.used = now
	}
	return pic
}

func (pc *picCache) add(key string, pic *picture) { pc.m[key] = pic }

// done records what a picture holds once read, and lets the least recently
// shown others go while over max.
func (pc *picCache) done(pic *picture, now time.Time) {
	pc.bytes += pic.size
	for pc.bytes > pc.max {
		var oldK string
		var old *picture
		for k, x := range pc.m {
			if x == pic || x.loading || now.Sub(x.used) < picKeep {
				continue
			}
			if old == nil || x.used.Before(old.used) {
				oldK, old = k, x
			}
		}
		if old == nil {
			return
		}
		delete(pc.m, oldK)
		pc.bytes -= old.size
	}
}

// bitmapBytes is what a bitmap holds: its pixels, and the data it was
// decoded from when it keeps it (kept).
func bitmapBytes(bmp *ui.Bitmap, kept int) int64 {
	if bmp == nil {
		return int64(kept)
	}
	w, h := bmp.Size()
	return int64(w)*int64(h)*4 + int64(kept)
}

// imageRef is where an attachment's bytes come from: a data: URL holds
// them; "att:…" and "dlv:…" are read from the source.
func imageRef(a client.Attachment) string {
	switch {
	case strings.HasPrefix(a.URL, "data:"), strings.HasPrefix(a.URL, "att:"), strings.HasPrefix(a.URL, "dlv:"):
		return a.URL
	case a.Hash != "":
		return "att:" + a.Hash
	}
	return a.URL
}

// thumbRef is the key of a ref's thumbnail.
func thumbRef(ref string) string { return ref + "#thumb" }

// pictureOf returns the bitmap of a ref, whole, starting to read it the
// first time (nil until it is read).
func pictureOf(p *nui.Page, ref string) *picture { return readPicture(p, ref, ref, 0) }

// thumbOf returns a ref's picture decoded no larger than thumbSide.
func thumbOf(p *nui.Page, ref string) *picture {
	return readPicture(p, thumbRef(ref), ref, thumbSide)
}

// inlineOf returns a ref's picture decoded no larger than inlineSide, for
// an image shown in the conversation (at most 560 by 360 points).
func inlineOf(p *nui.Page, ref string) *picture {
	return readPicture(p, ref+"#inline", ref, inlineSide)
}

func decodePicture(b []byte, side int) (*ui.Bitmap, int64, error) {
	if side > 0 {
		bmp, err := ui.DecodeBitmapScaled(b, side)
		return bmp, bitmapBytes(bmp, 0), err
	}
	bmp, err := ui.DecodeBitmap(b) // keeps b to decode again
	return bmp, bitmapBytes(bmp, len(b)), err
}

func readPicture(p *nui.Page, key, ref string, side int) *picture {
	now := time.Now()
	if pic := pictures.get(key, now); pic != nil {
		return pic
	}
	pic := &picture{loading: true, used: now}
	pictures.add(key, pic)
	if strings.HasPrefix(ref, "data:") {
		if _, data, ok := strings.Cut(ref, ","); ok {
			if b, err := base64.StdEncoding.DecodeString(data); err == nil {
				pic.bmp, pic.size, _ = decodePicture(b, side)
			}
		}
		pic.size += int64(len(key)) // the key holds the data URL
		pic.loading, pic.err = false, pic.bmp == nil
		pictures.done(pic, now)
		return pic
	}
	src := p.App.Backend().Source()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, b, err := src.File(ctx, ref)
		cancel()
		var bmp *ui.Bitmap
		var size int64
		if err == nil {
			bmp, size, err = decodePicture(b, side)
		}
		p.App.Update(func() {
			pic.loading = false
			pic.bmp, pic.err, pic.size = bmp, err != nil || bmp == nil, size
			pictures.done(pic, time.Now())
		})
	}()
	return pic
}

// picView shows a ref's thumbnail at a size (cover), a well while it
// loads. Its sizes are at most 240 points: thumbSide is enough.
func picView(c *ui.Context, p *nui.Page, ref string, w, h float32) ui.Element {
	k := nui.Tok(c)
	pic := thumbOf(p, ref)
	if pic.bmp != nil {
		e := ui.Image(c, pic.bmp).Fit(ui.Cover)
		if w > 0 {
			e.Width(w)
		}
		if h > 0 {
			e.Height(h)
		}
		return e
	}
	if h == 0 {
		h = 120
	}
	box := ui.Box(c).Height(h).Background(k.Well).Center()
	if w > 0 {
		box.Width(w)
	}
	return box.Children(func() {
		if pic.loading {
			ui.Spinner(c).Size(14, 14)
		} else {
			nui.Icon(c, "image", 20).TextColor(k.Text3)
		}
	})
}
