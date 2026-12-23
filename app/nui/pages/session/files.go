package session

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Images of the conversation ──────────────────────────────

// picture is an image read from the source, decoded once (bitmap or SVG).
type picture struct {
	img     ui.ImageSource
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
	// landed are the pictures read off the main thread, put in place by
	// the next frame (land): the reading goroutine touches nothing a
	// frame reads.
	mu     sync.Mutex
	landed []landedPic
}

// landedPic is a picture read, waiting for the frame to take it.
type landedPic struct {
	pic  *picture
	img  ui.ImageSource
	err  bool
	size int64
}

// land puts the pictures read since the last frame in place.
func (pc *picCache) land(now time.Time) {
	pc.mu.Lock()
	ls := pc.landed
	pc.landed = nil
	pc.mu.Unlock()
	for _, l := range ls {
		l.pic.loading = false
		l.pic.img, l.pic.err, l.pic.size = l.img, l.err, l.size
		pc.done(l.pic, now)
	}
}

// picMax bounds the decoded pictures: on a desktop about ten images shown
// in conversations (1120 px, ~3 MB each) and their thumbnails, inside the
// app's 100 MB; on a phone half that, under the 64 MB its memory limit
// starts from (app/memlimit.go). It was 96 MB for both. A picture
// shown in the last picKeep stays whatever the total.
const (
	picMax      = 32 << 20
	picMaxPhone = 16 << 20
	picKeep     = 2 * time.Second
	// thumbSide is the most a thumbnail (shown at most 240 points wide)
	// is decoded to on either side: twice that for a Retina screen.
	thumbSide = 480
	// inlineSide is the same for an image shown in the conversation.
	inlineSide = 1120
)

// picturesOf returns the per-App decoded picture cache so switching Hubs
// drops stale images cleanly.
func picturesOf(a *nui.App) *picCache {
	return nui.StateOf(a, "session.pictures", func() *picCache {
		limit := int64(picMax)
		if a.Platform().Phone {
			limit = picMaxPhone
		}
		return &picCache{m: map[string]*picture{}, max: limit}
	})
}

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

func decodePicture(b []byte, side int) (ui.ImageSource, int64, error) {
	return nui.DecodePicture(b, side)
}

func readPicture(p *nui.Page, key, ref string, side int) *picture {
	// A deliverable keeps its id as the agent writes it again: its
	// version is in the key, or the conversation kept showing the first
	// picture while the Deliverables page showed the latest.
	if id, ok := strings.CutPrefix(ref, "dlv:"); ok {
		if w := p.App.Workspace(); w != nil {
			for _, d := range w.Deliverables {
				if d.ID == id {
					key += "@v" + strconv.Itoa(d.Version)
					break
				}
			}
		}
	}
	pc := picturesOf(p.App)
	now := time.Now()
	pc.land(now)
	if pic := pc.get(key, now); pic != nil {
		return pic
	}
	pic := &picture{loading: true, used: now}
	pc.add(key, pic)
	if strings.HasPrefix(ref, "data:") {
		if _, data, ok := strings.Cut(ref, ","); ok {
			if b, err := base64.StdEncoding.DecodeString(data); err == nil {
				pic.img, pic.size, _ = decodePicture(b, side)
			}
		}
		pic.size += int64(len(key)) // the key holds the data URL
		pic.loading, pic.err = false, pic.img == nil
		pc.done(pic, now)
		return pic
	}
	src := p.App.Backend().Source()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var b []byte
		var err error
		if sf, ok := src.(client.ScaledFiles); ok && side > 0 {
			_, b, err = sf.ScaledFile(ctx, ref, side)
		} else {
			_, b, err = src.File(ctx, ref)
		}
		cancel()
		var img ui.ImageSource
		var size int64
		if err == nil {
			img, size, err = decodePicture(b, side)
		}
		pc.mu.Lock()
		pc.landed = append(pc.landed, landedPic{pic: pic, img: img, err: err != nil || img == nil, size: size})
		pc.mu.Unlock()
		p.App.Update(func() {}) // a frame, which lands it
	}()
	return pic
}

// picView shows a ref's thumbnail at a size (cover), a well while it
// loads. Its sizes are at most 240 points: thumbSide is enough.
func picView(c *ui.Context, p *nui.Page, ref string, w, h float32) ui.Element {
	k := nui.Tok(c)
	pic := thumbOf(p, ref)
	if pic.img != nil {
		e := ui.Image(c, pic.img).Fit(ui.Cover)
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
