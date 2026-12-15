package relay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// HubOptions configure the Hub's relay link.
type HubOptions struct {
	Relay string // base URL
	HubID string
	// Token mints a fresh hub token for each connection.
	Token func() string
	Log   *slog.Logger
}

// HubLink keeps the Hub connected to its relay room and turns each device
// session arriving there into a PeerConn.
type HubLink struct {
	opts HubOptions
	url  string
	log  *slog.Logger

	mu      sync.Mutex
	ws      *websocket.Conn
	chans   map[chanKey]*PeerConn
	waiters map[string]chan json.RawMessage
	online  map[string]bool

	accept chan *PeerConn
	up     atomic.Bool
	// back is called when the relay says a peer came back (OnPeerBack).
	back atomic.Pointer[func(peer string)]
	seq  atomic.Uint64

	// limitDay is the UTC day ("2006-01-02") the relay said this room
	// passed its daily share of messages ({"t":"limit"}).
	limitDay atomic.Value
}

// LimitReached reports whether the relay said today (UTC, when its
// counts start over) that this Hub's room passed its daily share of
// relayed messages. The relay keeps forwarding; devices should use direct
// routes where they can.
func (h *HubLink) LimitReached() bool {
	d, _ := h.limitDay.Load().(string)
	return d != "" && d == time.Now().UTC().Format(time.DateOnly)
}

type chanKey struct {
	peer string
	sess sessionID
}

// PeerConn is one device session through the relay.
type PeerConn struct {
	*channel
	// Peer is the device's relay subject ("dev:<id>" or "pair:<offer>"),
	// as vouched for by the relay's token check. The Hub still
	// authenticates the device itself in the Noise handshake.
	Peer string
}

// NewHubLink prepares a link; Run connects it.
func NewHubLink(o HubOptions) (*HubLink, error) {
	u, err := RoomURL(o.Relay, o.HubID, "hub")
	if err != nil {
		return nil, err
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &HubLink{opts: o, url: u, log: o.Log, chans: map[chanKey]*PeerConn{},
		waiters: map[string]chan json.RawMessage{}, online: map[string]bool{}, accept: make(chan *PeerConn, 64)}, nil
}

// Online reports whether the link to the relay is up.
func (h *HubLink) Online() bool { return h.up.Load() }

// Accept returns the next new device session.
func (h *HubLink) Accept(ctx context.Context) (*PeerConn, error) {
	select {
	case p := <-h.accept:
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Run keeps the link up until ctx ends, reconnecting with backoff.
func (h *HubLink) Run(ctx context.Context) error {
	for attempt := 0; ; attempt++ {
		ws, exp, err := h.dial(ctx)
		if err == nil {
			attempt = 0
			h.log.Info("relay connected", "url", h.url)
			h.serve(ctx, ws, exp)
			h.log.Info("relay disconnected")
		} else if ctx.Err() == nil {
			h.log.Warn("relay connect failed", "err", err)
		}
		if ctx.Err() != nil {
			h.closeAll()
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			h.closeAll()
			return ctx.Err()
		case <-time.After(backoff(attempt)):
		}
	}
}

// dial connects to the room with a fresh token, and says when that token
// runs out (zero when it does not say).
func (h *HubLink) dial(ctx context.Context) (*websocket.Conn, time.Time, error) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tok := h.opts.Token()
	ws, err := dialWS(dctx, h.url, tok)
	return ws, tokenExpiry(tok), err
}

// tokenExpiry is when a relay token runs out (its claims' exp), zero when
// it cannot be read.
func tokenExpiry(tok string) time.Time {
	p, _, ok := strings.Cut(tok, ".")
	if !ok {
		return time.Time{}
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return time.Time{}
	}
	var c struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(b, &c) != nil || c.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(c.Exp, 0)
}

// renewBefore is how long before its token runs out the link connects
// again: the relay closes a link at its first message after that (4001
// "token expired"), which cut every device's session short. The new link
// is up before the old one goes: the relay closes the older Hub link
// itself ("replaced by a newer connection") and what is under way goes on.
const renewBefore = 2 * time.Minute

// renewAt is when a link whose token runs out at exp connects again.
func renewAt(exp time.Time) time.Time {
	if exp.IsZero() {
		return time.Time{}
	}
	lead := renewBefore
	if ttl := time.Until(exp); ttl < 4*lead {
		lead = ttl / 4
	}
	return exp.Add(-lead)
}

func (h *HubLink) closeAll() {
	h.mu.Lock()
	chans := h.chans
	h.chans = map[chanKey]*PeerConn{}
	h.mu.Unlock()
	for _, c := range chans {
		c.channel.finish(ErrChannelClosed)
	}
}

func (h *HubLink) setWS(ws *websocket.Conn) {
	h.mu.Lock()
	h.ws = ws
	h.mu.Unlock()
	h.up.Store(ws != nil)
}

func (h *HubLink) writeBinary(p []byte) error {
	h.mu.Lock()
	ws := h.ws
	h.mu.Unlock()
	if ws == nil {
		return errors.New("relay: offline")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return ws.Write(ctx, websocket.MessageBinary, p)
}

func (h *HubLink) writeText(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h.mu.Lock()
	ws := h.ws
	h.mu.Unlock()
	if ws == nil {
		return errors.New("relay: offline")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return ws.Write(ctx, websocket.MessageText, b)
}

func peerFrame(op byte, peer string, payload []byte) []byte {
	b := make([]byte, 2+len(peer)+len(payload))
	b[0], b[1] = op, byte(len(peer))
	copy(b[2:], peer)
	copy(b[2+len(peer):], payload)
	return b
}

func (h *HubLink) serve(ctx context.Context, ws *websocket.Conn, exp time.Time) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	h.setWS(ws)
	defer h.setWS(nil)
	// The relay says again which devices are connected (UP).
	h.mu.Lock()
	clear(h.online)
	h.mu.Unlock()
	// Resend what may have been lost while we were away (what the
	// devices did not acknowledge by then), then keep resending anything
	// left unacknowledged to the devices connected: the relay keeps what
	// is sent to one that is not, and each frame is a billed message;
	// one that comes back is sent what it lacks then (peerBack).
	h.eachChan(func(c *PeerConn) { c.reconnected() })
	go func() {
		t := time.NewTicker(resendAfter())
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				h.eachChan(func(c *PeerConn) {
					if h.PeerOnline(c.Peer) {
						c.resend(false)
					}
				})
			}
		}
	}()
	cur := ws
	ended := h.readLink(sctx, cur)
	at := renewAt(exp)
	for {
		var renew <-chan time.Time
		if !at.IsZero() {
			t := time.NewTimer(time.Until(at))
			renew = t.C
			defer t.Stop()
		}
		select {
		case err := <-ended:
			if permanent(err) {
				h.log.Error("relay refused the hub", "err", err)
			}
			cur.CloseNow()
			return
		case <-renew:
		}
		next, nexp, err := h.dial(sctx)
		if err != nil {
			if sctx.Err() != nil {
				return
			}
			// The link goes on while its token lasts: try again soon,
			// and if that never works the relay ends it (Run reconnects).
			h.log.Warn("relay: renewing the link failed", "err", err)
			at = time.Now().Add(20 * time.Second)
			if !at.Before(exp) {
				at = time.Time{}
			}
			continue
		}
		// Writes take the new link at once; the old one is read until the
		// relay closes it (frames already on their way), or a moment.
		h.setWS(next)
		h.eachChan(func(c *PeerConn) { c.linkRenewed() })
		old, oldEnded := cur, ended
		go func() {
			select {
			case <-oldEnded:
			case <-time.After(10 * time.Second):
			case <-sctx.Done():
			}
			old.CloseNow()
		}()
		cur, exp = next, nexp
		at = renewAt(exp)
		ended = h.readLink(sctx, cur)
		h.log.Debug("relay link renewed")
	}
}

// readLink reads a link's messages until it fails, keeping it alive with
// pings; the error comes on the channel returned.
func (h *HubLink) readLink(ctx context.Context, ws *websocket.Conn) <-chan error {
	ended := make(chan error, 1)
	go func() {
		rctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var last atomic.Int64
		last.Store(time.Now().UnixNano())
		go pinger(rctx, ws, func() time.Time { return time.Unix(0, last.Load()) })
		for {
			typ, p, err := ws.Read(rctx)
			if err != nil {
				ended <- err
				return
			}
			last.Store(time.Now().UnixNano())
			h.handleMessage(typ, p)
		}
	}()
	return ended
}

func (h *HubLink) handleMessage(typ websocket.MessageType, p []byte) {
	if typ == websocket.MessageText {
		h.handleText(p)
		return
	}
	if len(p) < 2 || len(p) < 2+int(p[1]) {
		return
	}
	op, peer, payload := p[0], string(p[2:2+int(p[1])]), p[2+int(p[1]):]
	switch op {
	case opFrom:
		h.handleFrame(peer, payload)
	case opUp, opDown:
		h.mu.Lock()
		was := h.online[peer]
		h.online[peer] = op == opUp
		h.mu.Unlock()
		if op == opUp && !was {
			h.eachChan(func(c *PeerConn) {
				if c.Peer == peer {
					c.peerBack()
				}
			})
			if fn := h.back.Load(); fn != nil {
				(*fn)(peer)
			}
		}
	}
}

func (h *HubLink) eachChan(fn func(c *PeerConn)) {
	h.mu.Lock()
	list := make([]*PeerConn, 0, len(h.chans))
	for _, c := range h.chans {
		list = append(list, c)
	}
	h.mu.Unlock()
	for _, c := range list {
		fn(c)
	}
}

func (h *HubLink) handleFrame(peer string, payload []byte) {
	sess, kind, seq, body, ok := parseChFrame(payload)
	if !ok {
		return
	}
	if kind == chBatch {
		unbatch(body, func(f []byte) { h.handleFrame(peer, f) })
		return
	}
	key := chanKey{peer, sess}
	h.mu.Lock()
	pc := h.chans[key]
	if pc == nil && kind == chData && seq == 1 {
		pc = &PeerConn{Peer: peer}
		pc.channel = newChannel(sess, func(f []byte) error { return h.writeBinary(peerFrame(opSend, peer, f)) })
		pc.channel.onClose = func() {
			h.mu.Lock()
			delete(h.chans, key)
			h.mu.Unlock()
		}
		h.chans[key] = pc
		h.mu.Unlock()
		select {
		case h.accept <- pc:
		default:
			pc.Close()
			return
		}
		pc.channel.announce()
	} else {
		h.mu.Unlock()
	}
	if pc == nil {
		if kind == chData {
			// A session we do not know (we restarted): tell the device
			// so it reconnects instead of waiting.
			_ = h.writeBinary(peerFrame(opSend, peer, chFrame(sess, chClose, 0, nil)))
		}
		return
	}
	pc.channel.handle(kind, seq, body)
}

func (h *HubLink) handleText(p []byte) {
	var m struct {
		T  string `json:"t"`
		ID string `json:"id"`
	}
	if json.Unmarshal(p, &m) != nil {
		return // "pong"
	}
	switch m.T {
	case "limit":
		var l struct {
			Day   string `json:"day"`
			Count int64  `json:"count"`
			Cap   int64  `json:"cap"`
		}
		_ = json.Unmarshal(p, &l)
		if l.Day == "" {
			l.Day = time.Now().UTC().Format(time.DateOnly)
		}
		if prev, _ := h.limitDay.Swap(l.Day).(string); prev != l.Day {
			h.log.Warn("relay: this Hub's room passed its daily share of relayed messages", "day", l.Day, "count", l.Count, "cap", l.Cap)
		}
	case "push_result", "ack", "error":
		if m.T == "error" && m.ID == "" {
			h.log.Warn("relay error", "msg", string(p))
			return
		}
		h.mu.Lock()
		ch := h.waiters[m.ID]
		delete(h.waiters, m.ID)
		h.mu.Unlock()
		if ch != nil {
			ch <- append(json.RawMessage(nil), p...)
		}
	}
}

// OnPeerBack calls fn each time the relay says a peer that was away is
// connected again (it must not block).
func (h *HubLink) OnPeerBack(fn func(peer string)) { h.back.Store(&fn) }

// PeerOnline reports whether the relay last said this peer was connected.
func (h *HubLink) PeerOnline(peer string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.online[peer]
}

// request sends a control message and waits for its reply.
func (h *HubLink) request(ctx context.Context, msg map[string]any) (json.RawMessage, error) {
	id := fmt.Sprintf("r%d", h.seq.Add(1))
	msg["id"] = id
	ch := make(chan json.RawMessage, 1)
	h.mu.Lock()
	h.waiters[id] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.waiters, id)
		h.mu.Unlock()
	}()
	if err := h.writeText(msg); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// PushTarget is one device's push address.
type PushTarget struct {
	Preview  string `json:"preview,omitempty"`
	Language string `json:"language,omitempty"`
	Platform string `json:"platform"` // apns | fcm
	Token    string `json:"token"`
	Topic    string `json:"topic,omitempty"`
	Sandbox  bool   `json:"sandbox,omitempty"`
}

// Push carries a public summary and optional per-target ciphertext.
type Push struct {
	To       []PushTarget `json:"to"`
	Title    string       `json:"title"`
	Body     string       `json:"body"`
	Badge    *int         `json:"badge,omitempty"`
	Collapse string       `json:"collapse,omitempty"` // replaces an earlier push with the same key
	// Kind is what the push is about (approvals, done, errors, quota,
	// mentions), which the app reads from a tapped notification to open the
	// right tab. A word from that list, never content.
	Kind string `json:"kind,omitempty"`
}

// PushOutcome is one target's result.
type PushOutcome struct {
	OK           bool   `json:"ok"`
	Status       int    `json:"status,omitempty"`
	Error        string `json:"error,omitempty"`
	Unregistered bool   `json:"unregistered,omitempty"` // drop this token
}

// Push asks the relay to deliver a notification.
func (h *HubLink) Push(ctx context.Context, p Push) ([]PushOutcome, error) {
	raw, err := h.request(ctx, map[string]any{"t": "push", "to": p.To, "title": p.Title, "body": p.Body,
		"badge": p.Badge, "collapse": p.Collapse, "kind": p.Kind})
	if err != nil {
		return nil, err
	}
	var r struct {
		Error   string        `json:"error"`
		Results []PushOutcome `json:"results"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	if r.Error != "" {
		return r.Results, errors.New("relay: push: " + r.Error)
	}
	return r.Results, nil
}

// Revoke tells the relay to refuse and disconnect peer until the given
// time (when its token would have expired anyway).
func (h *HubLink) Revoke(ctx context.Context, peer string, until time.Time) error {
	raw, err := h.request(ctx, map[string]any{"t": "revoke", "peer": peer, "until": until.Unix()})
	if err != nil {
		return err
	}
	var r struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &r)
	if r.Error != "" {
		return errors.New("relay: revoke: " + r.Error)
	}
	return nil
}

// Offer opens the rendezvous of a short pairing code at the relay: until
// the given time a phone may reach this Hub as "pair:<id>" through
// GET /v1/pair/{pin}?offer=<id> without a token. ErrNoRendezvous: the
// relay is older and has none (the long code still works through it).
func (h *HubLink) Offer(ctx context.Context, id string, until time.Time) error {
	raw, err := h.request(ctx, map[string]any{"t": "offer", "offer": id, "until": until.Unix()})
	if err != nil {
		return err
	}
	var r struct {
		T     string `json:"t"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &r)
	switch {
	case r.Error == "unknown message":
		return ErrNoRendezvous
	case r.T == "error" || r.Error != "":
		return errors.New("relay: offer: " + r.Error)
	}
	return nil
}

// ErrNoRendezvous: the relay does not know short pairing codes.
var ErrNoRendezvous = errors.New("relay: no rendezvous for short pairing codes (an older relay)")
