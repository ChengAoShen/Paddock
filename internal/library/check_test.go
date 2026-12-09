package library

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func init() {
	checkServers = false // the other tests' servers are made up
	if os.Getenv("LIBRARY_FAKE_MCP") == "" {
		return
	}
	// A stdio MCP server with two tools; "silent" never answers.
	if os.Getenv("LIBRARY_FAKE_MCP") == "silent" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	fmt.Fprintln(os.Stderr, "secret in the log: "+os.Getenv("FAKE_KEY"))
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var m struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		_ = json.Unmarshal(sc.Bytes(), &m)
		if m.ID == nil {
			continue
		}
		var res string
		switch m.Method {
		case "initialize":
			fmt.Println(`{"jsonrpc":"2.0","method":"notifications/message","params":{}}`)
			res = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1"}}`
		case "tools/list":
			if os.Getenv("FAKE_KEY") != "k-123" {
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"error":{"code":-1,"message":"no key"}}`+"\n", *m.ID)
				continue
			}
			res = `{"tools":[{"name":"echo","inputSchema":{}},{"name":"add","inputSchema":{}}]}`
		}
		fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":%s}`+"\n", *m.ID, res)
	}
	os.Exit(0)
}

// An MCP server being imported is started and its tools are listed
// first; one that does not answer is given up on in bounded time; its
// key reaches it and nothing it prints is kept.
func TestCheckServers(t *testing.T) {
	checkServers = true
	defer func() { checkServers = false }()
	old := checkTimeout
	checkTimeout = 2 * time.Second
	defer func() { checkTimeout = old }()
	t.Setenv("LIBRARY_FAKE_MCP", "1")
	t.Setenv("MY_KEY", "k-123")
	p := &Plan{MCP: []MCPItem{
		{Name: "ok", Action: Add, Server: Server{Command: os.Args[0], Args: []string{"-test.run=^$"}, Env: map[string]string{"FAKE_KEY": "${MY_KEY}"}}},
		{Name: "nokey", Action: Add, Server: Server{Command: os.Args[0], Args: []string{"-test.run=^$"}}},
		{Name: "missing", Action: Add, Server: Server{Command: "no-such-mcp-server-x"}},
		{Name: "same", Action: Unchanged, Server: Server{Command: "no-such-mcp-server-x"}},
		{Name: "url", Action: Add, Server: Server{URL: "http://127.0.0.1:1/mcp"}},
	}}
	checkPlan(context.Background(), p)
	if got := strings.Join(p.MCP[0].Tools, ","); got != "echo,add" || p.MCP[0].CheckError != "" {
		t.Errorf("ok: %q %q", got, p.MCP[0].CheckError)
	}
	if p.MCP[1].Tools != nil || !strings.Contains(p.MCP[1].CheckError, "no key") {
		t.Errorf("nokey: %+v", p.MCP[1])
	}
	if !strings.Contains(p.MCP[2].CheckError, "does not start") {
		t.Errorf("missing: %q", p.MCP[2].CheckError)
	}
	if p.MCP[3].CheckError != "" || p.MCP[4].CheckError != "" {
		t.Errorf("checked what it should not: %+v %+v", p.MCP[3], p.MCP[4])
	}
	for _, it := range p.MCP {
		if strings.Contains(it.CheckError, "k-123") {
			t.Errorf("the key in %q", it.CheckError)
		}
	}
	t.Setenv("LIBRARY_FAKE_MCP", "silent")
	start := time.Now()
	p = &Plan{MCP: []MCPItem{{Name: "silent", Action: Add, Server: Server{Command: os.Args[0], Args: []string{"-test.run=^$"}}}}}
	checkPlan(context.Background(), p)
	if time.Since(start) > 5*time.Second || !strings.Contains(p.MCP[0].CheckError, "did not answer") {
		t.Errorf("silent after %v: %q", time.Since(start), p.MCP[0].CheckError)
	}
}
