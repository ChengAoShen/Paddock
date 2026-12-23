package deliverview

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
)

// The viewer: a head with the file's name, path, version and size, Save
// and close, over the file's body: an image, markdown, code or a diff
// drawn natively, a PDF in a web view of the window (desktop). A web page
// opens in the browser on the desktop.

var (
	mdOpts markdown.Options
	// by deliverable id and version
	// by deliverable id and version
)

func init() { nui.SidewaysCode(&mdOpts) }

func viewer(c *ui.Context, p *nui.Page, d client.Deliverable, inset bool) {
	var closeFn func()
	if inset {
		closeFn = func() { p.Replace("/deliverables") }
	}
	view1(c, p, d, closeFn, nil)
}

// Panel is a deliverable's viewer for a pane of another page (the
// conversation's side panel): the same head and body, with more's buttons
// before Save and onClose's ✕ at the end.
func Panel(c *ui.Context, p *nui.Page, d client.Deliverable, onClose, more func()) {
	shareDialog(c, p, d.ID)
	view1(c, p, d, onClose, more)
}

// OpenInBrowser opens a link or a web page of d in the browser.
func OpenInBrowser(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable) {
	openInBrowser(c, p, w, d)
}

// InBrowserKind: d is a link or a web page, which the browser can show.
func InBrowserKind(d client.Deliverable) bool { return isURL(d) || d.Kind == "html" }

func view1(c *ui.Context, p *nui.Page, d client.Deliverable, onClose, more func()) {
	k := nui.Tok(c)
	st := pageStateOf(p.App)
	if v := st.version[d.ID]; v > 0 && v < d.Latest {
		d.Version = v // an older version, chosen in the head
	}
	ui.Row(c).Padding(10, 10, 10, 14).Gap(10).Shrink(0).Children(func() {
		nui.Logo(c, d.Icon, d.Agent, 18)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title(d)).FontWeight(600).TextColor(k.Text).SingleLine()
			line := "v" + itoa(d.Version) + " · " + nui.Bytes(d.Size)
			if d.Path != "" {
				line = d.Path + " · " + line
			}
			nui.Faint(c, line).Font(nui.Mono).SingleLine().Tooltip(d.Path)
			versionPick(c, p, d)
			ui.Row(c).Children(func() { deadlineTag(c, p.Workspace(), d) })
		})
		if more != nil {
			more()
		}
		if p.Workspace() != nil {
			moreButton(c, p, d)
		}
		if saver, ok := p.App.Backend().(nui.FileSaver); ok && d.Kind != "url" {
			if nui.Btn(c, nui.T("Save"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				download(p, saver, d)
			}
		}
		if onClose != nil {
			if nui.IconBtn(c, "xmark", nui.T("Close"), 12).Clicked() {
				onClose()
			}
		}
	})
	if d.Missing {
		// The file is gone from disk; the Hub kept a copy of each version.
		ui.Text(c, nui.T("The original file is gone; this is the saved copy.")).FontSize(nui.FSSm).TextColor(k.OrangeFG).
			Padding(6, 14).Background(k.OrangeBG).Shrink(0).Wrap()
	}
	body := ui.Column(c).Grow(1).MinHeight(0).Background(k.Well).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline)
	if d.Kind == "markdown" || d.Kind == "code" {
		body.Background(k.FrostBG)
	}
	if p.Phone {
		body.Radius(nui.RTile).Clip()
	}
	body.Children(func() {
		if isMedia(d) {
			mediaBody(c, p, d)
			return
		}
		switch d.Kind {
		case "url":
			linkBody(c, d)
		case "html":
			// shown in the app, as a PDF is; the browser only where the
			// app has no web view
			if _, ok := p.App.Backend().(nui.WebViews); ok || !desktop(p) {
				webBody(c, p, d)
			} else {
				pageBody(c, p, d)
			}
		case "pdf":
			webBody(c, p, d)
		case "image":
			imageBody(c, p, d)
		default:
			textBody(c, p, d)
		}
	})
}

// linkBody is a presented link: the Hub keeps no copy of the page, so it
// is opened in the browser.
func linkBody(c *ui.Context, d client.Deliverable) {
	k := nui.Tok(c)
	nui.Empty(c, nui.T("This is a link"), func() {
		ui.Text(c, nui.T("Paddock keeps no copy of a web page. Open it in the browser.")).
			TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(360)
		if strings.HasPrefix(d.Path, "http://") || strings.HasPrefix(d.Path, "https://") {
			if nui.Btn(c, nui.T("Open in browser"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				c.OpenURL(d.Path)
			}
		}
	}).Grow(1).Justify(ui.Center)
}

// pageBody is an agent's web page on the desktop: opened in the browser,
// not drawn in the app.
func pageBody(c *ui.Context, p *nui.Page, d client.Deliverable) {
	k := nui.Tok(c)
	nui.Empty(c, nui.T("Web page"), func() {
		ui.Text(c, nui.T("Web pages open in the browser.")).TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(360)
		if nui.Btn(c, nui.T("Open in browser"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			if w := p.Workspace(); w != nil {
				openInBrowser(c, p, w, d)
			}
		}
	}).Grow(1).Justify(ui.Center)
}

func imageBody(c *ui.Context, p *nui.Page, d client.Deliverable) {
	k := nui.Tok(c)
	img := image(p, d)
	switch {
	case !img.Ready:
		nui.Loading(c)
	case img.Err != nil:
		nui.Empty(c, nui.T("Could not load: {0}", nui.ErrText(img.Err)), nil)
	default:
		nui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(16, 16-nui.ScrollGutter, 16, 16).AlignItems(ui.Center).Children(func() {
				// A click opens the viewer over the images the filters show.
				b := ui.ButtonBase(c).Radius(8).Clip().Border(1, k.Hairline).MaxWidthPercent(100).
					Label(nui.T("Open larger")).Tooltip(nui.T("Open larger"))
				if b.Clicked() {
					pageStateOf(p.App).viewer.Show("dlv:" + d.ID)
				}
				b.Children(func() {
					e := ui.Image(c, img.Value).Fit(ui.Contain).MaxWidthPercent(100)
					if w, h := ui.ImageSize(img.Value); w > 0 && h > 0 {
						e.AspectRatio(w / h).Width(w)
					}
				})
			})
		})
	}
}

func textBody(c *ui.Context, p *nui.Page, d client.Deliverable) {
	k := nui.Tok(c)
	if d.Size > previewMax {
		binaryBody(c, p, d)
		return
	}
	f := file(p, d)
	if !f.Ready {
		nui.Loading(c)
		return
	}
	if f.Err != nil {
		nui.Empty(c, nui.T("Could not load: {0}", nui.ErrText(f.Err)), nil)
		return
	}
	if !isText(f.Value.data) {
		// a video, an archive, a database: never drawn as text
		binaryBody(c, p, d)
		return
	}
	text := string(f.Value.data)
	key := d.ID + ":" + itoa(d.Version)
	phoneH := float32(560)
	switch d.Kind {
	case "markdown":
		s := nui.Scroll(c).Grow(1)
		s.Children(func() {
			ui.Column(c).Padding(20, 28).MaxWidth(760).Margin(0, ui.Auto).Children(func() {
				markdown.View(c, text, &mdOpts)
			})
		})
	case "diff":
		reviewKey := "deliverable:" + d.ID
		ui.Column(c).Padding(6, 14).Children(func() { AnnotationBar(c, p, reviewKey, d.SessionID, true) })
		ds := pageStateOf(p.App).diffs[key]
		if ds == nil {
			ps, err := editor.ParsePatch(text)
			if err != nil || len(ps) == 0 {
				codeView(c, p, key, text, "x.diff", phoneH)
				return
			}
			for _, fp := range ps {
				st := &editor.DiffState{Layout: editor.DiffUnified, FitContent: true}
				st.SetPatch(fp)
				ds = append(ds, st)
			}
			pageStateOf(p.App).diffs[key] = ds
		}
		nui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(14, 14-nui.ScrollGutter, 14, 14).Gap(14).Children(func() {
				AnnotationPanel(c.Key("annotation-lines"), p, reviewKey, text, d.Path)
				for i, st := range ds {
					ui.Column(c.Key(i)).Radius(nui.RTile).Clip().Border(1, k.Hairline).Children(func() {
						editor.DiffView(c, st).FillWidth()
					})
				}
			})
		})
	default:
		codeView(c, p, key, text, d.Path, phoneH)
	}
}

func codeView(c *ui.Context, p *nui.Page, key, text, name string, phoneH float32) {
	st := pageStateOf(p.App).codes[key]
	if st == nil {
		buf := editor.NewBuffer(strings.TrimSuffix(text, "\n"))
		buf.SetLanguage(editor.LanguageForText(name, text))
		st = &editor.State{Buffer: buf, ReadOnly: true}
		pageStateOf(p.App).codes[key] = st
	}
	e := editor.View(c, st).FillWidth()
	if p.Phone {
		e.Height(phoneH)
	} else {
		e.Grow(1)
	}
}

// webBody shows a PDF or an agent's HTML in a web view of the window: the
// HTML untrusted (it calls nothing of the app). Without web views (the
// browser build, phones) it says to open it in the app.
func webBody(c *ui.Context, p *nui.Page, d client.Deliverable) {
	k := nui.Tok(c)
	wv, ok := p.App.Backend().(nui.WebViews)
	urls, ok2 := p.App.Backend().(nui.FileURLs)
	if !ok || !ok2 {
		title, line := nui.T("Open in the app"), nui.T("Open prototypes and PDFs in the desktop app")
		if p.Phone {
			title = nui.T("Not shown on the phone")
			line = nui.T("Open prototypes and PDFs in Paddock on the Hub's machine, or save the file.")
		}
		nui.Empty(c, title, func() {
			ui.Text(c, line).TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(360)
		}).Grow(1).Justify(ui.Center)
		return
	}
	box := ui.Column(c.Key("web:" + d.ID + ":" + itoa(d.Version))).Grow(1).MinHeight(0)
	pn := ui.Local(box, "web", func() pane {
		v, err := wv.NewWebView(urls.FileURL("dlv:"+d.ID), d.Kind == "html")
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

// pane is a web view the viewer made; ui.Local closes it as the viewer
// goes.
type pane struct {
	v   nui.WebPane
	err error
}

func (p *pane) Close() error {
	if p.v != nil {
		return p.v.Close()
	}
	return nil
}

// versionPick chooses which version of d shows, when it has more than one:
// the Hub keeps a copy of each, the newest first in the list. An older one
// is said so, with a way back to the latest.
func versionPick(c *ui.Context, p *nui.Page, d client.Deliverable) {
	if len(d.Versions) < 2 || d.Latest == 0 {
		return
	}
	st := pageStateOf(p.App)
	var opts []nui.Option
	for i := len(d.Versions) - 1; i >= 0; i-- {
		v := d.Versions[i]
		label := "v" + itoa(v.N)
		if v.N == d.Latest {
			label += " · " + nui.T("latest")
		}
		if !v.Time.IsZero() {
			label += " · " + nui.AgoText(v.Time)
		}
		opts = append(opts, nui.Option{Value: itoa(v.N), Label: label})
	}
	cur := itoa(d.Version)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if nui.Dropdown(c.Key("dlv-version"), &cur, opts, nui.DropdownOpts{}).Tooltip(nui.T("Earlier versions")).Changed() {
			n, _ := strconv.Atoi(cur)
			if n >= d.Latest {
				delete(st.version, d.ID)
			} else {
				st.version[d.ID] = n
			}
		}
		if d.Version < d.Latest {
			nui.Faint(c, nui.T("An earlier version"))
			if nui.Btn(c, nui.T("Back to the latest"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				delete(st.version, d.ID)
			}
		}
	})
}
