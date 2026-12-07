package nodes

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// chanConn makes an SSH channel a net.Conn.
type chanConn struct {
	ssh.Channel
}

type chanAddr string

func (a chanAddr) Network() string { return "ssh" }
func (a chanAddr) String() string  { return string(a) }

func (c chanConn) LocalAddr() net.Addr              { return chanAddr("uplink") }
func (c chanConn) RemoteAddr() net.Addr             { return chanAddr("uplink") }
func (c chanConn) SetDeadline(time.Time) error      { return nil }
func (c chanConn) SetReadDeadline(time.Time) error  { return nil }
func (c chanConn) SetWriteDeadline(time.Time) error { return nil }

// chanListener accepts channels of one type as connections.
type chanListener struct {
	ch   <-chan ssh.NewChannel
	once sync.Once
	done chan struct{}
}

func newChanListener(ch <-chan ssh.NewChannel) *chanListener {
	return &chanListener{ch: ch, done: make(chan struct{})}
}

func (l *chanListener) Accept() (net.Conn, error) {
	for {
		select {
		case nc, ok := <-l.ch:
			if !ok {
				return nil, net.ErrClosed
			}
			c, reqs, err := nc.Accept()
			if err != nil {
				continue
			}
			go ssh.DiscardRequests(reqs)
			return chanConn{c}, nil
		case <-l.done:
			return nil, net.ErrClosed
		}
	}
}

func (l *chanListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *chanListener) Addr() net.Addr { return chanAddr("uplink") }

type closeWriter interface{ CloseWrite() error }

// pipe copies between a and b until both directions end.
func pipe(a, b io.ReadWriteCloser) {
	var wg sync.WaitGroup
	cp := func(dst, src io.ReadWriteCloser) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(closeWriter); ok {
			_ = cw.CloseWrite()
		} else {
			_ = dst.Close()
		}
	}
	wg.Add(2)
	go cp(a, b)
	go cp(b, a)
	wg.Wait()
	a.Close()
	b.Close()
}

// fileVersion is a binary's build id: the first 12 hex digits of its
// SHA-256.
func fileVersion(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

var (
	selfOnce    sync.Once
	selfVersion string
)

// SelfVersion is this executable's build id.
func SelfVersion() string {
	selfOnce.Do(func() {
		if exe, err := os.Executable(); err == nil {
			selfVersion, _ = fileVersion(exe)
		}
	})
	return selfVersion
}

// loadAvg is the 1-minute load average, 0 where unknown.
func loadAvg() float64 {
	var s string
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			return 0
		}
		s = string(b)
	case "darwin", "freebsd", "openbsd", "netbsd":
		out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output()
		if err != nil {
			return 0
		}
		s = strings.Trim(strings.TrimSpace(string(out)), "{} ")
	default:
		return 0
	}
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

var errNoUplink = errors.New("not connected to the Hub")
