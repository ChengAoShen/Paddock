package nodes

import (
	"context"
	"io"
	"net"
	"sync"
	"time"
)

// maxReplay is how much of a request forward keeps to send again on a new
// uplink; a longer request is not retried.
const maxReplay = 1 << 20

// forward pipes the agent's connection c to the Hub over an uplink from
// dial. An uplink that ends before the Hub answered a single byte (one
// opened just as the link dropped, before the node noticed) is replaced:
// forward waits for a new one, as dial does while the node is offline, and
// sends what the agent wrote so far again. Once the Hub has answered, the
// two sides are simply piped.
func forward(ctx context.Context, c net.Conn, dial func(context.Context) (net.Conn, error)) error {
	up, err := dial(ctx)
	if err != nil {
		c.Close()
		return err
	}
	var (
		mu      sync.Mutex
		sent    []byte // what the agent wrote, while a retry may need it
		replay  = true
		srcDone bool
	)
	// agent → Hub, onto whichever uplink is current.
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, rerr := c.Read(buf)
			mu.Lock()
			if n > 0 {
				if replay {
					if len(sent)+n <= maxReplay {
						sent = append(sent, buf[:n]...)
					} else {
						replay, sent = false, nil
					}
				}
				_, _ = up.Write(buf[:n])
			}
			if rerr != nil {
				srcDone = true
				if cw, ok := up.(closeWriter); ok {
					_ = cw.CloseWrite()
				}
				mu.Unlock()
				return
			}
			mu.Unlock()
		}
	}()
	// Hub → agent: the first byte settles the uplink.
	buf := make([]byte, 32<<10)
	for {
		n, rerr := up.Read(buf)
		if n > 0 {
			mu.Lock()
			replay, sent = false, nil
			cur := up
			mu.Unlock()
			if _, werr := c.Write(buf[:n]); werr != nil {
				cur.Close()
				c.Close()
				return werr
			}
			_, _ = io.Copy(c, cur)
			cur.Close()
			c.Close()
			return nil
		}
		if rerr == nil {
			continue
		}
		mu.Lock()
		can := replay
		mu.Unlock()
		if !can || ctx.Err() != nil {
			up.Close()
			c.Close()
			return rerr
		}
		// The uplink died unanswered: wait a moment, take a new one, and
		// send the request again.
		up.Close()
		select {
		case <-ctx.Done():
			c.Close()
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		next, derr := dial(ctx)
		if derr != nil {
			c.Close()
			return derr
		}
		mu.Lock()
		up = next
		_, _ = up.Write(sent)
		if srcDone {
			if cw, ok := up.(closeWriter); ok {
				_ = cw.CloseWrite()
			}
		}
		mu.Unlock()
	}
}
