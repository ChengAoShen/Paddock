// Package relaytest is an in-process stand-in for the Paddock relay Worker
// (relay/src), speaking the same room protocol, for Go tests that should
// not need Node. The real Worker has its own tests (relay/test) and the
// end-to-end test runs Go against `wrangler dev`.
package relaytest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	Pushes  []json.RawMessage
	// DropFrames, if set, decides to silently lose a frame (tests).
	DropFrames func(toHub bool, p []byte) bool
}

// New starts a fake relay.
func New() *Server {
	s := &Server{devices: map[string]*websocket.Conn{}, buf: map[string][][]byte{}, revoked: map[string]bool{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// PushLog is a copy of the pushes received so far (race-free).
func (s *Server) PushLog() []json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]json.RawMessage(nil), s.Pushes...)
}

// URL is the relay base URL (ws://…).
func (s *Server) URL() string { return "ws" + strings.TrimPrefix(s.Server.URL, "http") }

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
		s.runHub(ctx, ws)
	} else {
		s.runDevice(ctx, ws, c.Sub)
	}
}

func frame(op byte, peer string, p []byte) []byte {
	b := append([]byte{op, byte(len(peer))}, peer...)
	return append(b, p...)
}

func (s *Server) runHub(ctx context.Context, ws *websocket.Conn) {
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
			s.hubText(ctx, ws, p)
			continue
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
		T    string `json:"t"`
		ID   string `json:"id"`
		Peer string `json:"peer"`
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

func (s *Server) runDevice(ctx context.Context, ws *websocket.Conn, peer string) {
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
