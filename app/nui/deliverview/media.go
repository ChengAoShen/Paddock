package deliverview

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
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
func mediaBody(p *nui.Page, d client.Deliverable) {
	wv, ok := p.App.Backend().(nui.WebViews)
	urls, ok2 := p.App.Backend().(nui.MediaURLs)
	if !ok || !ok2 || p.Phone {
		fileCard(p, d, nui.T("Plays in the system's player"))
		return
	}
	webView(wv, urls.MediaURL("dlv:"+d.ID, mediaKind(d)), false)
}

// webView shows url in a web view of the window, closed as the viewer goes.
func webView(wv nui.WebViews, url string, untrusted bool) {
	v, err := wv.NewWebView(url, untrusted)
	if err != nil || v == nil {
		notLoaded(func() string {
			if err == nil {
				return "?"
			}
			return nui.ErrText(err)
		})
		return
	}
	ui.OnCleanup(func() { v.Close() })
	ui.WebView(v).Style(s.Grow(1))
}

// binaryBody is a file that is not text: its size, Save and Open.
func binaryBody(p *nui.Page, d client.Deliverable) {
	fileCard(p, d, nui.T("This file can't be previewed"))
}

// said is the viewer's page for what it does not draw: a title, a line and
// what to do.
func said(title, line string, more func()) {
	nui.Empty(title, func() {
		ui.Text(line).Style(s.TextColor(nui.Tok().Text2), s.TextAlign(s.Center), s.MaxWidth(360))
		if more != nil {
			more()
		}
	}).Style(s.Grow(1), s.Justify(s.Center))
}

// fileCard is a file's name and size with Save and Open (the system's
// app for it).
func fileCard(p *nui.Page, d client.Deliverable, title string) {
	line := saveName(d)
	if d.Size > 0 {
		line += " · " + nui.Bytes(d.Size)
	}
	st := pageStateOf(p.App)
	progress := func() string { return st.opening.Get()[d.ID] }
	said(title, line, func() {
		nui.ShownLine(progress, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.TextAlign(s.Center), s.MaxWidth(360))
		ui.Row().Style(s.Gap(8)).Children(func() {
			if lf, ok := p.App.Backend().(nui.LocalFiles); ok {
				nui.Btn(nui.T("Open"), "", nui.BtnPrimary, nui.BtnSm).Disabled(func() bool { return progress() != "" }).OnClick(func() { openLocal(p, lf, d) })
			}
			saveButton(p, d)
		})
	})
}

// saveButton saves a deliverable where the person chooses, where the app
// can.
func saveButton(p *nui.Page, d client.Deliverable) {
	if saver, ok := p.App.Backend().(nui.FileSaver); ok {
		nui.Btn(nui.T("Save"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { download(p, saver, d) })
	}
}

// openLocal streams d to a temporary file and opens it with the system's
// app for it.
func openLocal(p *nui.Page, lf nui.LocalFiles, d client.Deliverable) {
	st, src := pageStateOf(p.App), p.App.Backend().Source()
	put(st.opening, d.ID, nui.T("Downloading…"))
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), streamTimeout)
		path, err := client.FetchToTemp(ctx, src, client.DeliverableRef(d), d.ID+"-v"+strconv.Itoa(d.Version), saveName(d))
		cancel()
		if err == nil {
			err = lf.OpenPath(path)
		}
		p.App.Update(func() {
			if pageStateOf(p.App) != st {
				return // another source by now
			}
			put(st.opening, d.ID, "")
			if err != nil {
				p.App.Toast(nui.ErrText(err))
			}
		})
	}()
}
