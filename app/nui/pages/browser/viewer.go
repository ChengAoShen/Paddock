package browser

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The viewer of one tab of the Hub's browser: its picture, asked for a
// few times a second while the viewer shows, at the tab's size (smaller
// when the window is narrower), with the clicks, the wheel and the keys
// over it sent to the tab. It is how a site is signed in to in the
// browser of a machine nobody sits at. Only pictures come here and only
// input goes there: what is typed is typed into the page on the Hub, and
// the logins stay in its profile. The Hub serves it to devices with full
// permission.

// framePause is the wait between two pictures: three a second.
const framePause = 320 * time.Millisecond

// viewer is a tab open in the viewer.
type viewer struct {
	tab    tab
	hb     client.HubBrowser
	ctx    context.Context
	cancel context.CancelFunc

	// Of the UI thread.
	img    ui.ImageSource
	w, h   float64 // the tab's size in CSS pixels
	shown  float32 // the picture's width on screen, as last built
	err    string
	frames int // pictures shown so far

	seen atomic.Int64 // when the viewer was last built (UnixNano): it stops asking once it is not

	mu      sync.Mutex
	pending []client.BrowserInput
	sending bool
}

func openViewer(p *nui.Page, ps *state, hb client.HubBrowser, t tab) {
	ctx, cancel := context.WithCancel(context.Background())
	v := &viewer{tab: t, hb: hb, ctx: ctx, cancel: cancel}
	v.seen.Store(time.Now().UnixNano())
	ps.view = v
	go v.watch(p.App)
}

func (v *viewer) close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cancel()
	v.pending = nil
}

// watch asks for the tab's picture until the viewer closes or stops
// being shown (the person went to another page).
func (v *viewer) watch(a *nui.App) {
	tag := ""
	for v.ctx.Err() == nil {
		if time.Since(time.Unix(0, v.seen.Load())) > 3*time.Second {
			v.close()
			return
		}
		ctx, cancel := context.WithTimeout(v.ctx, 15*time.Second)
		f, err := v.hb.BrowserFrame(ctx, v.tab.id, tag)
		cancel()
		if v.ctx.Err() != nil {
			return
		}
		var img ui.ImageSource
		if err == nil && f.JPEG != nil {
			img, _, err = nui.DecodePicture(f.JPEG, 0)
		}
		// A frame is built for every answer, the unchanged ones too: that
		// is what tells a viewer still shown from one left behind.
		a.Update(func() {
			if v.ctx.Err() != nil {
				return
			}
			if err != nil {
				v.err = nui.ErrText(err)
				return
			}
			v.err = ""
			if f.Width > 0 && f.Height > 0 {
				v.w, v.h = f.Width, f.Height
			}
			if img != nil {
				v.img = img
				v.frames++
			}
		})
		if err == nil {
			tag = f.Tag
		}
		select {
		case <-v.ctx.Done():
			return
		case <-time.After(framePause):
		}
	}
}

// send queues what the person did and sends it in order, one request at
// a time; the wheel's steps waiting to go are sent as one.
func (v *viewer) send(e client.BrowserInput) {
	v.mu.Lock()
	if v.ctx.Err() != nil {
		v.mu.Unlock()
		return
	}
	if n := len(v.pending); e.Type == "wheel" && n > 0 && v.pending[n-1].Type == "wheel" {
		v.pending[n-1].DX += e.DX
		v.pending[n-1].DY += e.DY
		v.pending[n-1].X, v.pending[n-1].Y = e.X, e.Y
	} else {
		v.pending = append(v.pending, e)
	}
	start := !v.sending
	v.sending = true
	v.mu.Unlock()
	if !start {
		return
	}
	flush := func() {
		for {
			v.mu.Lock()
			batch := v.pending
			v.pending = nil
			if len(batch) == 0 {
				v.sending = false
				v.mu.Unlock()
				return
			}
			v.mu.Unlock()
			ctx, cancel := context.WithTimeout(v.ctx, 20*time.Second)
			_ = v.hb.BrowserInput(ctx, v.tab.id, batch) // a tab that is gone shows in the next picture's error
			cancel()
		}
	}
	if nui.SyncReads {
		flush()
		return
	}
	go flush()
}

// keyNames are the keys sent by name (UI Events' key).
var keyNames = map[ui.Key]string{
	ui.KeyEnter: "Enter", ui.KeyTab: "Tab", ui.KeyBackspace: "Backspace", ui.KeyEscape: "Escape", ui.KeyDelete: "Delete",
	ui.KeyInsert: "Insert", ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
	ui.KeyLeft: "ArrowLeft", ui.KeyRight: "ArrowRight", ui.KeyUp: "ArrowUp", ui.KeyDown: "ArrowDown",
}

// letters are the keys that, with Ctrl or the command key held, are the
// page's shortcuts (select all, copy, undo…).
var letters = map[ui.Key]string{
	ui.KeyA: "a", ui.KeyB: "b", ui.KeyC: "c", ui.KeyD: "d", ui.KeyE: "e", ui.KeyF: "f", ui.KeyG: "g", ui.KeyH: "h", ui.KeyI: "i",
	ui.KeyJ: "j", ui.KeyK: "k", ui.KeyL: "l", ui.KeyM: "m", ui.KeyN: "n", ui.KeyO: "o", ui.KeyP: "p", ui.KeyQ: "q", ui.KeyR: "r",
	ui.KeyS: "s", ui.KeyT: "t", ui.KeyU: "u", ui.KeyV: "v", ui.KeyW: "w", ui.KeyX: "x", ui.KeyY: "y", ui.KeyZ: "z",
}

// input turns what happens over the picture into the tab's input;
// positions go from the picture as shown to the tab's CSS pixels. It
// reports whether the viewer took the event.
func (v *viewer) input(svc ui.Services, ev ui.InputEvent) bool {
	if v.w <= 0 || v.shown <= 0 {
		return false
	}
	scale := v.w / float64(v.shown)
	e := client.BrowserInput{X: float64(ev.X) * scale, Y: float64(ev.Y) * scale,
		Shift: ev.Mods&ui.Shift != 0, Ctrl: ev.Mods&ui.Ctrl != 0, Alt: ev.Mods&ui.Alt != 0, Meta: ev.Mods&ui.Super != 0}
	inside := e.X >= 0 && e.Y >= 0 && e.X <= v.w && e.Y <= v.h
	switch ev.Kind {
	case ui.InputPointerDown:
		return true // the click goes on the release, where it ends
	case ui.InputPointerUp:
		if ev.Canceled || !inside {
			return true
		}
		e.Type, e.Clicks = "click", max(ev.Clicks, 1)
		e.Button = [...]string{"left", "right", "middle"}[min(max(ev.Button, 0), 2)]
	case ui.InputScroll:
		if !inside {
			return false
		}
		e.Type, e.DX, e.DY = "wheel", float64(ev.DX)*scale, float64(ev.DY)*scale
	case ui.InputText:
		if ev.Text == "" {
			return false
		}
		e = client.BrowserInput{Type: "text", Text: ev.Text}
	case ui.InputCommand:
		// Paste, as from a password manager: the clipboard's text is
		// typed into the page.
		if ev.Text != "paste" && ev.Text != "pasteAndMatchStyle" {
			return false
		}
		text := svc.ReadClipboard()
		if text == "" {
			return true
		}
		e = client.BrowserInput{Type: "text", Text: text}
	case ui.InputKeyDown:
		name, named := keyNames[ev.Key]
		letter, isLetter := letters[ev.Key]
		switch {
		case named:
			e.Type, e.Key = "key", name
		case ev.Key == ui.KeySpace && (e.Ctrl || e.Meta || e.Alt):
			e.Type, e.Key = "key", " "
		case isLetter && (e.Ctrl || e.Meta) && letter == "v":
			return false // the paste command brings the text
		case isLetter && (e.Ctrl || e.Meta):
			e.Type, e.Key = "key", letter
		default:
			return false // a key that types: its text follows
		}
		e.X, e.Y = 0, 0
	default:
		return false
	}
	v.send(e)
	return true
}

func viewerView(c *ui.Context, p *nui.Page, ps *state, hb client.HubBrowser, width float32) {
	k := nui.Tok(c)
	v := ps.view
	v.seen.Store(time.Now().UnixNano())
	if v.ctx.Err() != nil {
		// Give the resumed viewer its own request context and input queue.
		openViewer(p, ps, hb, v.tab)
		v = ps.view
	}
	hub := ""
	if w := p.Workspace(); w != nil {
		hub = w.Hub.Name
	}
	title := v.tab.title
	if title == "" {
		title = v.tab.url
	}
	back := func() {
		v.close()
		ps.view = nil
		p.App.Reload(statusKey)
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(4, 0, 10, 0).Children(func() {
		if nui.Btn(c, nui.T("All tabs"), "chevron.left", nui.BtnDefault, nui.BtnSm).Clicked() {
			back()
		}
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, title).FontWeight(600).TextColor(k.Text).SingleLine()
			nui.Faint(c, v.tab.url).SingleLine()
		})
		// Keys a page may need that the window or the system keeps.
		for _, key := range [][2]string{{"Tab", "Tab"}, {"Escape", "Esc"}, {"Enter", "Enter"}} {
			if nui.Btn(c, key[1], "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Press {0} in the page", key[1])).Clicked() {
				v.send(client.BrowserInput{Type: "key", Key: key[0]})
			}
		}
	})
	nui.Faint(c, nui.T("A tab on {0}. Click and type here as in the page.", hub)).Margin(0, 0, 10, 0)
	if v.err != "" {
		nui.ErrorText(c, v.err).Margin(0, 0, 10, 0)
	}
	if v.img == nil {
		if v.err == "" {
			nui.Loading(c)
		}
		return
	}
	// At the tab's size, or the page's width when that is narrower.
	shown := float32(v.w)
	if width > 0 && shown > width {
		shown = width
	}
	if shown <= 0 {
		return
	}
	v.shown = shown
	svc := c.Services()
	pic := ui.Box(c).Width(shown).Height(shown*float32(v.h/v.w)).Radius(nui.RCard).Clip().Border(1, k.Hairline).
		Label(nui.T("The tab, shown from {0}", hub)).Focusable().Cursor(ui.CursorDefault)
	pic.HandleInput(func(ev ui.InputEvent) bool { return v.input(svc, ev) })
	pic.Children(func() {
		ui.Image(c, v.img).Fit(ui.Contain).Grow(1).AlignSelf(ui.Stretch)
	})
	if pic.Pressed() {
		pic.Focus() // keys go to the page once it was clicked
	}
}
