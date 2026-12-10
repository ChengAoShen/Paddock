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
	"paddock/internal/proc"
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
//
// It is cached for a few seconds: every status of the nodes asks for it,
// and on macOS it used to fork sysctl each time.
func loadAvg() float64 {
	loadMu.Lock()
	defer loadMu.Unlock()
	if time.Since(loadAt) < 5*time.Second {
		return loadVal
	}
	loadAt = time.Now()
	loadVal = readLoadAvg()
	return loadVal
}

var (
	loadMu  sync.Mutex
	loadAt  time.Time
	loadVal float64
)

func readLoadAvg() float64 {
	if v, ok := sysLoadAvg(); ok {
		return v
	}
	var s string
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			return 0
		}
		s = string(b)
	case "darwin", "freebsd", "openbsd", "netbsd":
		out, err := proc.Hide(exec.Command("sysctl", "-n", "vm.loadavg")).Output()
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

var (
	memMu   sync.Mutex
	memAt   time.Time
	memUsed float64
	memTot  uint64
)

// memory is the fraction of physical memory in use and the total in
// bytes (0, 0 where unknown); cached for a few seconds.
func memory() (used float64, total uint64) {
	memMu.Lock()
	defer memMu.Unlock()
	if time.Since(memAt) < 5*time.Second {
		return memUsed, memTot
	}
	memAt = time.Now()
	memUsed, memTot = readMemory()
	return memUsed, memTot
}

func readMemory() (float64, uint64) {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return 0, 0
		}
		kv := map[string]uint64{}
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			f := strings.Fields(v)
			if len(f) > 0 {
				n, _ := strconv.ParseUint(f[0], 10, 64)
				kv[k] = n * 1024
			}
		}
		total, avail := kv["MemTotal"], kv["MemAvailable"]
		if total == 0 || avail > total {
			return 0, total
		}
		return float64(total-avail) / float64(total), total
	case "darwin":
		out, err := proc.Hide(exec.Command("sysctl", "-n", "hw.memsize")).Output()
		if err != nil {
			return 0, 0
		}
		total, _ := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
		vm, err := proc.Hide(exec.Command("vm_stat")).Output()
		if err != nil || total == 0 {
			return 0, total
		}
		page := uint64(4096)
		var free uint64
		for _, line := range strings.Split(string(vm), "\n") {
			if _, after, ok := strings.Cut(line, "page size of "); ok {
				if f := strings.Fields(after); len(f) > 0 {
					if n, err := strconv.ParseUint(f[0], 10, 64); err == nil {
						page = n
					}
				}
				continue
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			switch strings.TrimSpace(k) {
			case "Pages free", "Pages inactive", "Pages speculative", "Pages purgeable":
				n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), "."), 10, 64)
				free += n
			}
		}
		if free*page > total {
			return 0, total
		}
		return float64(total-free*page) / float64(total), total
	}
	return 0, 0
}
