package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/coder/websocket"
)

// Thumbnail captures a tab as a small JPEG, about width CSS pixels wide,
// over the DevTools protocol (Page.captureScreenshot). Tabs in the
// background may not paint: their capture fails or times out.
func (b *Browser) Thumbnail(ctx context.Context, t Tab, width float64) ([]byte, error) {
	if t.WebSocket == "" {
		return nil, errors.New("browser: the tab is attached to another debugger")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, t.WebSocket, nil)
	if err != nil {
		return nil, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(32 << 20)
	id := 0
	call := func(method string, params any, out any) error {
		id++
		req, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		if err := conn.Write(ctx, websocket.MessageText, req); err != nil {
			return err
		}
		for {
			_, data, err := conn.Read(ctx)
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
			return json.Unmarshal(res.Result, out)
		}
	}
	var m struct {
		Viewport struct {
			X      float64 `json:"pageX"`
			Y      float64 `json:"pageY"`
			Width  float64 `json:"clientWidth"`
			Height float64 `json:"clientHeight"`
		} `json:"cssVisualViewport"`
	}
	if err := call("Page.getLayoutMetrics", map[string]any{}, &m); err != nil {
		return nil, err
	}
	params := map[string]any{"format": "jpeg", "quality": 60, "optimizeForSpeed": true}
	if w, h := m.Viewport.Width, m.Viewport.Height; w > 0 && h > 0 {
		scale := 1.0
		if width > 0 && w > width {
			scale = width / w
		}
		params["clip"] = map[string]any{"x": m.Viewport.X, "y": m.Viewport.Y, "width": w, "height": h, "scale": scale}
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := call("Page.captureScreenshot", params, &shot); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}

// Quit closes the browser (CDP Browser.close).
func (b *Browser) Quit(ctx context.Context) error {
	v := b.Running(ctx)
	if v == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, v.WebSocket, nil)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"id":1,"method":"Browser.close"}`)); err != nil {
		return err
	}
	for b.Running(ctx) != nil { // until it has gone
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil
}
