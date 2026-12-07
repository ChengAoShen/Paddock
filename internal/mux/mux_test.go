package mux

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"paddock/internal/secure"
)

type pipeT struct{ secure.MsgConn }

func (p pipeT) Send(b []byte) error   { return p.WriteMsg(b) }
func (p pipeT) Recv() ([]byte, error) { return p.ReadMsg() }
func pair(t *testing.T, cfgs ...Config) (*Session, *Session) {
	a, b := secure.Pipe()
	var ca, cb Config
	if len(cfgs) == 2 {
		ca, cb = cfgs[0], cfgs[1]
	}
	ca.Client = true
	c, s := New(pipeT{a}, ca), New(pipeT{b}, cb)
	t.Cleanup(func() { c.Close(); s.Close() })
	return c, s
}

func echoServer(s *Session) {
	for {
		st, err := s.Accept()
		if err != nil {
			return
		}
		go func() {
			io.Copy(st, st)
			st.Close()
		}()
	}
}

func TestStreamsEcho(t *testing.T) {
	c, s := pair(t)
	go echoServer(s)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, err := c.Open(context.Background(), "echo", map[string]string{"n": "x"})
			if err != nil {
				t.Error(err)
				return
			}
			msg := make([]byte, 100_000+i*1000)
			rand.Read(msg)
			go func() { st.Write(msg); st.CloseWrite() }()
			got, err := io.ReadAll(st)
			if err != nil || !bytes.Equal(got, msg) {
				t.Errorf("stream %d: %v len %d", i, err, len(got))
			}
			st.Close()
		}(i)
	}
	wg.Wait()
	deadline := time.Now().Add(time.Second)
	for c.NumStreams() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := c.NumStreams(); n != 0 {
		t.Fatalf("%d streams leaked", n)
	}
}

func TestFlowControlBoundsBuffering(t *testing.T) {
	c, s := pair(t)
	st, _ := c.Open(context.Background(), "slow", nil)
	in, _ := s.Accept()
	wrote := make(chan int, 1)
	go func() {
		n, _ := st.Write(make([]byte, 4*InitialWindow))
		wrote <- n
	}()
	time.Sleep(100 * time.Millisecond)
	in.mu.Lock()
	buffered := len(in.rbuf)
	in.mu.Unlock()
	if buffered > InitialWindow {
		t.Fatalf("receiver buffered %d > window", buffered)
	}
	select {
	case <-wrote:
		t.Fatal("writer was not held back by the window")
	default:
	}
	// A slow stream does not block others.
	other, _ := c.Open(context.Background(), "other", nil)
	other.Write([]byte("hi"))
	o, _ := s.Accept()
	buf := make([]byte, 2)
	if _, err := io.ReadFull(o, buf); err != nil || string(buf) != "hi" {
		t.Fatal("other stream stalled", err)
	}
	// Draining lets the writer finish.
	got, _ := io.ReadAll(io.LimitReader(in, 4*InitialWindow))
	if len(got) != 4*InitialWindow || <-wrote != 4*InitialWindow {
		t.Fatal("drain")
	}
}

func TestResetAndDeadline(t *testing.T) {
	c, s := pair(t)
	go func() {
		st, _ := s.Accept()
		st.Reset("forbidden")
	}()
	st, _ := c.Open(context.Background(), "nope", nil)
	_, err := st.Read(make([]byte, 1))
	var re *RemoteError
	if !errors.As(err, &re) || re.Reason != "forbidden" {
		t.Fatalf("reset: %v", err)
	}
	st2, _ := c.Open(context.Background(), "quiet", nil)
	st2.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
	_, err = st2.Read(make([]byte, 1))
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("deadline: %v", err)
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatal("deadline error is not a net timeout")
	}
}

func TestMessagesAndPing(t *testing.T) {
	got := make(chan string, 1)
	c, _ := pair(t, Config{}, Config{OnMessage: func(p []byte) { got <- string(p) }})
	if err := c.SendMessage([]byte(`{"t":"hello"}`)); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m != `{"t":"hello"}` {
		t.Fatal(m)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestIdleTimeout(t *testing.T) {
	a, b := secure.Pipe()
	c := New(pipeT{a}, Config{Client: true, KeepAlive: 10 * time.Millisecond, Idle: 50 * time.Millisecond})
	defer c.Close()
	// b never answers: nobody reads it.
	_ = b
	select {
	case <-c.Done():
		if !errors.Is(c.Err(), ErrTimeout) {
			t.Fatal(c.Err())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("idle session not closed")
	}
}

func TestPeerCloseEndsStreams(t *testing.T) {
	c, s := pair(t)
	st, _ := c.Open(context.Background(), "x", nil)
	s.Accept()
	s.Close()
	if _, err := st.Read(make([]byte, 1)); err == nil {
		t.Fatal("read after peer close")
	}
	if _, err := c.Open(context.Background(), "y", nil); err == nil {
		t.Fatal("open after close")
	}
}

type listener struct{ s *Session }

func (l listener) Accept() (net.Conn, error) { return l.s.Accept() }
func (l listener) Close() error              { return l.s.Close() }
func (l listener) Addr() net.Addr            { return Addr{} }

func TestHTTPOverMux(t *testing.T) {
	c, s := pair(t)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello " + r.URL.Path))
	})}
	go srv.Serve(listener{s})
	defer srv.Close()
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return c.Open(ctx, addr, nil)
	}}}
	for i := 0; i < 5; i++ {
		resp, err := hc.Get("http://agentd/v1/x")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "hello /v1/x" {
			t.Fatal(string(b))
		}
	}
}
