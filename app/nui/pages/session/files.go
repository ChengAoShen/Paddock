package session

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// picture is an image read from the source, decoded once (bitmap or SVG).
type picture struct {
	look  *ui.Signal[picLook]
	size  int64     // bytes it holds once read (pixels, and data kept)
	shown int       // the views showing it
	used  time.Time // when a view last let go of it
}

// picCache keeps the pictures shown, by key, up to max bytes, the least
// recently shown let go first. It was a map kept for the process: every
// image a conversation ever showed stayed decoded at full size. A picture
// on screen is never let go (it would be read again at once), so the cache
// can pass max while that many show.
type picCache struct {
	m     map[string]*picture
	bytes int64
	max   int64
}

// picMax bounds the decoded pictures: on a desktop about ten images shown
// in conversations (1120 px, ~3 MB each) and their thumbnails, inside the
// app's 100 MB; on a phone half that, under the 64 MB its memory limit
// starts from (app/memlimit.go).
const (
	picMax      = 32 << 20
	picMaxPhone = 16 << 20
	// thumbSide is the most a thumbnail (shown at most 240 points wide) is
	// decoded to on either side: twice that for a Retina screen.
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

// pictureOf is a ref's picture, whole, followed; thumbOf decoded no larger
// than thumbSide; inlineOf no larger than inlineSide, for an image shown in
// the conversation (at most 560 by 360 points). Each is made in the
// component that shows it, which keeps it from being let go.
func pictureOf(p *nui.Page, ref string) func() picLook { return readPicture(p, ref, ref, 0) }

func thumbOf(p *nui.Page, ref string) func() picLook {
	return readPicture(p, thumbRef(ref), ref, thumbSide)
}

func inlineOf(p *nui.Page, ref string) func() picLook {
	return readPicture(p, ref+"#inline", ref, inlineSide)
}

func readPicture(p *nui.Page, key, ref string, side int) func() picLook {
	// A deliverable keeps its id as the agent writes it again: its version
	// is in the key, or the conversation kept showing the first picture
	// while the Deliverables page showed the latest.
	version := nui.Pick(p, func(w *client.Workspace) string {
		if id, ok := strings.CutPrefix(ref, "dlv:"); ok && w != nil {
			for _, d := range w.Deliverables {
				if d.ID == id {
					return "@v" + strconv.Itoa(d.Version)
				}
			}
		}
		return ""
	})
	pc := picturesOf(p.App)
	cur := pc.show(p.App, key+ui.Untrack(version.Get), ref, side)
	now := ui.NewSignal(cur)
	ui.Watch(version.Get, func(v, was string) {
		if pic := pc.show(p.App, key+v, ref, side); pic != cur {
			pc.hide(cur)
			cur = pic
			now.Set(pic)
		} else {
			pic.shown--
		}
	})
	ui.OnCleanup(func() { pc.hide(cur) })
	return func() picLook { return now.Get().look.Get() }
}

// picView shows a ref's thumbnail at a size (cover), a well while it loads.
// Its sizes are at most 240 points: thumbSide is enough.
func picView(p *nui.Page, ref string, w, h float32) {
	ui.DynamicOn(thumbOf(p, ref), func(pic picLook) {
		if pic.img == nil {
			picPlace(pic, w, h)
			return
		}
		ui.Image(func() ui.ImageSource { return pic.img }).Fit(ui.Cover).Style(s.Width(w), s.Height(h))
	})
}

// picLook is what a picture is now: read, on its way, or not to be read.
type picLook struct {
	img     ui.ImageSource
	loading bool
}

// read puts what was read of a picture in place, and lets the least
// recently shown others go while over max.
func (pc *picCache) read(pic *picture, img ui.ImageSource, size int64) {
	pic.size = size
	pic.look.Set(picLook{img: img})
	pc.bytes += size
	pc.trim()
}

func (pc *picCache) trim() {
	for pc.bytes > pc.max {
		var oldK string
		var old *picture
		for k, x := range pc.m {
			if x.shown > 0 || x.look.Peek().loading {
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

func (pc *picCache) hide(pic *picture) {
	pic.shown--
	pic.used = time.Now()
	pc.trim()
}

// show is the picture of key, read (ref, at most side a side) the first
// time.
func (pc *picCache) show(a *nui.App, key, ref string, side int) *picture {
	if pic := pc.m[key]; pic != nil {
		pic.shown++
		return pic
	}
	// Written as the component that shows it is made (a data URL's): the
	// App's own, not the component's.
	pic := &picture{look: ui.NewSignal(picLook{loading: true}).OwnedWrite(), shown: 1, used: time.Now()}
	pc.m[key] = pic
	if strings.HasPrefix(ref, "data:") {
		var img ui.ImageSource
		var size int64
		if _, data, ok := strings.Cut(ref, ","); ok {
			if b, err := base64.StdEncoding.DecodeString(data); err == nil {
				img, size, _ = nui.DecodePicture(b, side)
			}
		}
		pc.read(pic, img, size+int64(len(key))) // the key holds the data URL
		return pic
	}
	src := a.Backend().Source()
	nui.Async(func() {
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
			img, size, _ = nui.DecodePicture(b, side)
		}
		a.Update(func() { pc.read(pic, img, size) })
	})
	return pic
}

// picPlace is a picture's place while it is read, or when it cannot be.
func picPlace(pic picLook, w, h float32) {
	k := nui.Tok()
	ui.Box().Style(s.Width(w), s.Height(h), s.Background(k.Well), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if pic.loading {
			ui.Spinner().Style(s.Width(14), s.Height(14))
		} else {
			nui.Icon("image", 20).Style(s.TextColor(k.Text3))
		}
	})
}
