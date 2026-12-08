package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
)

// EnvHome is the Paddock home whose browser `paddock mcp-browser` drives
// (agentd sets it for each session's `browser` MCP server).
const EnvHome = "PADDOCK_BROWSER_HOME"

// MCPPackage is the MCP server run for agents: Microsoft's Playwright MCP.
const MCPPackage = "@playwright/mcp@latest"

// ErrNoNode is returned when npx, needed to run Playwright MCP, is missing.
var ErrNoNode = errors.New("the browser tools need Node.js (npx), which is not installed: install Node.js from nodejs.org")

// MCPCommand is the command line of Playwright MCP attached to the
// browser over CDP.
func (b *Browser) MCPCommand() []string {
	return []string{"npx", "-y", MCPPackage, "--cdp-endpoint", b.Endpoint()}
}

// MCPMain serves the `browser` MCP server on stdin and stdout: Playwright
// MCP, with the browser started (or started again) before each tool call.
func MCPMain(home string) error {
	b := New(home)
	cmd := b.MCPCommand()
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
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Stderr = os.Stderr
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
	var mu sync.Mutex // whole lines to out
	write := func(line []byte) error {
		mu.Lock()
		defer mu.Unlock()
		_, err := out.Write(line)
		return err
	}
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		r := bufio.NewReaderSize(stdout, 1<<16)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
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
			if reply := b.intercept(ctx, line); reply != nil {
				if err := write(reply); err != nil {
					break
				}
			} else if _, err := stdin.Write(line); err != nil {
				break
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

// intercept starts the browser before a tool call; it returns the reply
// to send instead of passing the call on, or nil.
func (b *Browser) intercept(ctx context.Context, line []byte) []byte {
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if json.Unmarshal(line, &msg) != nil || msg.Method != "tools/call" || len(msg.ID) == 0 {
		return nil
	}
	err := b.Ensure(ctx)
	if err == nil {
		return nil
	}
	text := fmt.Sprintf("Paddock's browser is not available: %v", err)
	reply, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": msg.ID,
		"result": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": true},
	})
	return append(reply, '\n')
}
