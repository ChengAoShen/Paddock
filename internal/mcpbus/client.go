package mcpbus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Environment the server reads (agentd sets it in the McpServer entry).
const (
	EnvURL     = "PADDOCK_AGENTD"    // agentd's base URL, e.g. http://127.0.0.1:3536
	EnvSession = "PADDOCK_SESSION"   // the agent session this server belongs to
	EnvToken   = "PADDOCK_BUS_TOKEN" // proves it to agentd
	// EnvRole is "secretary" for the Hub's secretary, which gets its own
	// tools (SecretaryTools) instead of the team's.
	EnvRole = "PADDOCK_BUS_ROLE"
	// EnvWeb is "own" for a program with web search and fetch of its own
	// (OwnWeb): web_search and web_fetch are left out of its tools.
	EnvWeb = "PADDOCK_BUS_WEB"
)

// Main runs the server on stdin/stdout, forwarding calls to agentd.
func Main() error {
	base, session, token := os.Getenv(EnvURL), os.Getenv(EnvSession), os.Getenv(EnvToken)
	if base == "" || session == "" {
		return fmt.Errorf("mcpbus: %s and %s must be set", EnvURL, EnvSession)
	}
	hc := &http.Client{} // calls may block (wait_for_message); the caller's context bounds them
	post := func(ctx context.Context, tool string, args json.RawMessage) (Result, error) {
		body, _ := json.Marshal(map[string]any{"tool": tool, "arguments": args})
		req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/v1/bus/call", bytes.NewReader(body))
		if err != nil {
			return Result{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Paddock-Session", session)
		res, err := hc.Do(req)
		if err != nil {
			return Result{}, fmt.Errorf("paddock agentd unreachable: %w", err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
		if res.StatusCode != http.StatusOK {
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(b, &e) == nil && e.Error != "" {
				return Errorf("%s", e.Error), nil
			}
			return Errorf("agentd: %s", res.Status), nil
		}
		var r Result
		if err := json.Unmarshal(b, &r); err != nil {
			return Result{}, err
		}
		return r, nil
	}
	changed := make(chan struct{}, 1)
	br := newBrowserBus(os.Getenv(EnvBrowser), post, changed) // browser.go
	call := func(ctx context.Context, tool string, args json.RawMessage) (Result, error) {
		if br.handles(tool) {
			return br.call(ctx, tool, args)
		}
		if tool != "wait_for_message" {
			return post(ctx, tool, args)
		}
		return waitRetrying(ctx, args, post)
	}
	if os.Getenv(EnvRole) == "secretary" {
		return Serve(context.Background(), os.Stdin, os.Stdout, "paddock", "0.3", SecretaryTools(), call)
	}
	go br.watch(toolsetPoll)
	ownWeb := os.Getenv(EnvWeb) == "own"
	set := func() string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := post(ctx, ToolsetCall, json.RawMessage(`{}`))
		if err != nil || r.IsError {
			return SetTeam // an agentd that cannot say: every tool, as before
		}
		return r.Joined()
	}
	var mu sync.Mutex
	cur := set()
	if cur == SetSolo {
		go watchSet(set, toolsetPoll, func(s string) {
			mu.Lock()
			cur = s
			mu.Unlock()
			changed <- struct{}{}
		})
	}
	tools := func() []Tool {
		mu.Lock()
		now := cur
		mu.Unlock()
		return append(ToolsOf(now, ownWeb), br.tools()...)
	}
	return ServeDynamic(context.Background(), os.Stdin, os.Stdout, "paddock", "0.3", tools, call, changed)
}

// toolsetPoll is how often an agent on its own asks whether it has a
// teammate yet.
var toolsetPoll = 10 * time.Second

// watchSet asks set every period until the session is in a team, then
// tells to once and stops: a team's tools are not taken away again.
func watchSet(set func() string, period time.Duration, to func(string)) {
	for {
		time.Sleep(period)
		if s := set(); s == SetTeam {
			to(s)
			return
		}
	}
}

// Client is a minimal MCP client over a child process's stdio.
type Client struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	mu    sync.Mutex
	next  atomic.Int64
	wait  map[int64]chan rpcMsg
	done  chan struct{}
	Tools []Tool
	// Changed receives a value at each notifications/tools/list_changed.
	Changed chan struct{}
}

// Dial starts command with args and env (added to this process's) and
// initializes the MCP session.
func Dial(ctx context.Context, command string, args []string, env []string) (*Client, error) {
	cmd := proc.Hide(exec.Command(command, args...))
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Client{cmd: cmd, in: in, wait: map[int64]chan rpcMsg{}, done: make(chan struct{}), Changed: make(chan struct{}, 4)}
	go c.read(out)
	var init json.RawMessage
	if err := c.call(ctx, "initialize", map[string]any{"protocolVersion": ProtocolVersion, "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "paddock-test", "version": "0"}}, &init); err != nil {
		c.Close()
		return nil, err
	}
	_ = c.notify("notifications/initialized", map[string]any{})
	if err := c.ListTools(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// ListTools asks the server for its tools again (into Tools).
func (c *Client) ListTools(ctx context.Context) error {
	var tl struct {
		Tools []Tool `json:"tools"`
	}
	if err := c.call(ctx, "tools/list", map[string]any{}, &tl); err != nil {
		return err
	}
	c.Tools = tl.Tools
	return nil
}

func (c *Client) read(r io.Reader) {
	defer close(c.done)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m rpcMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Method == "notifications/tools/list_changed" {
			select {
			case c.Changed <- struct{}{}:
			default:
			}
			continue
		}
		if len(m.ID) == 0 {
			continue
		}
		var id int64
		_ = json.Unmarshal(m.ID, &id)
		c.mu.Lock()
		ch := c.wait[id]
		delete(c.wait, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

func (c *Client) write(m rpcMsg) error {
	m.JSONRPC = "2.0"
	b, _ := json.Marshal(m)
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.in.Write(append(b, '\n'))
	return err
}

func (c *Client) notify(method string, params any) error {
	p, _ := json.Marshal(params)
	return c.write(rpcMsg{Method: method, Params: p})
}

func (c *Client) call(ctx context.Context, method string, params, out any) error {
	id := c.next.Add(1)
	ch := make(chan rpcMsg, 1)
	c.mu.Lock()
	c.wait[id] = ch
	c.mu.Unlock()
	p, _ := json.Marshal(params)
	idb, _ := json.Marshal(id)
	if err := c.write(rpcMsg{ID: idb, Method: method, Params: p}); err != nil {
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("mcp %s: %s", method, m.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-c.done:
		return errors.New("mcp server exited")
	case <-ctx.Done():
		_ = c.notify("notifications/cancelled", map[string]any{"requestId": id})
		return ctx.Err()
	}
}

// Call runs a tool.
func (c *Client) Call(ctx context.Context, tool string, args any) (Result, error) {
	var r Result
	err := c.call(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &r)
	return r, err
}

// Close stops the server.
func (c *Client) Close() error {
	c.in.Close()
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
		_ = c.cmd.Process.Kill()
	}
	return c.cmd.Wait()
}

// Joined returns a result's text items joined by newlines.
func (r Result) Joined() string {
	var parts []string
	for _, c := range r.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// waitRetrying runs wait_for_message, calling again for the rest of its
// timeout when the connection to agentd breaks: on a node that lost its
// link to the Hub, the node holds new connections until the Hub is back,
// and the Hub leaves messages unread when the waiting caller is gone. So
// the wait carries on across a reconnection instead of failing.
func waitRetrying(ctx context.Context, args json.RawMessage, post func(context.Context, string, json.RawMessage) (Result, error)) (Result, error) {
	var a map[string]any
	if json.Unmarshal(args, &a) != nil || a == nil {
		a = map[string]any{}
	}
	secs, _ := a["timeout_seconds"].(float64)
	if secs <= 0 {
		secs = 50
	}
	deadline := time.Now().Add(time.Duration(min(secs, 600)) * time.Second)
	r, err := post(ctx, "wait_for_message", args)
	for err != nil && ctx.Err() == nil {
		left := time.Until(deadline)
		if left < time.Second {
			break
		}
		select {
		case <-ctx.Done():
			return r, err
		case <-time.After(time.Second):
		}
		a["timeout_seconds"] = max(int((left - time.Second).Seconds()), 1)
		b, _ := json.Marshal(a)
		r, err = post(ctx, "wait_for_message", b)
	}
	return r, err
}
