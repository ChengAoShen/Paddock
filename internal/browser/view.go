package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

// The remote viewer of one tab: for signing in to a site in the browser
// of a machine nobody sits at (a Hub on a server), from the app on
// another. The app asks for the tab's picture a few times a second while
// its viewer shows (Viewer.Frame, CDP Page.captureScreenshot) and sends
// the person's clicks, wheel and keys (Viewer.Input, CDP
// Input.dispatchMouseEvent, dispatchKeyEvent and insertText). Nothing
// else leaves the machine: the page's cookies and the profile stay here.

// NoDisplay reports a machine with no screen to show a window on (a
// Linux server without X or Wayland): the browser runs headless there,
// and the remote viewer is the way to use it.
var NoDisplay = func() bool {
	switch runtime.GOOS {
	case "darwin", "windows", "ios", "android", "js":
		return false
	}
	return os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// cdp is a DevTools protocol connection to one tab.
type cdp struct {
	mu   sync.Mutex // one call at a time
	conn *websocket.Conn
	id   int
}

func dialCDP(ctx context.Context, wsURL string) (*cdp, error) {
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(32 << 20)
	return &cdp{conn: conn}, nil
}

func (c *cdp) close() { _ = c.conn.CloseNow() }

// call sends a command and waits for its answer (out may be nil).
func (c *cdp) call(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id++
	id := c.id
	if params == nil {
		params = map[string]any{}
	}
	req, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err := c.conn.Write(ctx, websocket.MessageText, req); err != nil {
		return err
	}
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return err
		}
		var res struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &res) != nil || res.ID != id {
			continue // an event
		}
		if res.Error != nil {
			return fmt.Errorf("%s: %s", method, res.Error.Message)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(res.Result, out)
	}
}

// viewport is the tab's visible part, in CSS pixels.
type viewport struct {
	X      float64 `json:"pageX"`
	Y      float64 `json:"pageY"`
	Width  float64 `json:"clientWidth"`
	Height float64 `json:"clientHeight"`
}

// capture takes the tab's visible part as a JPEG no wider than maxWidth
// CSS pixels (0: as it is), and says how large the tab is.
func (c *cdp) capture(ctx context.Context, maxWidth float64, quality int) ([]byte, viewport, error) {
	var m struct {
		Viewport viewport `json:"cssVisualViewport"`
	}
	if err := c.call(ctx, "Page.getLayoutMetrics", nil, &m); err != nil {
		return nil, viewport{}, err
	}
	params := map[string]any{"format": "jpeg", "quality": quality, "optimizeForSpeed": true}
	if w, h := m.Viewport.Width, m.Viewport.Height; w > 0 && h > 0 {
		scale := 1.0
		if maxWidth > 0 && w > maxWidth {
			scale = maxWidth / w
		}
		params["clip"] = map[string]any{"x": m.Viewport.X, "y": m.Viewport.Y, "width": w, "height": h, "scale": scale}
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := c.call(ctx, "Page.captureScreenshot", params, &shot); err != nil {
		return nil, viewport{}, err
	}
	data, err := base64.StdEncoding.DecodeString(shot.Data)
	return data, m.Viewport, err
}

// Viewer is a tab looked at, and used, from another machine.
type Viewer struct {
	Tab Tab
	c   *cdp
}

// Frame is a picture of the tab: a JPEG, and the tab's size in CSS
// pixels, which the pointer's positions are in (the picture is smaller
// when the tab is very wide).
type Frame struct {
	JPEG          []byte
	Width, Height float64
}

// maxFrameWidth bounds a frame's picture.
const maxFrameWidth = 1600

// View attaches to the tab with id and brings it to the front of its
// window, so that it paints. Close it when the viewer closes.
func (b *Browser) View(ctx context.Context, id string) (*Viewer, error) {
	tabs, err := b.Tabs(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(tabs, func(t Tab) bool { return t.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("no tab %s: it was closed", id)
	}
	t := tabs[i]
	if t.WebSocket == "" {
		return nil, errors.New("browser: the tab is attached to another debugger")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c, err := dialCDP(ctx, t.WebSocket)
	if err != nil {
		return nil, err
	}
	_ = c.call(ctx, "Page.bringToFront", nil, nil)
	return &Viewer{Tab: t, c: c}, nil
}

// Close detaches from the tab.
func (v *Viewer) Close() { v.c.close() }

// Frame takes the tab's picture now.
func (v *Viewer) Frame(ctx context.Context) (Frame, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, vp, err := v.c.capture(ctx, maxFrameWidth, 70)
	if err != nil {
		return Frame{}, err
	}
	return Frame{JPEG: data, Width: vp.Width, Height: vp.Height}, nil
}

// InputEvent is something the person did in the viewer.
//
//	{"type":"click","x":120,"y":48}                     button left unless given; clicks 2 is a double click
//	{"type":"move","x":120,"y":48}
//	{"type":"wheel","x":120,"y":48,"dx":0,"dy":120}     CSS pixels, positive dy scrolls down
//	{"type":"key","key":"Enter"}                        a key by its name (UI Events' key): Enter, Tab, Backspace,
//	                                                    ArrowLeft…, or one character with modifiers ("a" with ctrl)
//	{"type":"text","text":"hello"}                      text typed or pasted
//
// X and Y are in CSS pixels of the tab (Frame.Width by Frame.Height).
type InputEvent struct {
	Type   string  `json:"type"`
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	Button string  `json:"button,omitempty"` // left | right | middle
	Clicks int     `json:"clicks,omitempty"`
	DX     float64 `json:"dx,omitempty"`
	DY     float64 `json:"dy,omitempty"`
	Key    string  `json:"key,omitempty"`
	Text   string  `json:"text,omitempty"`
	Shift  bool    `json:"shift,omitempty"`
	Ctrl   bool    `json:"ctrl,omitempty"`
	Alt    bool    `json:"alt,omitempty"`
	Meta   bool    `json:"meta,omitempty"`
}

// mods is the DevTools protocol's modifier bits.
func (e InputEvent) mods() int {
	m := 0
	if e.Alt {
		m |= 1
	}
	if e.Ctrl {
		m |= 2
	}
	if e.Meta {
		m |= 4
	}
	if e.Shift {
		m |= 8
	}
	return m
}

// namedKeys are the keys a viewer sends by name: their Windows virtual
// key code, their code, and the text their press types.
var namedKeys = map[string]struct {
	vk   int
	code string
	text string
}{
	"Enter": {13, "Enter", "\r"}, "Tab": {9, "Tab", ""}, "Backspace": {8, "Backspace", ""}, "Escape": {27, "Escape", ""},
	"Delete": {46, "Delete", ""}, "Insert": {45, "Insert", ""}, "Home": {36, "Home", ""}, "End": {35, "End", ""},
	"PageUp": {33, "PageUp", ""}, "PageDown": {34, "PageDown", ""},
	"ArrowLeft": {37, "ArrowLeft", ""}, "ArrowUp": {38, "ArrowUp", ""}, "ArrowRight": {39, "ArrowRight", ""}, "ArrowDown": {40, "ArrowDown", ""},
	" ": {32, "Space", " "},
}

// Limits of one input event: what a person does by hand is far below.
const (
	maxInputText   = 16 << 10
	maxInputEvents = 256
)

// command is one DevTools command an input event becomes.
type command struct {
	method string
	params map[string]any
}

// commands turns an input event into DevTools commands; an event it does
// not know, or that is out of bounds, is an error and sends nothing.
func (e InputEvent) commands() ([]command, error) {
	mouse := func(typ string, more map[string]any) command {
		p := map[string]any{"type": typ, "x": e.X, "y": e.Y, "modifiers": e.mods()}
		for k, v := range more {
			p[k] = v
		}
		return command{"Input.dispatchMouseEvent", p}
	}
	if e.X < 0 || e.Y < 0 || e.X > 1e5 || e.Y > 1e5 {
		return nil, fmt.Errorf("input: position %v,%v is outside the tab", e.X, e.Y)
	}
	switch e.Type {
	case "move":
		return []command{mouse("mouseMoved", nil)}, nil
	case "click":
		button := e.Button
		switch button {
		case "":
			button = "left"
		case "left", "right", "middle":
		default:
			return nil, fmt.Errorf("input: no button %q", e.Button)
		}
		n := min(max(e.Clicks, 1), 3)
		out := []command{mouse("mouseMoved", nil)}
		for i := 1; i <= n; i++ {
			out = append(out, mouse("mousePressed", map[string]any{"button": button, "clickCount": i}),
				mouse("mouseReleased", map[string]any{"button": button, "clickCount": i}))
		}
		return out, nil
	case "wheel":
		clamp := func(v float64) float64 { return min(max(v, -5000), 5000) }
		return []command{mouse("mouseWheel", map[string]any{"deltaX": clamp(e.DX), "deltaY": clamp(e.DY)})}, nil
	case "text":
		if len(e.Text) > maxInputText || !utf8.ValidString(e.Text) {
			return nil, errors.New("input: text too long")
		}
		if e.Text == "" {
			return nil, nil
		}
		return []command{{"Input.insertText", map[string]any{"text": e.Text}}}, nil
	case "key":
		p := map[string]any{"key": e.Key, "modifiers": e.mods()}
		if k, ok := namedKeys[e.Key]; ok {
			p["windowsVirtualKeyCode"], p["code"] = k.vk, k.code
			if k.text != "" && !e.Ctrl && !e.Meta && !e.Alt {
				p["text"] = k.text
			}
		} else if utf8.RuneCountInString(e.Key) == 1 {
			// One character, with a modifier (Ctrl+A): a shortcut of the
			// page, not text.
			if c := strings.ToUpper(e.Key)[0]; len(e.Key) == 1 && c >= '0' && c <= 'Z' {
				p["windowsVirtualKeyCode"] = int(c)
			}
		} else {
			return nil, fmt.Errorf("input: no key %q", e.Key)
		}
		down := map[string]any{"type": "rawKeyDown"}
		if _, typed := p["text"]; typed {
			down["type"] = "keyDown"
		}
		up := map[string]any{"type": "keyUp"}
		for k, v := range p {
			down[k] = v
			if k != "text" {
				up[k] = v
			}
		}
		return []command{{"Input.dispatchKeyEvent", down}, {"Input.dispatchKeyEvent", up}}, nil
	}
	return nil, fmt.Errorf("input: no event type %q", e.Type)
}

// Input does what the person did in the viewer, in order. Nothing is
// sent when one of the events is not one a viewer sends.
func (v *Viewer) Input(ctx context.Context, events []InputEvent) error {
	if len(events) > maxInputEvents {
		return errors.New("input: too many events at once")
	}
	var cmds []command
	for _, e := range events {
		c, err := e.commands()
		if err != nil {
			return err
		}
		cmds = append(cmds, c...)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, c := range cmds {
		if err := v.c.call(ctx, c.method, c.params, nil); err != nil {
			return err
		}
	}
	return nil
}
