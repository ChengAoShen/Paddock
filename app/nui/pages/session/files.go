package session

import (
	"context"
	"encoding/base64"
	"mime"
	"net/http"
	"os"
	"path/filepath"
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

// ── Attachments of the composer ─────────────────────────────

// maxFile is the largest file a message takes (32 MB), as the web's.
const maxFile = 32 << 20

// attachment is an image or a file in the composer, read and encoded.
type attachment struct {
	name string
	mime string
	size int64
	data string // base64
	bmp  *ui.Bitmap
}

func (a attachment) image() bool { return strings.HasPrefix(a.mime, "image/") }

// mimeOf is a file's type by its name, else by its bytes.
func mimeOf(name string, b []byte) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); m != "" {
		m, _, _ = strings.Cut(m, ";")
		return m
	}
	return http.DetectContentType(b)
}

// newAttachment makes an attachment of bytes.
func newAttachment(name string, b []byte) attachment {
	at := attachment{name: name, mime: mimeOf(name, b), size: int64(len(b)), data: base64.StdEncoding.EncodeToString(b)}
	if at.image() {
		at.bmp, _ = ui.DecodeBitmap(b)
	}
	return at
}

// readFiles reads files dropped or picked off the main thread, then adds
// them to the composer; a file over 32 MB is left out, and said.
func readFiles(p *nui.Page, st *state, paths []string) {
	if len(paths) == 0 {
		return
	}
	add := func(ats []attachment, big string) {
		for _, at := range ats {
			st.comp.add(at)
		}
		if big != "" {
			p.App.Toast(nui.T("{0} is larger than 32 MB.", big))
		}
	}
	read := func() ([]attachment, string) {
		var ats []attachment
		big := ""
		for _, path := range paths {
			fi, err := os.Stat(path)
			if err != nil || fi.IsDir() {
				continue
			}
			if fi.Size() > maxFile {
				big = filepath.Base(path)
				continue
			}
			b, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			ats = append(ats, newAttachment(filepath.Base(path), b))
		}
		return ats, big
	}
	if syncReads {
		add(read())
		return
	}
	go func() {
		ats, big := read()
		p.App.Update(func() { add(ats, big) })
	}()
}

// syncReads reads files on the caller's goroutine (view tests).
var syncReads bool
