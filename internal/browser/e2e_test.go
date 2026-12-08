package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestPlaywrightMCP drives a headless browser with a temporary profile
// through the real Playwright MCP (npx, network): BROWSER_E2E=1 go test
// ./internal/browser -run TestPlaywrightMCP.
func TestPlaywrightMCP(t *testing.T) {
	if os.Getenv("BROWSER_E2E") != "1" {
		t.Skip("BROWSER_E2E not set")
	}
	if _, err := Find(); err != nil {
		t.Skip(err)
	}
	if _, err := exec.LookPath("npx"); err != nil {
		t.Skip(err)
	}
	b := New(t.TempDir())
	b.Settings.Port = freePort(t)
	b.Args = []string{"--headless=new"}
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	defer b.Quit(context.Background())
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() { _ = b.ServeMCP(ctx, inR, outW, b.MCPCommand()); outW.Close() }()
	out := bufio.NewReader(outR)
	read := func(id int) map[string]any {
		for {
			line, err := out.ReadBytes('\n')
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if json.Unmarshal(line, &m) == nil && m["id"] == float64(id) {
				return m
			}
		}
	}
	send := func(s string) { fmt.Fprintln(inW, s) }
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	read(1)
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"browser_navigate","arguments":{"url":"data:text/html,<title>paddock-e2e</title>hi"}}}`)
	done := make(chan map[string]any, 1)
	go func() { done <- read(2) }()
	select {
	case m := <-done:
		t.Logf("navigate: %.300v", m)
	case <-time.After(120 * time.Second):
		t.Fatal("no answer to browser_navigate")
	}
	tabs, _ := b.Tabs(ctx)
	found := false
	for _, tab := range tabs {
		found = found || strings.Contains(tab.Title, "paddock-e2e")
	}
	if !found {
		t.Errorf("no tab of the agent's: %+v", tabs)
	}
	inW.Close()
}
