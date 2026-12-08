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
}

// pictures are the images shown, by ref ("att:<hash>", "dlv:<id>", or a
// data: URL's hash), kept for the process: attachments and deliverables
// don't change under their ref.
var pictures = map[string]*picture{}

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

// pictureOf returns the bitmap of a ref, starting to read it the first
// time (nil until it is read).
func pictureOf(p *nui.Page, ref string) *picture {
	if pic := pictures[ref]; pic != nil {
		return pic
	}
	pic := &picture{loading: true}
	pictures[ref] = pic
	if strings.HasPrefix(ref, "data:") {
		if _, data, ok := strings.Cut(ref, ","); ok {
			if b, err := base64.StdEncoding.DecodeString(data); err == nil {
				pic.bmp, _ = ui.DecodeBitmap(b)
			}
		}
		pic.loading, pic.err = false, pic.bmp == nil
		return pic
	}
	src := p.App.Backend().Source()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, b, err := src.File(ctx, ref)
		cancel()
		var bmp *ui.Bitmap
		if err == nil {
			bmp, err = ui.DecodeBitmap(b)
		}
		p.App.Update(func() {
			pic.loading = false
			pic.bmp, pic.err = bmp, err != nil || bmp == nil
		})
	}()
	return pic
}

// picView shows a ref's picture at a size (cover), a well while it loads.
func picView(c *ui.Context, p *nui.Page, ref string, w, h float32) ui.Element {
	k := nui.Tok(c)
	pic := pictureOf(p, ref)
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
