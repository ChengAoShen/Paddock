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
	// parked: the link to the relay was let go on purpose (Park) and is
	// made again when there is something to send, or at Unpark.
	parked atomic.Bool
	unpark chan struct{}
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
	d := &DeviceConn{opts: o, url: u, cancel: cancel, unpark: make(chan struct{}, 1)}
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
		if d.parked.Load() {
			d.Unpark() // sent once the link is back (the channel resends)
		}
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
		now := false
		if d.parked.Load() {
			// Let go on purpose: no redialling, and no giving up, until
			// there is something to send; then at once.
			select {
			case <-ctx.Done():
				return
			case <-d.unpark:
			}
			downSince, attempt, now = time.Time{}, 0, true
		}
		if downSince.IsZero() {
			downSince = time.Now()
		}
		if time.Since(downSince) > d.opts.GiveUp {
			d.channel.finish(errors.New("relay: unreachable"))
			return
		}
		if !now {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff(attempt)):
			}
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
		if d.parked.Load() {
			c.Close(websocket.StatusNormalClosure, "away")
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

// Park lets the link to the relay go while the session stays: a phone in
// the background, which wants nothing from the Hub meanwhile. The relay
// tells the Hub the device left, and the Hub sends it nothing (each
// message the relay stored for it would be billed). The link is made
// again at Unpark, or when the session has something to send; what the
// Hub sent meanwhile is resent then. A link being made is let go once
// it is up.
func (d *DeviceConn) Park() {
	if d.parked.Swap(true) {
		return
	}
	// No resend or ACK while parked: either would make the link again
	// (write unparks); what is due goes out once it is back.
	d.channel.hold(true)
	select {
	case <-d.unpark: // an old wake
	default:
	}
	d.mu.Lock()
	ws := d.ws
	d.mu.Unlock()
	if ws != nil {
		ws.Close(websocket.StatusNormalClosure, "away")
	}
}

// Unpark makes the link to the relay again after Park.
func (d *DeviceConn) Unpark() {
	if !d.parked.Swap(false) {
		return
	}
	d.channel.hold(false)
	select {
	case d.unpark <- struct{}{}:
	default:
	}
}

// Close ends the session and the relay link.
func (d *DeviceConn) Close() error {
	d.channel.Close()
	d.cancel()
	return nil
}
