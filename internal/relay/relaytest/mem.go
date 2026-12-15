package relaytest

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

// NewMem starts a fake relay that lives in memory: no listening socket,
// connections are net.Pipe pairs. Links reach it through the client its
// HTTPClient returns (set relay.DialClient to it). Everything it runs is
// in-process and blocks only on channels, so a test can run it inside a
// testing/synctest bubble and let an hour pass in a moment.
func NewMem() *Server {
	s := newServer()
	s.mem = &memListener{conns: make(chan net.Conn), done: make(chan struct{})}
	s.memSrv = &http.Server{Handler: http.HandlerFunc(s.serve)}
	go s.memSrv.Serve(s.mem)
	return s
}

// HTTPClient dials the in-memory relay (NewMem).
func (s *Server) HTTPClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return s.mem.dial(ctx) },
	}}
}

type memListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *memListener) dial(ctx context.Context) (net.Conn, error) {
	a, b := memPipe()
	select {
	case l.conns <- b:
		return a, nil
	case <-l.done:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *memListener) Addr() net.Addr { return memAddr{} }

type memAddr struct{}

func (memAddr) Network() string { return "mem" }
func (memAddr) String() string  { return "relay.mem:80" }

// memPipe is a connected pair of in-memory conns. Unlike net.Pipe, writes
// are buffered as a socket's are: the fake relay writes to one link while
// holding its lock, and a link may be writing to it at the same moment.
func memPipe() (net.Conn, net.Conn) {
	ab, ba := make(chan []byte, 4096), make(chan []byte, 4096)
	ad, bd := make(chan struct{}), make(chan struct{})
	a := &memConn{rx: ba, tx: ab, done: ad, peerDone: bd, dlCh: make(chan struct{})}
	b := &memConn{rx: ab, tx: ba, done: bd, peerDone: ad, dlCh: make(chan struct{})}
	return a, b
}

type memConn struct {
	rx, tx         chan []byte
	done, peerDone chan struct{}
	once           sync.Once
	rbuf           []byte

	mu     sync.Mutex
	readDL time.Time
	dlCh   chan struct{} // closed, and replaced, when readDL changes
}

func (c *memConn) Read(p []byte) (int, error) {
	for len(c.rbuf) == 0 {
		select {
		case b := <-c.rx:
			c.rbuf = b
			continue
		default:
		}
		c.mu.Lock()
		dl, changed := c.readDL, c.dlCh
		c.mu.Unlock()
		var timeout <-chan time.Time
		if !dl.IsZero() {
			d := time.Until(dl)
			if d <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			t := time.NewTimer(d)
			defer t.Stop()
			timeout = t.C
		}
		select {
		case b := <-c.rx:
			c.rbuf = b
		case <-c.done:
			return 0, net.ErrClosed
		case <-c.peerDone:
			select {
			case b := <-c.rx:
				c.rbuf = b
			default:
				return 0, io.EOF
			}
		case <-timeout:
			return 0, os.ErrDeadlineExceeded
		case <-changed:
		}
	}
	n := copy(p, c.rbuf)
	c.rbuf = c.rbuf[n:]
	return n, nil
}

func (c *memConn) Write(p []byte) (int, error) {
	b := append([]byte(nil), p...)
	select {
	case <-c.done:
		return 0, net.ErrClosed
	case <-c.peerDone:
		return 0, io.ErrClosedPipe
	default:
	}
	select {
	case c.tx <- b:
		return len(p), nil
	case <-c.done:
		return 0, net.ErrClosed
	case <-c.peerDone:
		return 0, io.ErrClosedPipe
	}
}

func (c *memConn) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func (c *memConn) LocalAddr() net.Addr  { return memAddr{} }
func (c *memConn) RemoteAddr() net.Addr { return memAddr{} }

func (c *memConn) SetDeadline(t time.Time) error { return c.SetReadDeadline(t) }

func (c *memConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDL = t
	close(c.dlCh)
	c.dlCh = make(chan struct{})
	c.mu.Unlock()
	return nil
}

func (c *memConn) SetWriteDeadline(time.Time) error { return nil }
