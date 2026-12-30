// Package deliverview shows a deliverable: the viewer (images, markdown,
// code, diffs, PDFs in a web view, web pages in the browser), its menu,
// renaming, sharing and annotations. The Deliverables page lists them and
// shows one here beside the list; a conversation shows one in its side
// panel and annotates its changes with the same parts. It is not a page:
// pages import it, and it imports none.
package deliverview

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The viewer: a head with the file's name, path, version and size, Save
// and close, over the file's body: an image, markdown, code or a diff
// drawn natively, a PDF in a web view of the window (desktop). A web page
// opens in the browser on the desktop.

var mdOpts markdown.Options

func init() { nui.SidewaysCode(&mdOpts) }

// InBrowserKind: d is a link or a web page, which the browser can show.
func InBrowserKind(d client.Deliverable) bool { return isURL(d) || d.Kind == "html" }

// Viewer shows deliverable id, made anew for another id by the page
// showing it. onClose is what its ✕ does (nil: no ✕), more builds buttons
// before Save (nil: none).
func Viewer(p *nui.Page, id string, onClose func(), more func(now func() client.Deliverable)) {
	k := nui.Tok()
	st := pageStateOf(p.App)
	var last client.Deliverable // its last known, once it left the list
	it := nui.PickList(p, func(w *client.Workspace) client.Deliverable {
		if d, ok := find(w, id); ok {
			last = d
		}
		d := last
		if v := st.version.Get()[id]; v > 0 && v < d.Latest {
			d.Version = v // an older version, chosen in the head
		}
		return d
	})
	// What the body shows of it: another version or kind makes it anew.
	type shown struct {
		version                          int
		size                             int64
		kind, mime, title, path, session string
	}
	of := func(d client.Deliverable) shown {
		return shown{d.Version, d.Size, d.Kind, d.Mime, d.Title, d.Path, d.SessionID}
	}
	ui.Row().Style(s.Padding(10, 10, 10, 14), s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(func() [2]string { d := it.Get(); return [2]string{d.Icon, d.Agent} }, func(by [2]string) { nui.Logo(by[0], by[1], 18) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(func() string { return Title(it.Get()) }).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
			nui.Faint(func() string {
				d := it.Get()
				line := "v" + strconv.Itoa(d.Version) + " · " + nui.Bytes(d.Size)
				if d.Path != "" {
					line = d.Path + " · " + line
				}
				return line
			}).Style(s.Font(nui.Mono), s.SingleLine(true)).Tooltip(func() string { return it.Get().Path })
		})
		if more != nil {
			more(it.Get)
		}
		moreButton(p, it.Get)
		ui.Show(func() bool { return it.Get().Kind != "url" }, func() {
			if saver, ok := p.App.Backend().(nui.FileSaver); ok {
				nui.Btn(nui.T("Save"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { download(p, saver, it.Get()) })
			}
		})
		if onClose != nil {
			nui.IconBtn("xmark", nui.T("Close"), 12).OnClick(onClose)
		}
	})
	// Under the buttons, not beside them: in a narrow panel they covered it.
	ui.Show(func() bool { d := it.Get(); return len(d.Versions) > 1 || d.EventID != "" }, func() {
		ui.Row().Style(s.Padding(0, 14, 8, 30), s.Gap(8), s.Align(s.Center), s.NoShrink(true), s.MinWidth(0)).Children(func() {
			versionPick(p, it.Get)
			EventTag(p, func() string { return it.Get().EventID })
		})
	})
	ui.Show(func() bool { return it.Get().Missing }, func() {
		// The file is gone from disk; the Hub kept a copy of each version.
		kit.Fill(ui.Text(nui.T("The original file is gone; this is the saved copy.")), k.OrangeBG).
			Style(s.FontSize(nui.FSSm), s.TextColor(k.OrangeFG), s.Padding(6, 14), s.NoShrink(true))
	})
	paper := func() bool { k := it.Get().Kind; return k == "markdown" || k == "code" }
	b := kit.Fill(ui.Column(), k.Well).Style(s.Grow(1), s.MinHeight(0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(k.Hairline), s.When(paper, s.Background(k.FrostBG)))
	if p.Phone {
		b.Style(s.Radius(nui.RTile), s.Overflow(s.Clip))
	}
	b.Children(func() {
		ui.DynamicOn(func() shown { return of(it.Get()) }, func(shown) { body(p, it.Peek()) })
	})
}

func body(p *nui.Page, d client.Deliverable) {
	if isMedia(d) {
		mediaBody(p, d)
		return
	}
	switch d.Kind {
	case "url":
		linkBody(p, d)
	case "html":
		// shown in the app, as a PDF is; the browser only where the
		// app has no web view
		if _, ok := p.App.Backend().(nui.WebViews); ok || !desktop(p) {
			webBody(p, d)
		} else {
			said(nui.T("Web page"), nui.T("Web pages open in the browser."), func() { browserButton(p, d) })
		}
	case "pdf":
		webBody(p, d)
	case "image":
		imageBody(p, d)
	default:
		textBody(p, d)
	}
}

func browserButton(p *nui.Page, d client.Deliverable) {
	nui.Btn(nui.T("Open in browser"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { OpenInBrowser(p, d) })
}

// linkBody is a presented link: the Hub keeps no copy of the page, so it
// is opened in the browser.
func linkBody(p *nui.Page, d client.Deliverable) {
	said(nui.T("This is a link"), nui.T("Paddock keeps no copy of a web page. Open it in the browser."), func() {
		if isURL(d) {
			browserButton(p, d)
		}
	})
}

func imageBody(p *nui.Page, d client.Deliverable) {
	k := nui.Tok()
	loaded(Thumb(p, d, 0), func(img ui.ImageSource) {
		nui.Scroll().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Padding(16, 16-nui.ScrollGutter, 16, 16), s.Align(s.Center)).Children(func() {
				// A click opens the viewer over the images the filters show.
				frame := ui.ButtonBase().Style(s.Radius(8), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(k.Hairline), s.MaxWidth(s.Percent(100)))
				frame.Label(nui.T("Open larger")).Tooltip(nui.T("Open larger")).Children(func() {
					// As wide as the picture where there is room, its height
					// following. The ratio is the frame's: a ui.Image with an
					// AspectRatio keeps its own height when it gets narrower
					// (mygo 1.0.0-beta.14).
					ui.Image(func() ui.ImageSource { return img }).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
					if w, h := ui.ImageSize(img); w > 0 && h > 0 {
						frame.Style(s.Width(w), s.AspectRatio(w/h))
					}
				}).OnClick(func() { pageStateOf(p.App).viewer.Show("dlv:" + d.ID) })
			})
		})
	})
}

func textBody(p *nui.Page, d client.Deliverable) {
	if d.Size > previewMax {
		binaryBody(p, d)
		return
	}
	loaded(file(p, d), func(b []byte) {
		if !isText(b) {
			// a video, an archive, a database: never drawn as text
			binaryBody(p, d)
			return
		}
		text := string(b)
		switch d.Kind {
		case "markdown":
			nui.Scroll().Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Padding(20, 28), s.MaxWidth(760), s.Margin(0, s.AutoMargin)).Children(func() {
					markdown.View(text, &mdOpts)
				})
			})
		case "diff":
			diffBody(p, d, text)
		default:
			codeView(p, text, d.Path)
		}
	})
}

func diffBody(p *nui.Page, d client.Deliverable, text string) {
	key := "deliverable:" + d.ID
	ui.Column().Style(s.Padding(6, 14)).Children(func() { AnnotationBar(p, key, d.SessionID, true) })
	files, err := editor.ParsePatch(text)
	if err != nil || len(files) == 0 {
		codeView(p, text, "x.diff")
		return
	}
	nui.Scroll().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(14, 14-nui.ScrollGutter, 14, 14), s.Gap(14)).Children(func() {
			AnnotationPanel(p, key, text, d.Path)
			for _, f := range files {
				st := &editor.DiffState{Layout: editor.DiffUnified, FitContent: true}
				st.SetPatch(f)
				ui.Column().Style(s.Radius(nui.RTile), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(nui.Tok().Hairline)).Children(func() {
					editor.DiffView(st).Style(s.Width(s.Fill))
				})
			}
		})
	})
}

func codeView(p *nui.Page, text, name string) {
	buf := editor.NewBuffer(strings.TrimSuffix(text, "\n"))
	buf.SetLanguage(editor.LanguageForText(name, text))
	e := editor.View(&editor.State{Buffer: buf, ReadOnly: true}).Style(s.Width(s.Fill))
	if p.Phone {
		e.Style(s.Height(560))
	} else {
		e.Style(s.Grow(1))
	}
}

// webBody shows a PDF or an agent's HTML in a web view of the window: the
// HTML untrusted (it calls nothing of the app). Without web views (the
// browser build, phones) it says to open it in the app.
func webBody(p *nui.Page, d client.Deliverable) {
	wv, ok := p.App.Backend().(nui.WebViews)
	urls, ok2 := p.App.Backend().(nui.FileURLs)
	switch {
	case ok && ok2:
		webView(wv, urls.FileURL("dlv:"+d.ID), d.Kind == "html")
	case p.Phone:
		said(nui.T("Not shown on the phone"), nui.T("Open prototypes and PDFs in Paddock on the Hub's machine, or save the file."), nil)
	default:
		said(nui.T("Open in the app"), nui.T("Open prototypes and PDFs in the desktop app"), nil)
	}
}

// versionPick chooses which version of a deliverable shows, when it has
// more than one: the Hub keeps a copy of each, the newest first in the
// list. An older one is said so, with a way back to the latest.
func versionPick(p *nui.Page, now func() client.Deliverable) {
	chosen := pageStateOf(p.App).version
	options := func() []nui.Option {
		d := now()
		var opts []nui.Option
		for i := len(d.Versions) - 1; i >= 0; i-- {
			v := d.Versions[i]
			label := "v" + strconv.Itoa(v.N)
			if v.N == d.Latest {
				label += " · " + nui.T("latest")
			}
			if !v.Time.IsZero() {
				label += " · " + nui.AgoText(v.Time)
			}
			opts = append(opts, nui.Option{Value: strconv.Itoa(v.N), Label: label})
		}
		return opts
	}
	ui.Show(func() bool { d := now(); return len(d.Versions) > 1 && d.Latest > 0 }, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			nui.Dropdown(func() string { return strconv.Itoa(now().Version) }, options, nui.DropdownOpts{}, func(v string) {
				n, _ := strconv.Atoi(v)
				if n >= now().Latest {
					n = 0
				}
				put(chosen, now().ID, n)
			}).Tooltip(nui.T("Earlier versions"))
			ui.Show(func() bool { d := now(); return d.Version < d.Latest }, func() {
				nui.Faint(nui.T("An earlier version"))
				nui.Btn(nui.T("Back to the latest"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() { put(chosen, now().ID, 0) })
			})
		})
	})
}
