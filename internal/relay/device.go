package relay

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// DeviceOptions configure a device's relay connection.
type DeviceOptions struct {
	Relay string // base URL
	HubID string
	// Token returns the relay token (dev:<id> or pair:<offer>).
	Token func() string
	// Pin and Offer, set instead of HubID and Token, meet the Hub at the
	// rendezvous of a short pairing code (PairURL).
	Pin   []byte
	Offer string
	// GiveUp closes the connection after the relay has been unreachable
	// this long; default 2 minutes.
	GiveUp time.Duration
}

// DeviceConn is a device's message connection to its Hub through the relay.
// It reconnects on its own and resends what was lost, so a Noise session
// over it survives network changes.
type DeviceConn struct {
	*channel
	opts   DeviceOptions
	url    string
	cancel context.CancelFunc
	up     atomic.Bool
	mu     sync.Mutex
	ws     *websocket.Conn
}

// DialDevice connects to the Hub's relay room. It fails if the first
// connection to the relay fails; later drops are retried.
func DialDevice(ctx context.Context, o DeviceOptions) (*DeviceConn, error) {
	if o.GiveUp <= 0 {
		o.GiveUp = 2 * time.Minute
	}
	var u string
	var err error
	if o.Offer != "" {
		u, err = PairURL(o.Relay, o.Pin, o.Offer)
		o.Token = func() string { return "" }
	} else {
		u, err = RoomURL(o.Relay, o.HubID, "device")
	}
	if err != nil {
		return nil, err
	}
	ws, err := dialWS(ctx, u, o.Token())
	if err != nil {
		return nil, err
	}
	lctx, cancel := context.WithCancel(context.Background())
	d := &DeviceConn{opts: o, url: u, cancel: cancel}
	d.channel = newChannel(newSessionID(), d.write)
	d.channel.announceFirst = true
	d.channel.onClose = cancel
	d.setWS(ws)
	go d.loop(lctx, ws)
	return d, nil
}

func (d *DeviceConn) setWS(ws *websocket.Conn) {
	d.mu.Lock()
	d.ws = ws
	d.mu.Unlock()
	d.up.Store(ws != nil)
}

func (d *DeviceConn) write(f []byte) error {
	d.mu.Lock()
	ws := d.ws
	d.mu.Unlock()
	if ws == nil {
		return errors.New("relay: offline")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return ws.Write(ctx, websocket.MessageBinary, f)
}

// Online reports whether the relay link is up right now.
func (d *DeviceConn) Online() bool { return d.up.Load() }

func (d *DeviceConn) loop(ctx context.Context, ws *websocket.Conn) {
	defer d.setWS(nil)
	downSince := time.Time{}
	for attempt := 0; ; {
		if ws != nil {
			attempt, downSince = 0, time.Time{}
			d.channel.reconnected()
			d.serve(ctx, ws)
			d.setWS(nil)
			ws = nil
		}
		if ctx.Err() != nil {
			return
		}
		if downSince.IsZero() {
			downSince = time.Now()
		}
		if time.Since(downSince) > d.opts.GiveUp {
			d.channel.finish(errors.New("relay: unreachable"))
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff(attempt)):
		}
		attempt++
		dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		c, err := dialWS(dctx, d.url, d.opts.Token())
		cancel()
		if err != nil {
			if permanent(err) {
				d.channel.finish(err)
				return
			}
			continue
		}
		d.setWS(c)
		ws = c
	}
}

func (d *DeviceConn) serve(ctx context.Context, ws *websocket.Conn) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer ws.CloseNow()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	go pinger(sctx, ws, func() time.Time { return time.Unix(0, last.Load()) })
	resend := time.NewTicker(resendAfter())
	defer resend.Stop()
	go func() {
		for {
			select {
			case <-sctx.Done():
				return
			case <-resend.C:
				d.channel.resend(false)
			}
		}
	}()
	for {
		typ, p, err := ws.Read(sctx)
		if err != nil {
			if permanent(err) {
				d.channel.finish(err)
			}
			return
		}
		last.Store(time.Now().UnixNano())
		if typ != websocket.MessageBinary {
			continue
		}
		sess, kind, seq, body, ok := parseChFrame(p)
		if !ok || sess != d.channel.sess {
			continue
		}
		d.channel.handle(kind, seq, body)
	}
}

// Close ends the session and the relay link.
func (d *DeviceConn) Close() error {
	d.channel.Close()
	d.cancel()
	return nil
}
