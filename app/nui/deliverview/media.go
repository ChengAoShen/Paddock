package deliverview

import (
	"bytes"
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Video, audio and files that are not text: played with the web engine's
// own controls on the desktop (the file streamed in ranges, never read
// whole), else streamed to a temporary file the system's app opens. A
// file that is not text is never drawn as text.

// previewMax is the largest file the viewer reads to draw as text.
const previewMax = 8 << 20

// streamTimeout bounds a stream to a temporary file (a large video over
// the relay).
const streamTimeout = 30 * time.Minute

// isText reports whether b can be shown as text: valid UTF-8, no NUL.
func isText(b []byte) bool {
	return utf8.Valid(b) && bytes.IndexByte(b, 0) < 0
}

// isMedia reports whether d is a video or a sound.
func isMedia(d client.Deliverable) bool {
	return d.Kind == "video" || d.Kind == "audio" ||
		strings.HasPrefix(d.Mime, "video/") || strings.HasPrefix(d.Mime, "audio/")
}

// mediaKind is "video" or "audio".
func mediaKind(d client.Deliverable) string {
	if d.Kind == "audio" || strings.HasPrefix(d.Mime, "audio/") {
		return "audio"
	}
	return "video"
}

// mediaBody plays a video or a sound in a web view of the window; where
// there is none (a phone, the web page) it is a card that opens the file
// with the system's player.
func mediaBody(c *ui.Context, p *nui.Page, d client.Deliverable) {
	wv, ok := p.App.Backend().(nui.WebViews)
	urls, ok2 := p.App.Backend().(nui.MediaURLs)
	if !ok || !ok2 || p.Phone {
		fileCard(c, p, d, nui.T("Plays in the system's player"))
		return
	}
	box := ui.Column(c.Key("media:" + d.ID + ":" + itoa(d.Version))).Grow(1).MinHeight(0)
	pn := ui.Local(box, "media", func() pane {
		v, err := wv.NewWebView(urls.MediaURL("dlv:"+d.ID, mediaKind(d)), false)
		return pane{v: v, err: err}
	})
	box.Children(func() {
		if pn.err != nil || pn.v == nil {
			msg := "?"
			if pn.err != nil {
				msg = nui.ErrText(pn.err)
			}
			nui.Empty(c, nui.T("Could not load: {0}", msg), nil)
			return
		}
		ui.WebView(c, pn.v).Grow(1)
	})
}

// binaryBody is a file that is not text: its size, Save and Open.
func binaryBody(c *ui.Context, p *nui.Page, d client.Deliverable) {
	fileCard(c, p, d, nui.T("This file can't be previewed"))
}

// fileCard is a file's name and size with Save and Open (the system's
// app for it).
func fileCard(c *ui.Context, p *nui.Page, d client.Deliverable, title string) {
	k := nui.Tok(c)
	nui.Empty(c, title, func() {
		line := saveName(d)
		if d.Size > 0 {
			line += " · " + nui.Bytes(d.Size)
		}
		ui.Text(c, line).TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(360)
		if msg := pageStateOf(p.App).opening[d.ID]; msg != "" {
			nui.Faint(c, msg).TextAlign(ui.Center).Wrap().MaxWidth(360)
		}
		ui.Row(c).Gap(8).Children(func() {
			if _, ok := p.App.Backend().(nui.LocalFiles); ok {
				if nui.Btn(c, nui.T("Open"), "", nui.BtnPrimary, nui.BtnSm).Disabled(pageStateOf(p.App).opening[d.ID] != "").Clicked() {
					openLocal(p, d)
				}
			}
			if saver, ok := p.App.Backend().(nui.FileSaver); ok {
				if nui.Btn(c, nui.T("Save"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					download(p, saver, d)
				}
			}
		})
	}).Grow(1).Justify(ui.Center)
}

// opening is an open's progress, by deliverable.

// openLocal streams d to a temporary file and opens it with the system's
// app for it.
func openLocal(p *nui.Page, d client.Deliverable) {
	lf, ok := p.App.Backend().(nui.LocalFiles)
	if !ok {
		return
	}
	id, key, name := d.ID, d.ID+"-v"+itoa(d.Version), saveName(d)
	ref := client.DeliverableRef(d)
	st := pageStateOf(p.App)
	st.opening[id] = nui.T("Downloading…")
	src := p.App.Backend().Source()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), streamTimeout)
		path, err := client.FetchToTemp(ctx, src, ref, key, name)
		cancel()
		if err == nil {
			err = lf.OpenPath(path)
		}
		p.App.Update(func() {
			if pageStateOf(p.App) != st {
				return
			}
			delete(st.opening, id)
			if err != nil {
				p.App.Toast(nui.ErrText(err))
			}
		})
	}()
}
