package agentd

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"github.com/coder/websocket"
)

// The terminal wire protocol. Over a WebSocket (agentd's local API):
// binary messages are terminal bytes — output from agentd, input to it —
// and text messages are JSON control messages (termControl). Over a raw
// byte stream (the Hub's "term" remote service) the same messages travel
// as frames: kind (1 byte: 0 data, 1 control) | length (u32, big-endian)
// | payload, and the client's first frame is a control message
// {"t":"open", ...} saying which terminal to attach.
//
// Control messages:
//
//	client → agentd  {"t":"resize","cols":120,"rows":40}
//	agentd → client  {"t":"hello","terminal":TermInfo,"readonly":false}  first
//	                 {"t":"resize","cols":…,"rows":…}  another viewer resized it
//	                 {"t":"exit","code":0}  the program ended; the stream closes
//	                 {"t":"error","message":"…"}
//	client → Hub     {"t":"open","session":"…","name":"agent","cols":…,"rows":…,
//	                  "create":true,"readonly":false}  (raw streams only)
type termControl struct {
	T        string    `json:"t"`
	Cols     int       `json:"cols,omitempty"`
	Rows     int       `json:"rows,omitempty"`
	Code     *int      `json:"code,omitempty"`
	Message  string    `json:"message,omitempty"`
	Terminal *TermInfo `json:"terminal,omitempty"`
	Readonly bool      `json:"readonly,omitempty"`
}

// openMsg is the first message of a raw stream to the Hub's "term" service.
type openMsg struct {
	T string `json:"t"` // "open"
	TermOpen
}

// ParseTermOpen reads an open message (raw streams).
func ParseTermOpen(b []byte) (TermOpen, error) {
	var m openMsg
	if err := json.Unmarshal(b, &m); err != nil || m.T != "open" {
		return TermOpen{}, errors.New(`terminal: want {"t":"open", ...} first`)
	}
	return m.TermOpen, nil
}

func (c termControl) json() []byte { return mustJSON(c) }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// TermOpen says which terminal to attach and how.
type TermOpen struct {
	Session string `json:"session,omitempty"`
	// Name is "agent" (the agent's own interface: terminal mode), "shell",
	// or a name for another shell. Default "agent".
	Name string `json:"name,omitempty"`
	// Cols and Rows are the viewer's size (the terminal takes it unless
	// the viewer is read-only).
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
	// NoCreate attaches only to a terminal that runs already (otherwise
	// it is started: for "agent", the session switches to terminal mode).
	NoCreate bool `json:"no_create,omitempty"`
	// Readonly watches without typing or resizing.
	Readonly bool `json:"readonly,omitempty"`
	// SignIn and Home start a machine terminal that signs a program in
	// (TermRequest's).
	SignIn string `json:"signin,omitempty"`
	Home   string `json:"home,omitempty"`
}

// Query is the WebSocket URL query for o.
func (o TermOpen) Query() url.Values {
	q := url.Values{}
	if o.Cols > 0 && o.Rows > 0 {
		q.Set("cols", strconv.Itoa(o.Cols))
		q.Set("rows", strconv.Itoa(o.Rows))
	}
	if o.NoCreate {
		q.Set("create", "0")
	}
	if o.Readonly {
		q.Set("readonly", "1")
	}
	if o.SignIn != "" {
		q.Set("signin", o.SignIn)
		q.Set("home", o.Home)
	}
	return q
}

func termOpenFrom(r *http.Request) TermOpen {
	q := r.URL.Query()
	o := TermOpen{Session: r.PathValue("id"), Name: r.PathValue("name")}
	o.Cols, _ = strconv.Atoi(q.Get("cols"))
	o.Rows, _ = strconv.Atoi(q.Get("rows"))
	o.NoCreate = q.Get("create") == "0" || q.Get("create") == "false"
	o.Readonly = q.Get("readonly") == "1" || q.Get("readonly") == "true"
	o.SignIn, o.Home = q.Get("signin"), q.Get("home")
	return o
}

// Message kinds of a TermMsgConn.
const (
	TermData    = 0
	TermControl = 1
)

// TermMsgConn carries terminal messages: a WebSocket or a framed stream.
type TermMsgConn interface {
	ReadMsg(ctx context.Context) (kind int, b []byte, err error)
	WriteMsg(ctx context.Context, kind int, b []byte) error
	Close() error
}

// WSMsgConn adapts a WebSocket.
func WSMsgConn(ws *websocket.Conn) TermMsgConn { return wsConn{ws} }

type wsConn struct{ ws *websocket.Conn }

func (c wsConn) ReadMsg(ctx context.Context) (int, []byte, error) {
	typ, b, err := c.ws.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	if typ == websocket.MessageText {
		return TermControl, b, nil
	}
	return TermData, b, nil
}

func (c wsConn) WriteMsg(ctx context.Context, kind int, b []byte) error {
	typ := websocket.MessageBinary
	if kind == TermControl {
		typ = websocket.MessageText
	}
	return c.ws.Write(ctx, typ, b)
}

func (c wsConn) Close() error { return c.ws.Close(websocket.StatusNormalClosure, "") }

// FramedMsgConn frames messages over a byte stream (kind | u32 length |
// payload).
func FramedMsgConn(rw io.ReadWriteCloser) TermMsgConn {
	return &framed{rw: rw, br: bufio.NewReaderSize(rw, 64<<10)}
}

type framed struct {
	rw io.ReadWriteCloser
	br *bufio.Reader
	wm sync.Mutex
}

const maxTermFrame = 4 << 20

func (f *framed) ReadMsg(context.Context) (int, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(f.br, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > maxTermFrame {
		return 0, nil, errors.New("terminal frame too large")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(f.br, b); err != nil {
		return 0, nil, err
	}
	return int(h[0]), b, nil
}

func (f *framed) WriteMsg(_ context.Context, kind int, b []byte) error {
	f.wm.Lock()
	defer f.wm.Unlock()
	var h [5]byte
	h[0] = byte(kind)
	binary.BigEndian.PutUint32(h[1:], uint32(len(b)))
	if _, err := f.rw.Write(append(h[:], b...)); err != nil {
		return err
	}
	return nil
}

func (f *framed) Close() error { return f.rw.Close() }

// ---- client ----

// TermConn is an attached terminal. It is an io.ReadWriteCloser with a
// Resize(cols, rows) method — the shape MyGo's terminal plugin takes as
// terminal.Options.Conn: Read returns the terminal's output (first the
// recent output it kept), Write types, Resize sets the size, Close
// detaches (the program keeps running).
type TermConn struct {
	mc     TermMsgConn
	ctx    context.Context
	cancel context.CancelFunc

	info     TermInfo
	readonly bool

	mu       sync.Mutex
	pending  []byte
	exitCode *int
	err      error
	onResize func(cols, rows int)
	data     chan []byte
	done     chan struct{}
}

// NewTermConn attaches over mc: it waits for agentd's hello.
func NewTermConn(ctx context.Context, mc TermMsgConn) (*TermConn, error) {
	kind, b, err := mc.ReadMsg(ctx)
	if err != nil {
		mc.Close()
		return nil, err
	}
	var c termControl
	if kind != TermControl || json.Unmarshal(b, &c) != nil {
		mc.Close()
		return nil, errors.New("terminal: unexpected first message")
	}
	if c.T == "error" {
		mc.Close()
		return nil, errors.New(c.Message)
	}
	if c.T != "hello" || c.Terminal == nil {
		mc.Close()
		return nil, fmt.Errorf("terminal: unexpected %q", c.T)
	}
	cctx, cancel := context.WithCancel(context.Background())
	tc := &TermConn{mc: mc, ctx: cctx, cancel: cancel, info: *c.Terminal, readonly: c.Readonly,
		data: make(chan []byte, 256), done: make(chan struct{})}
	go tc.loop()
	return tc, nil
}

// OpenTermStream attaches over a raw stream to the Hub's "term" service
// (remote.Client.Dial("term")): it sends the open message first.
func OpenTermStream(ctx context.Context, rw io.ReadWriteCloser, o TermOpen) (*TermConn, error) {
	mc := FramedMsgConn(rw)
	if err := mc.WriteMsg(ctx, TermControl, mustJSON(openMsg{T: "open", TermOpen: o})); err != nil {
		mc.Close()
		return nil, err
	}
	return NewTermConn(ctx, mc)
}

// DialTerminal attaches to a session's terminal through an agentd API
// (r.Base is http://host:port; r.HTTP's transport is used, so this works
// through any connection an agentd.Remote works through).
func DialTerminal(ctx context.Context, r *Remote, o TermOpen) (*TermConn, error) {
	mc, err := DialTermWS(ctx, r, o)
	if err != nil {
		return nil, err
	}
	return NewTermConn(ctx, mc)
}

func (c *TermConn) loop() {
	defer close(c.done)
	defer close(c.data)
	for {
		kind, b, err := c.mc.ReadMsg(c.ctx)
		if err != nil {
			c.mu.Lock()
			if c.err == nil {
				c.err = err
			}
			c.mu.Unlock()
			return
		}
		if kind == TermData {
			select {
			case c.data <- b:
			case <-c.ctx.Done():
				return
			}
			continue
		}
		var m termControl
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.T {
		case "exit":
			c.mu.Lock()
			c.exitCode = m.Code
			c.err = io.EOF
			c.mu.Unlock()
			return
		case "resize":
			c.mu.Lock()
			c.info.Cols, c.info.Rows = m.Cols, m.Rows
			f := c.onResize
			c.mu.Unlock()
			if f != nil {
				f(m.Cols, m.Rows)
			}
		case "error":
			c.mu.Lock()
			c.err = errors.New(m.Message)
			c.mu.Unlock()
		}
	}
}

// Read returns the terminal's output; io.EOF once the program exited
// (see ExitCode) or the connection ended.
func (c *TermConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		c.mu.Unlock()
		return n, nil
	}
	c.mu.Unlock()
	b, ok := <-c.data
	if !ok {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.err == nil || c.exitCode != nil || errors.Is(c.err, context.Canceled) || websocket.CloseStatus(c.err) == websocket.StatusNormalClosure {
			return 0, io.EOF
		}
		return 0, c.err
	}
	n := copy(p, b)
	if n < len(b) {
		c.mu.Lock()
		c.pending = append(c.pending, b[n:]...)
		c.mu.Unlock()
	}
	return n, nil
}

// Write types p into the terminal (ignored by agentd when read-only).
func (c *TermConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := c.mc.WriteMsg(c.ctx, TermData, append([]byte(nil), p...)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Resize asks for a new size in cells.
func (c *TermConn) Resize(cols, rows int) error {
	return c.mc.WriteMsg(c.ctx, TermControl, termControl{T: "resize", Cols: cols, Rows: rows}.json())
}

// OnResize sets a function told when another viewer resized the
// terminal (for MyGo's ResizeByConn: call term.Resize there).
func (c *TermConn) OnResize(f func(cols, rows int)) {
	c.mu.Lock()
	c.onResize = f
	c.mu.Unlock()
}

// Info describes the terminal as it was when attached (size kept up to
// date).
func (c *TermConn) Info() TermInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// Readonly reports whether this viewer may only watch.
func (c *TermConn) Readonly() bool { return c.readonly }

// ExitCode is the program's exit code once it exited.
func (c *TermConn) ExitCode() (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.exitCode == nil {
		return 0, false
	}
	return *c.exitCode, true
}

// Done is closed when the connection ends.
func (c *TermConn) Done() <-chan struct{} { return c.done }

// Close detaches; the terminal keeps running.
func (c *TermConn) Close() error {
	err := c.mc.Close()
	c.cancel()
	return err
}
