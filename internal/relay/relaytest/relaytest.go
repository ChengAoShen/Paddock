// Package relaytest is an in-process stand-in for the Paddock relay Worker
// (relay/src), speaking the same room protocol, for Go tests that should
// not need Node. The real Worker has its own tests (relay/test) and the
// end-to-end test runs Go against `wrangler dev`.
package relaytest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"paddock/internal/pairing"
)

// Server is a fake relay.
type Server struct {
	*httptest.Server
	mu      sync.Mutex
	hub     *websocket.Conn
	devices map[string]*websocket.Conn
	buf     map[string][][]byte // peer ("hub" or device) -> queued binary frames
	revoked map[string]bool
	hubID   string               // the last Hub that connected
	offers  map[string]time.Time // short-code rendezvous: offer ID -> until
	Pushes  []json.RawMessage
	// old: a relay from before short pairing codes (SetOld).
	old bool
	// DropFrames, if set, decides to silently lose a frame (tests).
	DropFrames func(toHub bool, p []byte) bool
	// received counts the messages the relay received (each a billed
	// request of the real relay's Durable Object, before Cloudflare's
	// 20:1 ratio): binary, and text other than "ping".
	received atomic.Int64
	fromHub  atomic.Int64
	// bytes counts what those messages carried.
	bytes atomic.Int64
	// Trace, if set, sees each message counted (tests).
	Trace func(fromHub bool, p []byte)
	// Expired counts the links closed for a token that ran out (4001),
	// as the real relay closes them at their first message after it.
	expired atomic.Int64
	// mem: the in-memory relay (NewMem).
	mem    *memListener
	memSrv *http.Server
}

// Expired is how many links the relay closed because their token ran
// out ("token expired", 4001).
func (s *Server) Expired() int64 { return s.expired.Load() }

// expiredNow closes ws, as the real relay does, if its token ran out.
func (s *Server) expiredNow(ws *websocket.Conn, exp int64) bool {
	if exp == 0 || time.Now().Unix() < exp {
		return false
	}
	s.expired.Add(1)
	ws.Close(4001, "token expired")
	return true
}

// Received is how many messages the relay received from the Hub and the
// devices, protocol pings and text "ping" left out.
func (s *Server) Received() int64 { return s.received.Load() }

// FromHub is how many of them came from the Hub.
func (s *Server) FromHub() int64 { return s.fromHub.Load() }

func (s *Server) trace(fromHub bool, p []byte) {
	if s.Trace != nil {
		s.Trace(fromHub, p)
	}
}

// Bytes is how many bytes the messages Received counts carried.
func (s *Server) Bytes() int64 { return s.bytes.Load() }

// New starts a fake relay.
func New() *Server {
	s := newServer()
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func newServer() *Server {
	return &Server{devices: map[string]*websocket.Conn{}, buf: map[string][][]byte{}, revoked: map[string]bool{}, offers: map[string]time.Time{}}
}

// Close stops the relay.
func (s *Server) Close() {
	if s.mem != nil {
		s.memSrv.Close()
		s.mem.Close()
		return
	}
	s.Server.Close()
}

// PushLog is a copy of the pushes received so far (race-free).
func (s *Server) PushLog() []json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]json.RawMessage(nil), s.Pushes...)
}

// URL is the relay base URL (ws://…).
func (s *Server) URL() string {
	if s.mem != nil {
		return "ws://relay.mem"
	}
	return "ws" + strings.TrimPrefix(s.Server.URL, "http")
}

// DropAll closes every WebSocket, as a network change would.
func (s *Server) DropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub != nil {
		s.hub.CloseNow()
	}
	for _, c := range s.devices {
		c.CloseNow()
	}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) == 3 && parts[0] == "v1" && parts[1] == "pair" && !s.isOld() {
		s.servePair(w, r, parts[2])
		return
	}
	if len(parts) != 4 || parts[0] != "v1" || parts[1] != "rooms" {
		http.NotFound(w, r)
		return
	}
	hubID, role := parts[2], parts[3]
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if tok == "" {
		tok = r.URL.Query().Get("token")
	}
	c, err := pairing.VerifyToken(tok, time.Now())
	if err != nil || c.Hub != hubID {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if (role == "hub") != (c.Sub == "hub") || (role != "hub" && role != "device") {
		http.Error(w, "wrong role", http.StatusForbidden)
		return
	}
	s.mu.Lock()
	revoked := s.revoked[c.Sub]
	s.mu.Unlock()
	if revoked {
		http.Error(w, "revoked", http.StatusForbidden)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 17)
	ctx := context.Background()
	if role == "hub" {
		s.mu.Lock()
		s.hubID = hubID
		s.mu.Unlock()
		s.runHub(ctx, ws, c.Exp)
	} else {
		s.runDevice(ctx, ws, c.Sub, c.Exp)
	}
}

// servePair admits a phone with a short code to the room of the Hub whose
// pin it names, if that Hub opened the offer and it has not run out.
func (s *Server) servePair(w http.ResponseWriter, r *http.Request, pin string) {
	offer := r.URL.Query().Get("offer")
	s.mu.Lock()
	until, ok := s.offers[offer]
	match := s.hubID != "" && base64.RawURLEncoding.EncodeToString(pairing.HubPin(s.hubID)) == pin
	s.mu.Unlock()
	if !ok || !match || time.Now().After(until) {
		http.Error(w, "no such pairing offer", http.StatusNotFound)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 17)
	s.runDevice(context.Background(), ws, pairing.PairingSubject(offer), 0)
}

func frame(op byte, peer string, p []byte) []byte {
	b := append([]byte{op, byte(len(peer))}, peer...)
	return append(b, p...)
}

func (s *Server) runHub(ctx context.Context, ws *websocket.Conn, exp int64) {
	s.mu.Lock()
	if s.hub != nil {
		s.hub.Close(4000, "replaced")
	}
	s.hub = ws
	queued := s.buf["hub"]
	delete(s.buf, "hub")
	for peer := range s.devices {
		ws.Write(ctx, websocket.MessageBinary, frame(2, peer, nil))
	}
	for _, q := range queued {
		ws.Write(ctx, websocket.MessageBinary, q)
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.hub == ws {
			s.hub = nil
		}
		s.mu.Unlock()
	}()
	for {
		typ, p, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			if string(p) != "ping" {
				s.received.Add(1)
				s.fromHub.Add(1)
				s.bytes.Add(int64(len(p)))
				s.trace(true, p)
				if s.expiredNow(ws, exp) {
					return
				}
			}
			s.hubText(ctx, ws, p)
			continue
		}
		s.received.Add(1)
		s.fromHub.Add(1)
		s.bytes.Add(int64(len(p)))
		s.trace(true, p)
		if s.expiredNow(ws, exp) {
			return
		}
		if len(p) < 2 || p[0] != 1 || len(p) < 2+int(p[1]) {
			continue
		}
		peer, payload := string(p[2:2+int(p[1])]), p[2+int(p[1]):]
		if s.DropFrames != nil && s.DropFrames(false, payload) {
			continue
		}
		s.mu.Lock()
		if d := s.devices[peer]; d != nil {
			d.Write(ctx, websocket.MessageBinary, payload)
		} else {
			s.buf[peer] = append(s.buf[peer], payload)
		}
		s.mu.Unlock()
	}
}

func (s *Server) hubText(ctx context.Context, ws *websocket.Conn, p []byte) {
	if string(p) == "ping" {
		ws.Write(ctx, websocket.MessageText, []byte("pong"))
		return
	}
	var m struct {
		T     string `json:"t"`
		ID    string `json:"id"`
		Peer  string `json:"peer"`
		Offer string `json:"offer"`
		Until int64  `json:"until"`
	}
	if json.Unmarshal(p, &m) != nil {
		return
	}
	switch m.T {
	case "push":
		s.mu.Lock()
		s.Pushes = append(s.Pushes, append(json.RawMessage(nil), p...))
		s.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"t": "push_result", "id": m.ID, "results": []map[string]any{{"ok": true, "status": 200}}})
		ws.Write(ctx, websocket.MessageText, b)
	case "offer":
		reply := map[string]any{"t": "ack", "id": m.ID}
		if s.isOld() {
			reply = map[string]any{"t": "error", "id": m.ID, "error": "unknown message"}
		} else {
			s.mu.Lock()
			s.offers[m.Offer] = time.Unix(m.Until, 0)
			s.mu.Unlock()
		}
		b, _ := json.Marshal(reply)
		ws.Write(ctx, websocket.MessageText, b)
	case "revoke":
		s.mu.Lock()
		s.revoked[m.Peer] = true
		if d := s.devices[m.Peer]; d != nil {
			d.Close(4003, "revoked")
		}
		s.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"t": "ack", "id": m.ID})
		ws.Write(ctx, websocket.MessageText, b)
	}
}

func (s *Server) runDevice(ctx context.Context, ws *websocket.Conn, peer string, exp int64) {
	s.mu.Lock()
	if old := s.devices[peer]; old != nil {
		old.Close(4000, "replaced")
	}
	s.devices[peer] = ws
	for _, q := range s.buf[peer] {
		ws.Write(ctx, websocket.MessageBinary, q)
	}
	delete(s.buf, peer)
	if s.hub != nil {
		s.hub.Write(ctx, websocket.MessageBinary, frame(2, peer, nil))
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.devices[peer] == ws {
			delete(s.devices, peer)
			if s.hub != nil {
				s.hub.Write(ctx, websocket.MessageBinary, frame(3, peer, nil))
			}
		}
		s.mu.Unlock()
	}()
	for {
		typ, p, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			if string(p) == "ping" {
				ws.Write(ctx, websocket.MessageText, []byte("pong"))
			}
			continue
		}
		s.received.Add(1)
		s.bytes.Add(int64(len(p)))
		s.trace(false, p)
		if s.expiredNow(ws, exp) {
			return
		}
		if s.DropFrames != nil && s.DropFrames(true, p) {
			continue
		}
		f := frame(1, peer, p)
		s.mu.Lock()
		if s.hub != nil {
			s.hub.Write(ctx, websocket.MessageBinary, f)
		} else {
			s.buf["hub"] = append(s.buf["hub"], f)
		}
		s.mu.Unlock()
	}
}

// TellHub sends the connected Hub a text message, as the relay's control
// messages ({"t":"limit"}) are sent.
func (s *Server) TellHub(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub == nil {
		return false
	}
	return s.hub.Write(context.Background(), websocket.MessageText, []byte(text)) == nil
}

// Offers is how many short-code rendezvous Hubs opened (race-free).
func (s *Server) Offers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.offers)
}

// SetOld makes it a relay from before short pairing codes: no rendezvous,
// and "offer" is an unknown message.
func (s *Server) SetOld(old bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.old = old
}

func (s *Server) isOld() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.old
}
