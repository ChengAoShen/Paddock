package browser

import (
	"cmp"
	"context"
	"runtime"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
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

// viewer is a tab open in the viewer, as long as its view lasts.
type viewer struct {
	p   *page
	tab tab
	ctx context.Context

	img   *ui.Signal[ui.ImageSource]
	size  *ui.Signal[[2]float64] // the tab's in CSS pixels
	err   *ui.Signal[string]
	shown func() float32 // the picture's width on screen

	mu      sync.Mutex
	pending []client.BrowserInput
	sending bool
}

// watch asks for the tab's picture again and again, until stop.
func (v *viewer) watch() (stop func()) {
	c, a := ui.Current(), v.p.App
	ctx, cancel := context.WithCancel(v.ctx)
	tag, wait := "", func() {}
	var next func()
	next = func() {
		have := tag
		a.Background(func() {
			one, end := context.WithTimeout(ctx, 15*time.Second)
			f, err := v.p.hb.BrowserFrame(one, v.tab.id, have)
			end()
			if ctx.Err() != nil {
				return
			}
			var img ui.ImageSource
			if err == nil && f.JPEG != nil {
				img, _, err = nui.DecodePicture(f.JPEG, 0)
			}
			a.Update(func() {
				if ctx.Err() != nil {
					return
				}
				wait = c.After(framePause, next)
				if err != nil {
					v.err.Set(nui.ErrText(err))
					return
				}
				v.err.Set("")
				tag = f.Tag
				if f.Width > 0 && f.Height > 0 {
					v.size.Set([2]float64{f.Width, f.Height})
				}
				if img != nil {
					v.img.Set(img)
				}
			})
		})
	}
	next()
	return func() { cancel(); wait() }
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
	v.p.App.Background(func() {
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
			_ = v.p.hb.BrowserInput(ctx, v.tab.id, batch) // a tab that is gone shows in the next picture's error
			cancel()
		}
	})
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

// at is a place of the picture in the tab's CSS pixels, with the keys held;
// ok when it is on the page.
func (v *viewer) at(x, y float32, mods ui.Modifiers) (e client.BrowserInput, scale float64, ok bool) {
	size, shown := v.size.Peek(), v.shown()
	if size[0] <= 0 || shown <= 0 {
		return e, 0, false
	}
	scale = size[0] / float64(shown)
	e = held(mods)
	e.X, e.Y = float64(x)*scale, float64(y)*scale
	return e, scale, e.X >= 0 && e.Y >= 0 && e.X <= size[0] && e.Y <= size[1]
}

func held(mods ui.Modifiers) client.BrowserInput {
	return client.BrowserInput{Shift: mods&ui.Shift != 0, Ctrl: mods&ui.Ctrl != 0, Alt: mods&ui.Alt != 0, Meta: mods&ui.Super != 0}
}

// pointer sends a click on its release, where it ends.
func (v *viewer) pointer(ev ui.PointerEvent) {
	if ev.Kind != ui.PointerRelease {
		return
	}
	if e, _, ok := v.at(ev.X, ev.Y, ev.Mods); ok {
		e.Type, e.Clicks = "click", max(ev.Clicks, 1)
		e.Button = [...]string{"left", "right", "middle"}[min(max(ev.Button, 0), 2)]
		v.send(e)
	}
}

func (v *viewer) wheel(ev ui.ScrollEvent) bool {
	e, scale, ok := v.at(ev.X, ev.Y, ev.Mods)
	if ok {
		e.Type, e.DX, e.DY = "wheel", float64(ev.DX)*scale, float64(ev.DY)*scale
		v.send(e)
	}
	return ok
}

// key sends the keys the page takes by name, and reports whether it did: a
// key that types is left to its text (InsertText), and paste to the paste
// command.
func (v *viewer) key(ev ui.KeyEvent) bool {
	e := held(ev.Mods)
	name, named := keyNames[ev.Key]
	letter, isLetter := letters[ev.Key]
	switch {
	case named:
		e.Key = name
	case ev.Key == ui.KeySpace && (e.Ctrl || e.Meta || e.Alt):
		e.Key = " "
	case isLetter && letter != "v" && (e.Ctrl || e.Meta):
		e.Key = letter
	default:
		return false
	}
	e.Type = "key"
	v.send(e)
	return true
}

// typing is the picture as a text editor: what is typed, composed or
// pasted is typed into the page. It keeps none of it.
type typing struct {
	v    *viewer
	c    *ui.Context
	rect func() ui.Rect
}

func (t typing) InsertText(text string, _ bool, _, _ int) {
	if text != "" {
		t.v.send(client.BrowserInput{Type: "text", Text: text})
	}
}
func (typing) Compose(string, int, bool, int, int) {}
func (typing) EndComposition()                     {}
func (t typing) TextInputState() ui.TextInputState {
	r := t.rect()
	return ui.TextInputState{Caret: ui.Rect{X: r.X, Y: r.Y + r.H, W: 1, H: 1}}
}

// Command takes the Edit menu's Paste, as from a password manager; the
// page's own shortcuts it knows go as keys.
func (t typing) Command(name string, run bool) bool {
	key := map[string]string{"selectAll": "a", "copy": "c", "cut": "x", "undo": "z"}[name]
	switch {
	case name == "paste" || name == "pasteAndMatchStyle":
		if run {
			t.InsertText(t.c.Clipboard().Text(), false, 0, 0)
		}
		return true
	case key != "":
		if run {
			mac := runtime.GOOS == "darwin"
			t.v.send(client.BrowserInput{Type: "key", Key: key, Meta: mac, Ctrl: !mac})
		}
		return true
	}
	return false
}

func (p *page) viewer(t tab) {
	k := nui.Tok()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	v := &viewer{p: p, tab: t, ctx: ctx, img: ui.NewSignalFunc[ui.ImageSource](nil, nil), size: ui.NewSignal([2]float64{}), err: ui.NewSignal("")}
	shown, hidden := nui.ViewShown(), ui.Current().WindowHidden()
	ui.Watch(func() bool { return p.Route.Active() && !hidden.Get() && shown() }, func(on, _ bool) {
		if on {
			ui.OnCleanup(v.watch())
		}
	})
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Margin(4, 0, 10, 0)).Children(func() {
		nui.Btn(nui.T("All tabs"), "chevron.left", nui.BtnDefault, nui.BtnSm).OnClick(func() {
			p.view.Set(tab{})
			p.App.Reload(statusKey)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(cmp.Or(t.title, t.url)).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
			nui.Faint(t.url).Style(s.SingleLine(true))
		})
		// Keys a page may need that the window or the system keeps.
		for _, key := range [][2]string{{"Tab", "Tab"}, {"Escape", "Esc"}, {"Enter", "Enter"}} {
			nui.Btn(key[1], "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Press {0} in the page", key[1])).OnClick(func() {
				v.send(client.BrowserInput{Type: "key", Key: key[0]})
			})
		}
	})
	nui.Faint(func() string { return nui.T("A tab on {0}. Click and type here as in the page.", p.hub()) }).Style(s.Margin(0, 0, 10, 0))
	ui.Show(func() bool { return v.err.Get() != "" }, func() { nui.ErrorText(v.err).Style(s.Margin(0, 0, 10, 0)) })
	// At the tab's size, or the page's width when that is narrower.
	room := ui.Column().Style(s.MinWidth(0))
	width := p.Room(room, 0)
	v.shown = func() float32 {
		w := float32(v.size.Get()[0])
		if r := width(); r > 0 {
			w = min(w, r)
		}
		return w
	}
	room.Children(func() {
		ui.Show(func() bool { return v.img.Get() != nil && v.shown() > 0 }, func() {
			var pic ui.Element
			pic = ui.Box().Ref(&pic).Style(s.Width(v.shown), s.Height(func() float32 { z := v.size.Get(); return v.shown() * float32(z[1]/z[0]) }),
				s.Radius(nui.RCard), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(k.Hairline), s.Cursor(s.CursorDefault)).
				Label(func() string { return nui.T("The tab, shown from {0}", p.hub()) })
			// Focused with a click: the keys go to the page then.
			pic.TextClient(typing{v, ui.Current(), pic.Bounds}).OnPointer(v.pointer).OnScroll(v.wheel).OnKey(v.key).Children(func() {
				ui.Image(v.img).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}, func() {
			ui.Show(func() bool { return v.err.Get() == "" }, func() { nui.Loading() })
		})
	})
}
