package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/mux"
	"paddock/internal/pairing"
)

// Port forwarding: the stream service "forward" carries one TCP
// connection per stream to a port of the Hub machine's own loopback, or
// (relayed by the Hub) of a node's. The device opens a listener on its
// loopback and every connection it accepts becomes such a stream, so a
// dev server an agent started on the Hub (http://localhost:3000) opens
// in the browser of the computer in front of the user.
//
// The stream's OPEN header says where to:
//
//	meta: node  ""  the Hub itself, else one of its nodes by name
//	      host  127.0.0.1 | localhost | ::1
//	      port  "3000"
//	      check "1": only say whether the forward would be allowed
//
// The Hub answers one byte (forwardOK) and then the stream is the
// connection; a refusal resets the stream with the reason.
//
// Policy (CheckForward): full permission only; loopback targets only;
// ports below 1024 only when the Hub lists them (ForwardOptions.AllowPorts,
// PADDOCK_FORWARD_PORTS).

const forwardOK = 0x01

// ForwardTarget is where a forward goes: a port of a machine's own
// loopback. Node "" is the Hub itself.
type ForwardTarget struct {
	Node string `json:"node,omitempty"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

func (t ForwardTarget) String() string {
	s := net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	if t.Node != "" {
		s += " on " + t.Node
	}
	return s
}

func (t ForwardTarget) meta() map[string]string {
	return map[string]string{"node": t.Node, "host": t.Host, "port": strconv.Itoa(t.Port)}
}

func targetOf(meta map[string]string) (ForwardTarget, error) {
	port, err := strconv.Atoi(meta["port"])
	if err != nil {
		return ForwardTarget{}, errors.New("forward: no port")
	}
	return ForwardTarget{Node: meta["node"], Host: meta["host"], Port: port}, nil
}

// LoopbackHost reports whether host names a machine's own loopback: the
// only hosts a forward may reach.
func LoopbackHost(host string) bool {
	switch strings.ToLower(strings.Trim(host, "[]")) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// CheckForward is the forwarding policy: whether a device with perm may
// forward to t, given the low ports the Hub lists.
func CheckForward(perm pairing.Perm, t ForwardTarget, allowPorts []int) error {
	switch {
	case !perm.Allows(pairing.PermFull):
		return errors.New("forwarding a port needs full permission")
	case !LoopbackHost(t.Host):
		return fmt.Errorf("only the machine's own localhost can be forwarded, not %q", t.Host)
	case t.Port < 1 || t.Port > 65535:
		return fmt.Errorf("no port %d", t.Port)
	case t.Port < 1024 && !slices.Contains(allowPorts, t.Port):
		return fmt.Errorf("port %d is below 1024: the Hub forwards it only when it is listed in PADDOCK_FORWARD_PORTS", t.Port)
	}
	return nil
}

// ForwardPorts are the ports below 1024 the Hub's user listed for
// forwarding: PADDOCK_FORWARD_PORTS, e.g. "80,443".
func ForwardPorts() []int {
	var out []int
	for _, f := range strings.FieldsFunc(os.Getenv("PADDOCK_FORWARD_PORTS"), func(r rune) bool { return r == ',' || r == ' ' }) {
		if n, err := strconv.Atoi(f); err == nil && n > 0 && n < 65536 {
			out = append(out, n)
		}
	}
	return out
}

// ForwardOptions configure the Hub's forward service.
type ForwardOptions struct {
	// AllowPorts are the ports below 1024 that may be forwarded (none by
	// default).
	AllowPorts []int
	// DialNode connects to a loopback port of one of the Hub's nodes
	// (DialNodeTunnel over the Hub's agentd); nil: only the Hub's own
	// ports can be forwarded.
	DialNode func(ctx context.Context, t ForwardTarget) (net.Conn, error)
	// Dial connects on this machine; default a net.Dialer.
	Dial func(ctx context.Context, addr string) (net.Conn, error)
}

// ForwardService serves the "forward" stream service (register it with
// HandleStream(ServiceForward, pairing.PermFull, …)).
func ForwardService(o ForwardOptions) func(st *mux.Stream, dev *pairing.PairedDevice) {
	if o.Dial == nil {
		o.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}
	}
	return func(st *mux.Stream, dev *pairing.PairedDevice) {
		t, err := targetOf(st.Header.Meta)
		if err == nil {
			err = CheckForward(dev.Perm, t, o.AllowPorts)
		}
		if err == nil && t.Node != "" && o.DialNode == nil {
			err = errors.New("this Hub cannot forward its nodes' ports")
		}
		if err != nil {
			st.Reset(err.Error())
			return
		}
		if st.Header.Meta["check"] == "1" {
			_, _ = st.Write([]byte{forwardOK})
			st.Close()
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		var up net.Conn
		if t.Node == "" {
			up, err = DialLoopback(ctx, o.Dial, t.Host, t.Port)
		} else {
			up, err = o.DialNode(ctx, t)
		}
		cancel()
		if err != nil {
			st.Reset(err.Error())
			return
		}
		if _, err := st.Write([]byte{forwardOK}); err != nil {
			up.Close()
			return
		}
		Pipe(st, up)
	}
}

// DialLoopback connects to a loopback port: "localhost" is tried on IPv4
// and then IPv6, as servers listen on either.
func DialLoopback(ctx context.Context, dial func(ctx context.Context, addr string) (net.Conn, error), host string, port int) (net.Conn, error) {
	if !LoopbackHost(host) {
		return nil, fmt.Errorf("only the machine's own localhost can be forwarded, not %q", host)
	}
	hosts := []string{strings.Trim(host, "[]")}
	if strings.EqualFold(host, "localhost") {
		hosts = []string{"127.0.0.1", "::1"}
	}
	var conn net.Conn
	var err error
	for _, h := range hosts {
		if conn, err = dial(ctx, net.JoinHostPort(h, strconv.Itoa(port))); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

type closeWriter interface{ CloseWrite() error }

// Pipe copies between a and b until both directions end, then closes
// both.
func Pipe(a, b io.ReadWriteCloser) {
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

// TunnelUpgrade is the Upgrade token of the Hub agentd's node tunnel
// (POST /v1/nodes/{name}/tunnel?host=&port=, internal/nodes).
const TunnelUpgrade = "paddock-tunnel"

// DialNodeTunnel connects to a loopback port of one of the Hub's nodes
// through the Hub's agentd at agentdAddr, which relays over its
// connection to the node. Only this machine's own processes reach that
// endpoint: paired devices are refused it (AgentdPolicy) and go through
// the forward service, where the policy is.
func DialNodeTunnel(ctx context.Context, agentdAddr string, t ForwardTarget) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", agentdAddr)
	if err != nil {
		return nil, err
	}
	u := "http://" + agentdAddr + "/v1/nodes/" + url.PathEscape(t.Node) + "/tunnel?host=" + url.QueryEscape(t.Host) + "&port=" + strconv.Itoa(t.Port)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", TunnelUpgrade)
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
		res.Body.Close()
		conn.Close()
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return nil, errors.New(e.Error)
		}
		if res.StatusCode == http.StatusNotFound {
			return nil, ErrNoForward
		}
		return nil, fmt.Errorf("tunnel to %s: %s", t, res.Status)
	}
	_ = conn.SetDeadline(time.Time{})
	return &bufConn{Conn: conn, r: br}, nil
}

// bufConn reads through the reader that read the upgrade's response.
type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *bufConn) CloseWrite() error {
	if cw, ok := c.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return nil
}

// ── The device's side ───────────────────────────────────────

// ErrNoForward: the Hub (or its agentd) is older than port forwarding.
var ErrNoForward = errors.New("this Hub's Paddock is older and cannot forward ports yet: update Paddock on the Hub")

// Forward is a listener on this machine's loopback whose connections go
// to a port of the Hub's machine or of one of its nodes.
type Forward struct {
	ForwardTarget
	Local   int       `json:"local"` // the port on 127.0.0.1 of this machine
	Created time.Time `json:"created"`
	Conns   int       `json:"conns"`           // connections open now
	Error   string    `json:"error,omitempty"` // why the last connection failed
}

type forward struct {
	c       *Client
	t       ForwardTarget
	ln      net.Listener
	local   int
	created time.Time
	active  atomic.Int32

	mu    sync.Mutex
	err   string
	conns map[net.Conn]struct{}
}

type forwards struct {
	mu   sync.Mutex
	list map[int]*forward // by local port
}

// Forward opens a listener on 127.0.0.1 (a free port) whose connections
// go to t, or returns the one that goes there already. The Hub is asked
// first whether it allows the forward. Forwards last until CloseForward
// or Close.
func (c *Client) Forward(ctx context.Context, t ForwardTarget) (Forward, error) {
	if t.Host == "" {
		t.Host = "127.0.0.1"
	}
	if c.local && t.Node == "" {
		return Forward{}, errors.New("that port is on this machine already")
	}
	// What no Hub allows is refused here already; the rest (this device's
	// permission now, the low ports the Hub lists) the Hub decides.
	if err := CheckForward(pairing.PermFull, t, allPorts); err != nil {
		return Forward{}, err
	}
	c.fw.mu.Lock()
	for _, f := range c.fw.list {
		if f.t == t {
			c.fw.mu.Unlock()
			return f.info(), nil
		}
	}
	c.fw.mu.Unlock()
	if !c.local {
		st, err := c.openForward(ctx, t, true)
		if err != nil {
			return Forward{}, err
		}
		st.Close()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Forward{}, err
	}
	f := &forward{c: c, t: t, ln: ln, local: ln.Addr().(*net.TCPAddr).Port, created: time.Now(), conns: map[net.Conn]struct{}{}}
	c.fw.mu.Lock()
	// Two at once for the same target: keep the first.
	for _, old := range c.fw.list {
		if old.t == t {
			c.fw.mu.Unlock()
			ln.Close()
			return old.info(), nil
		}
	}
	if c.fw.list == nil {
		c.fw.list = map[int]*forward{}
	}
	c.fw.list[f.local] = f
	c.fw.mu.Unlock()
	go f.serve()
	return f.info(), nil
}

// allPorts lets every low port through CheckForward on the device's side:
// which of them are allowed is the Hub's to say.
var allPorts = func() []int {
	p := make([]int, 1023)
	for i := range p {
		p[i] = i + 1
	}
	return p
}()

// Forwards lists the open forwards, oldest first.
func (c *Client) Forwards() []Forward {
	c.fw.mu.Lock()
	defer c.fw.mu.Unlock()
	out := make([]Forward, 0, len(c.fw.list))
	for _, f := range c.fw.list {
		out = append(out, f.info())
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.Before(out[j].Created)
		}
		return out[i].Local < out[j].Local
	})
	return out
}

// CloseForward closes the forward listening on local and its connections.
func (c *Client) CloseForward(local int) error {
	c.fw.mu.Lock()
	f := c.fw.list[local]
	delete(c.fw.list, local)
	c.fw.mu.Unlock()
	if f == nil {
		return fmt.Errorf("no forward on port %d", local)
	}
	f.close()
	return nil
}

// CloseForwards closes every forward and its connections (Close does too).
func (c *Client) CloseForwards() { c.closeForwards() }

func (c *Client) closeForwards() {
	c.fw.mu.Lock()
	list := c.fw.list
	c.fw.list = nil
	c.fw.mu.Unlock()
	for _, f := range list {
		f.close()
	}
}

func (f *forward) info() Forward {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Forward{ForwardTarget: f.t, Local: f.local, Created: f.created, Conns: int(f.active.Load()), Error: f.err}
}

func (f *forward) close() {
	f.ln.Close()
	f.mu.Lock()
	for c := range f.conns {
		c.Close()
	}
	f.conns = nil
	f.mu.Unlock()
}

func (f *forward) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *forward) handle(conn net.Conn) {
	f.mu.Lock()
	if f.conns == nil { // closed
		f.mu.Unlock()
		conn.Close()
		return
	}
	f.conns[conn] = struct{}{}
	f.mu.Unlock()
	f.active.Add(1)
	defer func() {
		f.active.Add(-1)
		f.mu.Lock()
		delete(f.conns, conn)
		f.mu.Unlock()
		conn.Close()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	up, err := f.c.openForward(ctx, f.t, false)
	cancel()
	f.mu.Lock()
	f.err = ""
	if err != nil {
		f.err = err.Error()
	}
	f.mu.Unlock()
	if err != nil {
		return
	}
	Pipe(conn, up)
}

// DialForward opens one connection to t through the Hub, under the same
// policy as a forward, with no listener here: a program of this computer
// that talks to a port of the Hub's machine itself (the desktop's node
// reaches the Hub's dial-in port this way, over any route the device link
// takes, the relay's included).
func (c *Client) DialForward(ctx context.Context, t ForwardTarget) (net.Conn, error) {
	if t.Host == "" {
		t.Host = "127.0.0.1"
	}
	if err := CheckForward(pairing.PermFull, t, allPorts); err != nil {
		return nil, err
	}
	if c.local && t.Node == "" {
		return DialLoopback(ctx, func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}, t.Host, t.Port)
	}
	return c.openForward(ctx, t, false)
}

// openForward opens one connection to t: through the forward service, or
// on the Hub machine itself through its agentd's tunnel to the node.
func (c *Client) openForward(ctx context.Context, t ForwardTarget, check bool) (net.Conn, error) {
	if c.local {
		return DialNodeTunnel(ctx, c.agentdAddr, t)
	}
	meta := t.meta()
	if check {
		meta["check"] = "1"
	}
	var st *mux.Stream
	for attempt := 0; ; attempt++ {
		ms, err := c.session(ctx)
		if err != nil {
			return nil, err
		}
		if st, err = ms.Open(ctx, ServiceForward, meta); err == nil {
			break
		}
		if attempt > 0 {
			return nil, err
		}
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = st.SetReadDeadline(dl)
	}
	var ack [1]byte
	if _, err := io.ReadFull(st, ack[:]); err != nil || ack[0] != forwardOK {
		st.Close()
		var re *mux.RemoteError
		switch {
		case errors.As(err, &re) && strings.HasPrefix(re.Reason, "unknown service"):
			return nil, ErrNoForward
		case errors.As(err, &re) && re.Reason == "forbidden":
			return nil, errors.New("forwarding a port needs full permission")
		case errors.As(err, &re):
			return nil, errors.New(re.Reason)
		case err == nil:
			err = errors.New("forward: bad answer from the Hub")
		}
		return nil, err
	}
	_ = st.SetReadDeadline(time.Time{})
	return st, nil
}
