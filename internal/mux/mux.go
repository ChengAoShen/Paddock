// Package mux carries many independent byte streams over one message
// transport (a secure.Session): HTTP requests to the Hub's services, event
// streams, terminal byte streams. It is documented in docs/DISTRIBUTED.md
// ("Remote protocol").
//
// Every transport message is one frame:
//
//	+--------+----------------+-----------------------+
//	| type   | stream ID      | payload               |
//	| 1 byte | 4 bytes BE     | up to MaxFrame-5 bytes|
//	+--------+----------------+-----------------------+
//
//	0x01 OPEN    open a stream; payload is JSON {"svc": "...", "meta": {...}}
//	0x02 DATA    stream bytes
//	0x03 FIN     sender will write no more (half close)
//	0x04 RST     abort the stream; payload is a UTF-8 reason
//	0x05 WINDOW  payload u32 BE: receiver grants this many more bytes
//	0x06 PING    stream 0; payload echoed in PONG
//	0x07 PONG
//	0x08 MSG     stream 0; a session-level message (JSON by convention)
//	0x09 GOAWAY  stream 0; the sender is closing the session
//
// The device opens odd stream IDs, the Hub even ones. Each stream direction
// starts with a window of InitialWindow bytes; a receiver returns credit
// with WINDOW as the application reads, so one slow stream (a terminal
// nobody reads) cannot stall the others or grow memory without bound.
package mux

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Frame types.
const (
	frameOpen   byte = 0x01
	frameData   byte = 0x02
	frameFin    byte = 0x03
	frameRst    byte = 0x04
	frameWindow byte = 0x05
	framePing   byte = 0x06
	framePong   byte = 0x07
	frameMsg    byte = 0x08
	frameGoAway byte = 0x09
)

const headerLen = 5

// Defaults.
const (
	DefaultMaxFrame  = 65535 - 16 // a Noise transport payload
	InitialWindow    = 256 << 10
	DefaultKeepAlive = 15 * time.Second
	DefaultIdle      = 45 * time.Second
)

// Transport is a reliable, ordered message carrier.
type Transport interface {
	Send(p []byte) error
	Recv() ([]byte, error)
	Close() error
}

// Config tunes a session.
type Config struct {
	Client    bool          // opens odd stream IDs
	MaxFrame  int           // largest transport message; default DefaultMaxFrame
	KeepAlive time.Duration // ping interval; default 15s, <0 disables
	Idle      time.Duration // close when nothing arrives this long; default 45s
	Backlog   int           // un-accepted streams held; default 64
	// OnMessage receives MSG frames on the read loop; it must not block.
	OnMessage func(p []byte)
	// Quiet sends no keepalive pings (through the relay every frame is a
	// billed message): the session ends when nothing arrived for Idle,
	// or never with Idle 0. Pings from the peer are still answered.
	Quiet bool
}

// Header is the OPEN payload.
type Header struct {
	Service string            `json:"svc"`
	Meta    map[string]string `json:"meta,omitempty"`
}

// Errors.
var (
	ErrClosed  = errors.New("mux: session closed")
	ErrTimeout = errors.New("mux: peer stopped answering")
)

// Session multiplexes streams over a Transport.
type Session struct {
	t   Transport
	cfg Config

	wmu sync.Mutex

	mu      sync.Mutex
	streams map[uint32]*Stream
	nextID  uint32
	pings   map[uint64]chan struct{}
	pingSeq uint64

	accept   chan *Stream
	done     chan struct{}
	err      error
	lastRecv atomic.Int64
	lastSent atomic.Int64
}

// New starts a session over t.
func New(t Transport, cfg Config) *Session {
	if cfg.MaxFrame <= headerLen || cfg.MaxFrame > DefaultMaxFrame {
		cfg.MaxFrame = DefaultMaxFrame
	}
	if cfg.KeepAlive == 0 {
		cfg.KeepAlive = DefaultKeepAlive
	}
	if cfg.Idle <= 0 && !cfg.Quiet {
		cfg.Idle = DefaultIdle
	}
	if cfg.Backlog <= 0 {
		cfg.Backlog = 64
	}
	s := &Session{
		t: t, cfg: cfg, streams: map[uint32]*Stream{}, pings: map[uint64]chan struct{}{},
		accept: make(chan *Stream, cfg.Backlog), done: make(chan struct{}),
	}
	s.nextID = 2
	if cfg.Client {
		s.nextID = 1
	}
	s.lastRecv.Store(time.Now().UnixNano())
	s.lastSent.Store(time.Now().UnixNano())
	go s.readLoop()
	switch {
	case cfg.Quiet && cfg.Idle > 0:
		go s.watchIdle()
	case !cfg.Quiet && cfg.KeepAlive > 0:
		go s.keepAlive()
	}
	return s
}

func (s *Session) send(typ byte, id uint32, payload []byte) error {
	b := make([]byte, headerLen+len(payload))
	b[0] = typ
	binary.BigEndian.PutUint32(b[1:], id)
	copy(b[headerLen:], payload)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	select {
	case <-s.done:
		return s.Err()
	default:
	}
	if err := s.t.Send(b); err != nil {
		s.shutdown(err)
		return err
	}
	s.lastSent.Store(time.Now().UnixNano())
	return nil
}

// SinceSent is how long ago this end last sent a frame.
func (s *Session) SinceSent() time.Duration {
	return time.Since(time.Unix(0, s.lastSent.Load()))
}

// watchIdle ends a quiet session once nothing arrived for Idle.
func (s *Session) watchIdle() {
	t := time.NewTicker(min(s.cfg.Idle/3, time.Minute))
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			if time.Since(time.Unix(0, s.lastRecv.Load())) > s.cfg.Idle {
				s.shutdown(ErrTimeout)
				return
			}
		}
	}
}

func (s *Session) readLoop() {
	for {
		p, err := s.t.Recv()
		if err != nil {
			s.shutdown(err)
			return
		}
		s.lastRecv.Store(time.Now().UnixNano())
		if len(p) < headerLen {
			s.shutdown(errors.New("mux: short frame"))
			return
		}
		typ, id, payload := p[0], binary.BigEndian.Uint32(p[1:]), p[headerLen:]
		switch typ {
		case frameOpen:
			s.handleOpen(id, payload)
		case frameData, frameFin, frameRst, frameWindow:
			s.mu.Lock()
			st := s.streams[id]
			s.mu.Unlock()
			if st == nil {
				if typ == frameData {
					_ = s.send(frameRst, id, []byte("unknown stream"))
				}
				continue
			}
			st.handle(typ, payload)
		case framePing:
			_ = s.send(framePong, 0, payload)
		case framePong:
			if len(payload) == 8 {
				n := binary.BigEndian.Uint64(payload)
				s.mu.Lock()
				ch := s.pings[n]
				delete(s.pings, n)
				s.mu.Unlock()
				if ch != nil {
					close(ch)
				}
			}
		case frameMsg:
			if s.cfg.OnMessage != nil {
				s.cfg.OnMessage(append([]byte(nil), payload...))
			}
		case frameGoAway:
			s.shutdown(ErrClosed)
			return
		}
	}
}

func (s *Session) handleOpen(id uint32, payload []byte) {
	// The peer must use its own parity and a fresh ID.
	if (id%2 == 1) == s.cfg.Client || id == 0 {
		_ = s.send(frameRst, id, []byte("bad stream id"))
		return
	}
	var h Header
	if err := json.Unmarshal(payload, &h); err != nil {
		_ = s.send(frameRst, id, []byte("bad open header"))
		return
	}
	st := newStream(s, id, h)
	s.mu.Lock()
	if _, dup := s.streams[id]; dup {
		s.mu.Unlock()
		_ = s.send(frameRst, id, []byte("duplicate stream id"))
		return
	}
	s.streams[id] = st
	s.mu.Unlock()
	select {
	case s.accept <- st:
	default:
		st.reset("busy")
	}
}

func (s *Session) keepAlive() {
	t := time.NewTicker(s.cfg.KeepAlive)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			if time.Since(time.Unix(0, s.lastRecv.Load())) > s.cfg.Idle {
				s.shutdown(ErrTimeout)
				return
			}
			var b [8]byte
			_ = s.send(framePing, 0, b[:])
		}
	}
}

// Ping measures a round trip.
func (s *Session) Ping(ctx context.Context) (time.Duration, error) {
	s.mu.Lock()
	s.pingSeq++
	n := s.pingSeq
	ch := make(chan struct{})
	s.pings[n] = ch
	s.mu.Unlock()
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], n)
	start := time.Now()
	if err := s.send(framePing, 0, b[:]); err != nil {
		return 0, err
	}
	select {
	case <-ch:
		return time.Since(start), nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pings, n)
		s.mu.Unlock()
		return 0, ctx.Err()
	case <-s.done:
		return 0, s.Err()
	}
}

// Open starts a stream to svc on the other side.
func (s *Session) Open(ctx context.Context, svc string, meta map[string]string) (*Stream, error) {
	h := Header{Service: svc, Meta: meta}
	b, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	if len(b) > s.cfg.MaxFrame-headerLen {
		return nil, errors.New("mux: open header too large")
	}
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		return nil, s.Err()
	default:
	}
	id := s.nextID
	s.nextID += 2
	st := newStream(s, id, h)
	s.streams[id] = st
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		s.remove(id)
		return nil, err
	}
	if err := s.send(frameOpen, id, b); err != nil {
		s.remove(id)
		return nil, err
	}
	return st, nil
}

// Accept returns the next stream the peer opened.
func (s *Session) Accept() (*Stream, error) {
	select {
	case st := <-s.accept:
		return st, nil
	case <-s.done:
		return nil, s.Err()
	}
}

// SendMessage sends a session-level message (MSG frame).
func (s *Session) SendMessage(p []byte) error {
	if len(p) > s.cfg.MaxFrame-headerLen {
		return errors.New("mux: message too large")
	}
	return s.send(frameMsg, 0, p)
}

// Close tells the peer and ends the session and all its streams.
func (s *Session) Close() error {
	_ = s.send(frameGoAway, 0, nil)
	s.shutdown(ErrClosed)
	return nil
}

func (s *Session) shutdown(err error) {
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		return
	default:
	}
	if err == nil || errors.Is(err, io.EOF) {
		err = ErrClosed
	}
	s.err = err
	close(s.done)
	streams := s.streams
	s.streams = map[uint32]*Stream{}
	s.mu.Unlock()
	s.t.Close()
	for _, st := range streams {
		st.wake()
	}
}

// Done is closed when the session ends.
func (s *Session) Done() <-chan struct{} { return s.done }

// Err is why the session ended.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		return ErrClosed
	}
	return s.err
}

// NumStreams counts open streams.
func (s *Session) NumStreams() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.streams)
}

func (s *Session) remove(id uint32) {
	s.mu.Lock()
	delete(s.streams, id)
	s.mu.Unlock()
}

// Stream is one bidirectional byte stream. It implements net.Conn.
type Stream struct {
	s      *Session
	id     uint32
	Header Header

	mu        sync.Mutex
	rbuf      []byte
	recvFin   bool
	resetErr  error
	unacked   uint32 // bytes read but not yet credited back
	recvRoom  int64  // bytes the peer may still send
	sendRoom  int64  // bytes we may still send
	sentFin   bool
	closed    bool
	rDeadline time.Time
	wDeadline time.Time
	rWake     chan struct{}
	wWake     chan struct{}
}

func newStream(s *Session, id uint32, h Header) *Stream {
	return &Stream{s: s, id: id, Header: h, recvRoom: InitialWindow, sendRoom: InitialWindow,
		rWake: make(chan struct{}, 1), wWake: make(chan struct{}, 1)}
}

// ID is the stream ID.
func (st *Stream) ID() uint32 { return st.id }

// Session is the session the stream belongs to.
func (st *Stream) Session() *Session { return st.s }

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (st *Stream) wake() { signal(st.rWake); signal(st.wWake) }

// RemoteError is a stream reset by the peer.
type RemoteError struct{ Reason string }

func (e *RemoteError) Error() string { return "mux: stream reset by peer: " + e.Reason }

func (st *Stream) handle(typ byte, p []byte) {
	st.mu.Lock()
	switch typ {
	case frameData:
		if int64(len(p)) > st.recvRoom {
			st.mu.Unlock()
			st.reset("flow control violated")
			return
		}
		st.recvRoom -= int64(len(p))
		if st.closed {
			// Nobody will read: hand the credit straight back.
			st.recvRoom += int64(len(p))
			st.mu.Unlock()
			st.credit(uint32(len(p)))
			return
		}
		st.rbuf = append(st.rbuf, p...)
	case frameFin:
		st.recvFin = true
	case frameRst:
		st.resetErr = &RemoteError{Reason: string(p)}
	case frameWindow:
		if len(p) == 4 {
			st.sendRoom += int64(binary.BigEndian.Uint32(p))
		}
	}
	done := st.resetErr != nil || (st.recvFin && st.sentFin)
	st.mu.Unlock()
	st.wake()
	if done {
		st.s.remove(st.id)
	}
}

func (st *Stream) credit(n uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], n)
	_ = st.s.send(frameWindow, st.id, b[:])
}

// wait blocks until woken, the deadline passes or the session ends.
func (st *Stream) wait(c chan struct{}, deadline time.Time) error {
	var timer <-chan time.Time
	if !deadline.IsZero() {
		d := time.Until(deadline)
		if d <= 0 {
			return os.ErrDeadlineExceeded
		}
		t := time.NewTimer(d)
		defer t.Stop()
		timer = t.C
	}
	select {
	case <-c:
		return nil
	case <-timer:
		return os.ErrDeadlineExceeded
	case <-st.s.done:
		return nil
	}
}

func (st *Stream) sessionErr() error {
	select {
	case <-st.s.done:
		return st.s.Err()
	default:
		return nil
	}
}

// Read reads stream bytes; io.EOF after the peer's FIN.
func (st *Stream) Read(p []byte) (int, error) {
	for {
		st.mu.Lock()
		if len(st.rbuf) > 0 {
			n := copy(p, st.rbuf)
			st.rbuf = st.rbuf[n:]
			if len(st.rbuf) == 0 {
				st.rbuf = nil
			}
			st.unacked += uint32(n)
			var grant uint32
			// Credit goes back at half the window, or at a quarter once
			// the reader caught up: through the relay each WINDOW is a
			// billed message (a reply streaming in sent one every 16 KiB).
			if st.unacked >= InitialWindow/2 || (len(st.rbuf) == 0 && st.unacked >= InitialWindow/4) {
				grant, st.unacked = st.unacked, 0
				st.recvRoom += int64(grant)
			}
			st.mu.Unlock()
			if grant > 0 {
				st.credit(grant)
			}
			return n, nil
		}
		if st.resetErr != nil {
			err := st.resetErr
			st.mu.Unlock()
			return 0, err
		}
		if st.recvFin {
			st.mu.Unlock()
			return 0, io.EOF
		}
		if st.closed {
			st.mu.Unlock()
			return 0, net.ErrClosed
		}
		deadline := st.rDeadline
		st.mu.Unlock()
		if err := st.sessionErr(); err != nil {
			return 0, err
		}
		if err := st.wait(st.rWake, deadline); err != nil {
			return 0, err
		}
	}
}

// Write writes stream bytes, waiting for window credit as needed.
func (st *Stream) Write(p []byte) (int, error) {
	maxData := st.s.cfg.MaxFrame - headerLen
	written := 0
	for written < len(p) {
		st.mu.Lock()
		switch {
		case st.resetErr != nil:
			err := st.resetErr
			st.mu.Unlock()
			return written, err
		case st.closed || st.sentFin:
			st.mu.Unlock()
			return written, net.ErrClosed
		}
		if st.sendRoom <= 0 {
			deadline := st.wDeadline
			st.mu.Unlock()
			if err := st.sessionErr(); err != nil {
				return written, err
			}
			if err := st.wait(st.wWake, deadline); err != nil {
				return written, err
			}
			continue
		}
		n := len(p) - written
		if n > maxData {
			n = maxData
		}
		if int64(n) > st.sendRoom {
			n = int(st.sendRoom)
		}
		st.sendRoom -= int64(n)
		st.mu.Unlock()
		if err := st.s.send(frameData, st.id, p[written:written+n]); err != nil {
			return written, err
		}
		written += n
	}
	return written, nil
}

// CloseWrite sends FIN: the peer reads EOF; reading continues.
func (st *Stream) CloseWrite() error {
	st.mu.Lock()
	if st.sentFin || st.resetErr != nil {
		st.mu.Unlock()
		return nil
	}
	st.sentFin = true
	done := st.recvFin
	st.mu.Unlock()
	err := st.s.send(frameFin, st.id, nil)
	if done {
		st.s.remove(st.id)
	}
	return err
}

// Close ends both directions: FIN to the peer, and anything still arriving
// is discarded.
func (st *Stream) Close() error {
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return nil
	}
	st.closed = true
	drop := len(st.rbuf)
	st.rbuf = nil
	st.mu.Unlock()
	if drop > 0 {
		st.credit(uint32(drop))
	}
	err := st.CloseWrite()
	st.wake()
	return err
}

// Reset aborts the stream with a reason the peer sees.
func (st *Stream) Reset(reason string) { st.reset(reason) }

func (st *Stream) reset(reason string) {
	st.mu.Lock()
	if st.resetErr == nil {
		st.resetErr = fmt.Errorf("mux: stream reset: %s", reason)
	}
	st.closed = true
	st.mu.Unlock()
	_ = st.s.send(frameRst, st.id, []byte(reason))
	st.s.remove(st.id)
	st.wake()
}

// Addr is a mux stream address.
type Addr struct {
	Service string
	ID      uint32
}

func (Addr) Network() string  { return "paddock" }
func (a Addr) String() string { return fmt.Sprintf("%s#%d", a.Service, a.ID) }

func (st *Stream) LocalAddr() net.Addr  { return Addr{Service: st.Header.Service, ID: st.id} }
func (st *Stream) RemoteAddr() net.Addr { return Addr{Service: st.Header.Service, ID: st.id} }

func (st *Stream) SetDeadline(t time.Time) error {
	st.SetReadDeadline(t)
	return st.SetWriteDeadline(t)
}

func (st *Stream) SetReadDeadline(t time.Time) error {
	st.mu.Lock()
	st.rDeadline = t
	st.mu.Unlock()
	signal(st.rWake)
	return nil
}

func (st *Stream) SetWriteDeadline(t time.Time) error {
	st.mu.Lock()
	st.wDeadline = t
	st.mu.Unlock()
	signal(st.wWake)
	return nil
}

var _ net.Conn = (*Stream)(nil)
