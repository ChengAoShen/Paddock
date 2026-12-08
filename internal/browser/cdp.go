package browser

import (
	"context"
	"errors"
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
	c, err := dialCDP(ctx, t.WebSocket)
	if err != nil {
		return nil, err
	}
	defer c.close()
	data, _, err := c.capture(ctx, width, 60)
	return data, err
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
