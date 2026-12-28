package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"sync"
	"time"
)

// EnvHome is the Paddock home whose browser `paddock mcp-browser` drives
// (agentd sets it for each session's `browser` MCP server).
const EnvHome = "PADDOCK_BROWSER_HOME"

// MCPPackage is the MCP server run for agents: Microsoft's Playwright MCP,
// pinned to the version Paddock was tested with (0.0.86, 2026-12-09).
// Unpinned, npx asked npm for the newest at every session's start, and
// with the network down or a dead proxy the program waited about 70 s
// for that (Claude Code, Codex, Goose).
const MCPPackage = "@playwright/mcp@0.0.86"

// MCPBin is Playwright MCP's own executable: used when installed.
const MCPBin = "playwright-mcp"

// startBound is how long the agent is kept waiting for Playwright MCP's
// answer to initialize: past it the agent is told the server is there
// with no tools (as when Node.js is missing), so a download that cannot
// finish delays nothing else. A cached copy answers in a second or two.
var startBound = 20 * time.Second

// ErrNoNode is returned when npx, needed to run Playwright MCP, is missing.
var ErrNoNode = errors.New("the browser tools need Node.js (npx), which is not installed: install Node.js from nodejs.org")

// MCPCommand is the command line of Playwright MCP attached to the
// browser over CDP.
func (b *Browser) MCPCommand() []string { return b.MCPCommandFor("") }

// MCPCommandFor is MCPCommand for one session's tools: in extension mode
// its endpoint names the session (/s/<session>), so the bridge can tell
// the side panel which conversation drives a tab.
func (b *Browser) MCPCommandFor(session string) []string {
	ep := b.Endpoint()
	if session != "" && b.Settings.EffectiveMode() == ModeExtension {
		ep += "/s/" + url.PathEscape(session)
	}
	if p, err := exec.LookPath(MCPBin); err == nil {
		return []string{p, "--cdp-endpoint", ep}
	}
	return []string{"npx", "-y", MCPPackage, "--cdp-endpoint", ep}
}

// MCPMain serves the `browser` MCP server on stdin and stdout: Playwright
// MCP, with the browser started (or started again) before each tool call.
func MCPMain(home string) error {
	b := New(home)
	b.session = os.Getenv(EnvSession)
	cmd := b.MCPCommandFor(b.session)
	if _, err := exec.LookPath(cmd[0]); err != nil {
		return ErrNoNode
	}
	return b.ServeMCP(context.Background(), os.Stdin, os.Stdout, cmd)
}

// ServeMCP runs the MCP server command (stdio, newline-delimited JSON-RPC)
// between in and out. Before a tools/call reaches it, the browser is
// started unless running; when it cannot be, the call is answered with a
// tool error saying why (no browser installed) and not passed on.
func (b *Browser) ServeMCP(ctx context.Context, in io.Reader, out io.Writer, command []string) error {
	cmd := proc.Hide(exec.CommandContext(ctx, command[0], command[1:]...))
	cmd.Stderr = os.Stderr
	// The pinned version, once npm has it cached, starts without asking
	// the registry.
	cmd.Env = append(os.Environ(), "npm_config_prefer_offline=true")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	b.files = newMCPFiles(cwd)
	defer b.files.done()
	var mu sync.Mutex // whole lines to out
	write := func(line []byte) error {
		mu.Lock()
		defer mu.Unlock()
		_, err := out.Write(line)
		return err
	}
	st := &startup{}
	watch := newCallWatch(write, func() { b.resetTools(b.session) })
	defer watch.stop()
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		r := bufio.NewReaderSize(stdout, 1<<16)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 && !st.fromServer(line) && !watch.answered(line) {
				if write(line) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	r := bufio.NewReaderSize(in, 1<<16)
	for {
		line, rerr := r.ReadBytes('\n')
		if len(line) > 0 {
			if reply := st.toServer(line, write); reply != nil {
				if err := write(reply); err != nil {
					break
				}
			} else if reply := b.intercept(ctx, line, write); reply != nil {
				if err := write(reply); err != nil {
					break
				}
			} else {
				watch.sent(line)
				if _, err := stdin.Write(line); err != nil {
					break
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	stdin.Close()
	<-copied
	return cmd.Wait()
}

// intercept starts the browser before a tool call, enforces user Stop state,
// injects the optional controlled-page overlay/ripple, and applies optional
// human-like pacing; it returns the reply to send instead of passing the call
// on, or nil. notify, when set, sends the agent a progress note while
// the call waits for the extension (when the call asked for progress).
func (b *Browser) intercept(ctx context.Context, line []byte, notify func([]byte) error) []byte {
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
			Meta      struct {
				ProgressToken json.RawMessage `json:"progressToken"`
			} `json:"_meta"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &msg) != nil || msg.Method != "tools/call" || len(msg.ID) == 0 {
		return nil
	}
	b.reloadSettings()
	if b.Stopped() || b.CheckPageStopped(ctx) {
		return mcpToolError(msg.ID, "Browser control was stopped by the user. Wait for the user to resume before using browser tools.")
	}
	var waiting func(string)
	if notify != nil && len(msg.Params.Meta.ProgressToken) > 0 {
		waiting = func(text string) {
			note, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress",
				"params": map[string]any{"progressToken": msg.Params.Meta.ProgressToken, "progress": 0, "message": text}})
			_ = notify(append(note, '\n'))
		}
	}
	if err := b.EnsureWith(ctx, waiting); err != nil {
		return mcpToolError(msg.ID, fmt.Sprintf("Paddock's browser is not available: %v", err))
	}
	if b.CheckPageStopped(ctx) {
		return mcpToolError(msg.ID, "Browser control was stopped by the user. Wait for the user to resume before using browser tools.")
	}
	if b.files != nil {
		b.files.use()
	}
	if b.Settings.OverlayOn() {
		b.ApplyControlOverlay(ctx)
	}
	if err := b.humanPace(ctx, msg.Params.Name); err != nil {
		return mcpToolError(msg.ID, fmt.Sprintf("Browser action cancelled: %v", err))
	}
	if b.Settings.OverlayOn() && isRippleTool(msg.Params.Name) {
		x, _ := msg.Params.Arguments["x"].(float64)
		y, _ := msg.Params.Arguments["y"].(float64)
		b.ShowClickRipple(ctx, x, y)
	}
	return nil
}

func mcpToolError(id json.RawMessage, text string) []byte {
	reply, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": id,
		"result": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": true},
	})
	return append(reply, '\n')
}

// startup bounds the wait for the server's answer to initialize. Lines
// pass through as before; when no answer has come within startBound, the
// agent gets an answer of ours (no tools), each request it sends while
// the server is still not there is answered here, and the server's late
// answers to them are dropped. A server that answers in time is never
// touched.
type startup struct {
	mu      sync.Mutex
	initID  string
	ready   bool // the server answered initialize
	gaveUp  bool
	answers map[string]bool // ids answered here: the server's replies are dropped
}

type rpcLine struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		ProtocolVersion string `json:"protocolVersion"`
	} `json:"params"`
}

// toServer looks at a line from the agent; it returns the reply to send
// instead of passing the line on, or nil.
func (s *startup) toServer(line []byte, write func([]byte) error) []byte {
	var m rpcLine
	if json.Unmarshal(line, &m) != nil || m.Method == "" || len(m.ID) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.Method == "initialize" && s.initID == "" {
		s.initID = string(m.ID)
		id, pv := m.ID, m.Params.ProtocolVersion
		if pv == "" {
			pv = "2025-06-18"
		}
		time.AfterFunc(startBound, func() {
			s.mu.Lock()
			if s.ready {
				s.mu.Unlock()
				return
			}
			s.gaveUp = true
			s.mu.Unlock()
			_ = write(rpcReply(id, map[string]any{"protocolVersion": pv, "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo":   map[string]any{"name": "browser", "version": "unavailable"},
				"instructions": "Paddock's browser tools could not be started: Playwright MCP did not answer in time (no network?)."}))
		})
		return nil
	}
	if !s.gaveUp || s.ready {
		return nil
	}
	if s.answers == nil {
		s.answers = map[string]bool{}
	}
	s.answers[string(m.ID)] = true
	if m.Method == "tools/list" {
		return rpcReply(m.ID, map[string]any{"tools": []any{}})
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID,
		"error": map[string]any{"code": -32603, "message": "Paddock's browser tools are not available"}})
	return append(b, '\n')
}

// fromServer looks at a line from the server; true drops it.
func (s *startup) fromServer(line []byte) bool {
	var m rpcLine
	if json.Unmarshal(line, &m) != nil || len(m.ID) == 0 || m.Method != "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if string(m.ID) == s.initID && !s.ready {
		s.ready = true
		return s.gaveUp // answered here already
	}
	return s.answers[string(m.ID)]
}

func rpcReply(id json.RawMessage, result any) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	return append(b, '\n')
}
