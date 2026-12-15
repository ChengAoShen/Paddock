// Package relay connects devices to their Hub: directly on the LAN (found
// with mDNS), at an address the device already knows (a Tailscale or other
// private-network IP), or through the Paddock relay, a Cloudflare Worker
// that forwards end-to-end encrypted frames (see relay/ and
// docs/DISTRIBUTED.md). Every path yields a secure.MsgConn; the Noise
// handshake on top is what authenticates the Hub, so no path is trusted.
//
// Relay protocol (WebSocket, one room per Hub, named by the Hub ID):
//
//	GET {base}/v1/rooms/{hubID}/hub      the Hub (token sub "hub")
//	GET {base}/v1/rooms/{hubID}/device   a device (sub "dev:<id>" or "pair:<offer>")
//	Authorization: Bearer <token>        (or ?token=…)
//	GET {base}/v1/pair/{pin}?offer={id}  a phone with a short pairing code:
//	                                     no token; the relay admits it as
//	                                     "pair:<id>" to the room of the Hub
//	                                     that opened that offer ({"t":"offer"})
//
// Binary messages between the Hub and the room carry a peer address (the
// device's token subject); devices send and receive bare payloads:
//
//	Hub  -> room   0x01 SEND | u8 len | peer | payload
//	room -> Hub    0x01 FROM | u8 len | peer | payload
//	room -> Hub    0x02 UP   | u8 len | peer        (device connected)
//	room -> Hub    0x03 DOWN | u8 len | peer        (device went away)
//
// Text messages: "ping" is answered "pong" by the runtime without waking
// the room (links use protocol pings, and this only when those go
// unanswered); the Hub also sends JSON control messages ({"t":"push"},
// {"t":"revoke"}, {"t":"offer"}) and receives replies ({"t":"push_result"},
// {"t":"ack"}, {"t":"error"}), and, from a relay that counts its rooms'
// messages, {"t":"limit","day":…,"count":…,"cap":…} once the room passed
// its daily share (devices should then use direct routes where they can).
//
// Payloads are channel frames (channel.go) wrapping Noise messages; the
// relay cannot read them.
package relay

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"paddock/internal/netproxy"
)

// Room frame ops.
const (
	opSend byte = 0x01
	opFrom byte = 0x01
	opUp   byte = 0x02
	opDown byte = 0x03
)

// Timing. Links are kept alive with WebSocket protocol pings, which
// Cloudflare answers and does not bill (an incoming text "ping" is a
// message, which may be); a link whose pings go unanswered falls back to
// the text "ping" the relay answers "pong", and is dropped when nothing
// arrives for two pings and a wait. Pings stay under a minute apart, for
// mobile networks' NATs and Cloudflare's 100 s idle limit.
const (
	pingEvery  = 40 * time.Second
	pongWait   = 15 * time.Second
	readLimit  = 1 << 17
	maxBackoff = 30 * time.Second
)

// DefaultURL is the Paddock relay (the Worker in relay/, deployed at
// relay.paddock.ing): the relay a Hub uses, and puts in its pairing
// offers, unless remote.json's "relay" or PADDOCK_RELAY names another.
const DefaultURL = "wss://relay.paddock.ing"

// URL resolves a relay setting (remote.json's "relay", overridden by
// PADDOCK_RELAY): empty is DefaultURL, "off" or "none" is no relay (the
// LAN and private networks only), anything else is used as it is.
func URL(setting string) string {
	switch strings.ToLower(strings.TrimSpace(setting)) {
	case "":
		return DefaultURL
	case "off", "none":
		return ""
	}
	return strings.TrimSpace(setting)
}

// RoomURL is the WebSocket URL of a Hub's room for role "hub" or "device".
func RoomURL(base, hubID, role string) (string, error) {
	return wsURL(base, "/v1/rooms/"+url.PathEscape(hubID)+"/"+role, "")
}

// PairURL is the WebSocket URL of a short pairing code's rendezvous: the
// pin (pairing.HubPin, base64url) and the offer ID.
func PairURL(base string, pin []byte, offer string) (string, error) {
	return wsURL(base, "/v1/pair/"+base64.RawURLEncoding.EncodeToString(pin), "offer="+url.QueryEscape(offer))
}

// wsURL is path (and query) under the relay base URL, as ws:// or wss://.
func wsURL(base, path, query string) (string, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("relay: unsupported URL scheme %q", u.Scheme)
	}
	u.Path += path
	u.RawQuery = query
	return u.String(), nil
}

// dialClient, when set (SetDialClient), makes the HTTP client links dial
// the relay with instead of the proxy-aware default.
var dialClient atomic.Pointer[func() *http.Client]

// SetDialClient has links dial the relay with the client fn makes: an
// in-process relay (relaytest.NewMem) for tests that run on a fake
// clock. nil restores the default.
func SetDialClient(fn func() *http.Client) {
	if fn == nil {
		dialClient.Store(nil)
		return
	}
	dialClient.Store(&fn)
}

func dialWS(ctx context.Context, u, token string) (*websocket.Conn, error) {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+token)
	hc := netproxy.Client(0)
	if fn := dialClient.Load(); fn != nil {
		hc = (*fn)()
	}
	c, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: h, HTTPClient: hc})
	if err != nil {
		if resp != nil {
			return nil, &refusedError{code: resp.StatusCode, status: resp.Status, err: err}
		}
		return nil, err
	}
	c.SetReadLimit(readLimit)
	return c, nil
}

// pinger keeps a link alive and drops it when the relay goes quiet. The
// link's reader must be running (it is what sees the pong).
func pinger(ctx context.Context, c *websocket.Conn, last func() time.Time) {
	pingLink(ctx, c, last, pingEvery, pongWait)
}

func pingLink(ctx context.Context, c *websocket.Conn, last func() time.Time, every, wait time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	text := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !text {
			pctx, cancel := context.WithTimeout(ctx, wait)
			err := c.Ping(pctx)
			cancel()
			if err == nil || ctx.Err() != nil {
				continue
			}
			// No pong: something on the way may not pass protocol pings.
			// The relay answers a text "ping" itself; use that from now on.
			text = true
		}
		if time.Since(last()) > 2*every+wait {
			c.Close(websocket.StatusGoingAway, "idle")
			return
		}
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = c.Write(wctx, websocket.MessageText, []byte("ping"))
		cancel()
	}
}

// backoff returns the wait before reconnect attempt n (exponential with
// jitter, capped).
func backoff(n int) time.Duration {
	d := 500 * time.Millisecond << min(n, 6)
	if d > maxBackoff {
		d = maxBackoff
	}
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}

// refusedError is the relay answering a WebSocket dial with an HTTP status.
type refusedError struct {
	code   int
	status string
	err    error
}

func (e *refusedError) Error() string { return e.status + ": " + e.err.Error() }
func (e *refusedError) Unwrap() error { return e.err }

// permanent reports a refusal that retrying will not fix: the relay said
// unauthorized or revoked, by HTTP status or close code. Network errors
// are never permanent, whatever digits their addresses hold (a reset from
// port 61403 once ended a session as if it were a 403).
func permanent(err error) bool {
	var ce websocket.CloseError
	if errors.As(err, &ce) {
		return ce.Code == 4001 || ce.Code == 4003 // unauthorized / revoked
	}
	var re *refusedError
	if errors.As(err, &re) {
		return re.code == http.StatusUnauthorized || re.code == http.StatusForbidden
	}
	return false
}
