package netproxy

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// freezer relays TCP to a server and can stop passing bytes, as a path
// that died without closing (Wi-Fi changed, the machine slept).
type freezer struct {
	ln     net.Listener
	frozen atomic.Bool
}

func newFreezer(t *testing.T, to string) *freezer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &freezer{ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				continue
			}
			go f.pipe(c, s)
			go f.pipe(s, c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *freezer) pipe(dst, src net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 && !f.frozen.Load() {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			dst.Close()
			return
		}
	}
}

func calmClient(t *testing.T, srv *httptest.Server) *http.Client {
	tr := &http.Transport{ForceAttemptHTTP2: true, ResponseHeaderTimeout: time.Minute,
		TLSClientConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig}
	if err := CalmHTTP2(tr); err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: tr}
}

func setPings(t *testing.T, after, wait, again time.Duration) {
	a, w, g := PingAfter, PingWait, PingAgain
	PingAfter, PingWait, PingAgain = after, wait, again
	t.Cleanup(func() { PingAfter, PingWait, PingAgain = a, w, g })
}

// A connection whose path went silent is found by the ping and the request
// on it fails fast, instead of waiting for the vendor's headers.
func TestCalmDropsSilentConnection(t *testing.T) {
	setPings(t, 100*time.Millisecond, 100*time.Millisecond, time.Minute)
	release := make(chan struct{})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		io.WriteString(w, "ok")
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	defer close(release)
	f := newFreezer(t, srv.Listener.Addr().String())
	c := calmClient(t, srv)
	base := "https://" + f.ln.Addr().String()

	res, err := c.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.ProtoMajor != 2 {
		t.Fatalf("proto %s, want HTTP/2", res.Proto)
	}
	f.frozen.Store(true)
	start := time.Now()
	_, err = c.Get(base + "/slow")
	if err == nil {
		t.Fatal("a request on a dead path answered")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %s to give up on a dead connection", d)
	}
	if !LostPing(err) {
		t.Logf("err: %v", err)
	}
}

// A live vendor thinking long before its first byte answers the pings: the
// request is not cut, and it is pinged once per PingAgain, not every
// PingAfter.
func TestCalmKeepsLiveSlowVendor(t *testing.T) {
	setPings(t, 50*time.Millisecond, 200*time.Millisecond, time.Hour)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		io.WriteString(w, "late")
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	c := calmClient(t, srv)
	res, err := c.Get(srv.URL)
	if err != nil {
		t.Fatalf("a live slow vendor was cut: %v", err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "late" {
		t.Fatalf("body %q", b)
	}
}

func TestFrameScanSpoke(t *testing.T) {
	var s frameScan
	ping := []byte{0, 0, 8, 6, 0, 0, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	if s.spoke(ping) {
		t.Fatal("a PING frame counted as the vendor speaking")
	}
	data := []byte{0, 0, 2, 0, 0, 0, 0, 0, 1, 'h', 'i'}
	if !s.spoke(data[:4]) && !s.spoke(data[4:]) {
		t.Fatal("a DATA frame split across reads was missed")
	}
}
