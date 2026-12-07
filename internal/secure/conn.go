package secure

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"

	"github.com/coder/websocket"
)

// MsgConn carries whole messages: a framed byte stream, a WebSocket, a
// relay channel. Implementations allow one reader and one writer at a time
// concurrently; Close unblocks both.
type MsgConn interface {
	ReadMsg() ([]byte, error)
	WriteMsg(p []byte) error
	Close() error
}

// MaxMsg is the largest message: Noise's limit.
const MaxMsg = 65535

// ErrTooLarge is returned for a message over MaxMsg.
var ErrTooLarge = errors.New("secure: message too large")

// Stream frames messages on a byte stream (a TCP connection) with a 2-byte
// big-endian length before each, the framing the Noise spec suggests.
func Stream(rw io.ReadWriteCloser) MsgConn { return &stream{rw: rw} }

type stream struct {
	rw  io.ReadWriteCloser
	wmu sync.Mutex
	hdr [2]byte
}

func (s *stream) ReadMsg() ([]byte, error) {
	if _, err := io.ReadFull(s.rw, s.hdr[:]); err != nil {
		return nil, err
	}
	p := make([]byte, binary.BigEndian.Uint16(s.hdr[:]))
	if _, err := io.ReadFull(s.rw, p); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return p, nil
}

func (s *stream) WriteMsg(p []byte) error {
	if len(p) > MaxMsg {
		return ErrTooLarge
	}
	b := make([]byte, 2+len(p))
	binary.BigEndian.PutUint16(b, uint16(len(p)))
	copy(b[2:], p)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.rw.Write(b)
	return err
}

func (s *stream) Close() error { return s.rw.Close() }

// RemoteAddr reports the peer address when the stream is a net.Conn.
func (s *stream) RemoteAddr() net.Addr {
	if c, ok := s.rw.(net.Conn); ok {
		return c.RemoteAddr()
	}
	return nil
}

// WebSocket carries one message per binary WebSocket message.
func WebSocket(c *websocket.Conn) MsgConn {
	ctx, cancel := context.WithCancel(context.Background())
	return &wsConn{c: c, ctx: ctx, cancel: cancel}
}

type wsConn struct {
	c      *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
}

func (w *wsConn) ReadMsg() ([]byte, error) {
	for {
		typ, p, err := w.c.Read(w.ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageBinary {
			return p, nil
		}
	}
}

func (w *wsConn) WriteMsg(p []byte) error {
	if len(p) > MaxMsg {
		return ErrTooLarge
	}
	return w.c.Write(w.ctx, websocket.MessageBinary, p)
}

func (w *wsConn) Close() error {
	w.cancel()
	return w.c.Close(websocket.StatusNormalClosure, "")
}

// Pipe returns two connected in-memory MsgConns (tests, in-process links).
func Pipe() (MsgConn, MsgConn) {
	ab, ba := make(chan []byte, 64), make(chan []byte, 64)
	done := make(chan struct{})
	var once sync.Once
	closer := func() { once.Do(func() { close(done) }) }
	return &pipe{in: ba, out: ab, done: done, close: closer}, &pipe{in: ab, out: ba, done: done, close: closer}
}

type pipe struct {
	in, out chan []byte
	done    chan struct{}
	close   func()
}

func (p *pipe) ReadMsg() ([]byte, error) {
	select {
	case m := <-p.in:
		return m, nil
	case <-p.done:
		// Drain what was sent before the close.
		select {
		case m := <-p.in:
			return m, nil
		default:
		}
		return nil, io.EOF
	}
}

func (p *pipe) WriteMsg(m []byte) error {
	if len(m) > MaxMsg {
		return ErrTooLarge
	}
	c := append([]byte(nil), m...)
	select {
	case <-p.done:
		return net.ErrClosed
	default:
	}
	select {
	case p.out <- c:
		return nil
	case <-p.done:
		return net.ErrClosed
	}
}

func (p *pipe) Close() error { p.close(); return nil }
