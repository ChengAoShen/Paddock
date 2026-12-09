package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
)

// RPCError is a JSON-RPC error, returned by calls the peer refused and
// sent back for requests this side refuses.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if len(e.Data) > 0 && string(e.Data) != "null" {
		return fmt.Sprintf("acp error %d: %s (%s)", e.Code, e.Message, e.Data)
	}
	return fmt.Sprintf("acp error %d: %s", e.Code, e.Message)
}

// IsCode reports whether err is an RPCError with code.
func IsCode(err error, code int) bool {
	var e *RPCError
	return errors.As(err, &e) && e.Code == code
}

// ErrClosed is returned by calls made after the connection ended.
var ErrClosed = errors.New("acp: connection closed")

// message is any JSON-RPC 2.0 message; which fields are set tells requests,
// notifications and responses apart.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

func (m *message) hasID() bool { return len(m.ID) > 0 && string(m.ID) != "null" }

// Handlers serve what the peer sends. Request runs on its own goroutine and
// may block; Notify runs on the read loop, in order, and must not block.
type Handlers struct {
	Request func(ctx context.Context, method string, params json.RawMessage) (any, error)
	Notify  func(method string, params json.RawMessage)
}

// Conn is a JSON-RPC 2.0 connection over newline-delimited JSON, the ACP
// stdio transport.
type Conn struct {
	w   io.Writer
	wmu sync.Mutex
	h   Handlers

	next    atomic.Int64
	mu      sync.Mutex
	pending map[string]chan *message
	serving map[string]context.CancelFunc // incoming requests, for $/cancel_request
	done    chan struct{}
	err     error
}

// NewConn starts reading r; it serves requests with h and writes to w.
func NewConn(r io.Reader, w io.Writer, h Handlers) *Conn {
	c := &Conn{w: w, h: h, pending: map[string]chan *message{}, serving: map[string]context.CancelFunc{}, done: make(chan struct{})}
	go c.read(r)
	return c
}

// Done is closed when the peer's output ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended.
func (c *Conn) Err() error {
	<-c.done
	return c.err
}

func (c *Conn) read(r io.Reader) {
	br := bufio.NewReaderSize(r, 1<<16)
	var err error
	for {
		var line []byte
		line, err = br.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			c.dispatch(line)
		}
		if err != nil {
			break
		}
	}
	if errors.Is(err, io.EOF) {
		err = ErrClosed
	}
	c.mu.Lock()
	c.err = err
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	for _, cancel := range c.serving {
		cancel()
	}
	c.mu.Unlock()
	close(c.done)
}

func (c *Conn) dispatch(line []byte) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		_ = c.write(message{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: CodeParseError, Message: err.Error()}})
		return
	}
	switch {
	case m.Method != "" && m.hasID():
		ctx, cancel := context.WithCancel(context.Background())
		key := string(m.ID)
		c.mu.Lock()
		c.serving[key] = cancel
		c.mu.Unlock()
		go func() {
			defer func() {
				c.mu.Lock()
				delete(c.serving, key)
				c.mu.Unlock()
				cancel()
			}()
			c.serve(ctx, &m)
		}()
	case m.Method == "$/cancel_request":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		_ = json.Unmarshal(m.Params, &p)
		c.mu.Lock()
		if cancel := c.serving[string(p.RequestID)]; cancel != nil {
			cancel()
		}
		c.mu.Unlock()
	case m.Method != "":
		if c.h.Notify != nil {
			c.h.Notify(m.Method, m.Params)
		}
	case m.hasID():
		c.mu.Lock()
		ch := c.pending[string(m.ID)]
		delete(c.pending, string(m.ID))
		c.mu.Unlock()
		if ch != nil {
			ch <- &m
		}
	}
}

func (c *Conn) serve(ctx context.Context, m *message) {
	var res any
	err := &RPCError{Code: CodeMethodNotFound, Message: "method not found: " + m.Method}
	if c.h.Request != nil {
		var e error
		res, e = c.h.Request(ctx, m.Method, m.Params)
		err = nil
		if e != nil {
			if !errors.As(e, &err) {
				err = &RPCError{Code: CodeInternal, Message: e.Error()}
			}
		}
	}
	if err != nil {
		_ = c.write(message{JSONRPC: "2.0", ID: m.ID, Error: err})
		return
	}
	b, e := json.Marshal(res)
	if e != nil {
		_ = c.write(message{JSONRPC: "2.0", ID: m.ID, Error: &RPCError{Code: CodeInternal, Message: e.Error()}})
		return
	}
	// A result must be present even when it is null.
	_ = c.write(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
	}{"2.0", m.ID, b})
}

func (c *Conn) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(b)
	return err
}

// Call sends a request and decodes the result into out (which may be nil).
// If ctx ends first the peer is told with $/cancel_request.
func (c *Conn) Call(ctx context.Context, method string, params, out any) error {
	return c.call(ctx, method, params, out, nil)
}

// call is Call; sent, when not nil, runs once the request is written.
func (c *Conn) call(ctx context.Context, method string, params, out any, sent func()) error {
	id := strconv.FormatInt(c.next.Add(1), 10)
	ch := make(chan *message, 1)
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return ErrClosed
	default:
	}
	c.pending[id] = ch
	c.mu.Unlock()
	p, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if err := c.write(message{JSONRPC: "2.0", ID: json.RawMessage(id), Method: method, Params: p}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}
	if sent != nil {
		sent()
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return fmt.Errorf("%s: %w", method, ErrClosed)
		}
		if m.Error != nil {
			return m.Error
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		_ = c.Notify("$/cancel_request", map[string]json.RawMessage{"requestId": json.RawMessage(id)})
		return ctx.Err()
	}
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	p, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.write(message{JSONRPC: "2.0", Method: method, Params: p})
}
