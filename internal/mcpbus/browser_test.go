package mcpbus

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeBrowserMain serves two tools the way Playwright MCP does.
func fakeBrowserMain() {
	tools := []Tool{
		{Name: "browser_navigate", Description: "Navigate to a URL. More words.", InputSchema: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}},"required":["url"]}`)},
		{Name: "browser_click", Description: "Perform click on a web page", InputSchema: json.RawMessage(`{"type":"object","properties":{"ref":{"type":"string"},"button":{"type":"string","enum":["left","right"]}},"required":["ref"]}`)},
	}
	_ = Serve(context.Background(), os.Stdin, os.Stdout, "browser", "t", tools, func(_ context.Context, tool string, args json.RawMessage) (Result, error) {
		var a map[string]any
		_ = json.Unmarshal(args, &a)
		return Text(tool + " " + a["url"].(string)), nil
	})
}

// fakeAgentd answers the server's own calls: solo, and the browser's
// state, which a call with on turns on.
type fakeAgentd struct {
	mu sync.Mutex
	on bool
}

func (f *fakeAgentd) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Tool      string
			Arguments struct{ On bool }
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		defer f.mu.Unlock()
		switch b.Tool {
		case ToolsetCall:
			_ = json.NewEncoder(w).Encode(Text(SetSolo))
		case BrowserCall:
			f.on = f.on || b.Arguments.On
			state := "off"
			if f.on {
				state = "on"
			}
			_ = json.NewEncoder(w).Encode(Text(state))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func dialBus(t *testing.T, url string) *Client {
	t.Helper()
	spec, _ := json.Marshal(BrowserSpec{Command: []string{os.Args[0], "-test.run=^$"}, Env: []string{"MCPBUS_TEST_BROWSER=1"}})
	env := []string{"MCPBUS_TEST_SERVER=1", EnvURL + "=" + url, EnvSession + "=s1", EnvToken + "=tok", EnvBrowser + "=" + string(spec)}
	c, err := Dial(context.Background(), os.Args[0], []string{"-test.run=^$"}, env)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func toolNames(ts []Tool) string {
	var n []string
	for _, t := range ts {
		n = append(n, t.Name)
	}
	return strings.Join(n, ",")
}

// Every program is given the one tool browser, which lists the browser's
// actions and runs them by name; its list never changes, so the model's
// prompt cache holds.
func TestBrowserProxy(t *testing.T) {
	ag := &fakeAgentd{}
	c := dialBus(t, ag.serve(t).URL)
	ctx := context.Background()
	if got := toolNames(c.Tools); !strings.HasSuffix(got, ",browser") {
		t.Fatalf("tools: %s", got)
	}
	r, err := c.Call(ctx, "browser", map[string]any{"action": "list"})
	if err != nil || r.IsError {
		t.Fatalf("list: %+v %v", r, err)
	}
	for _, want := range []string{"- browser_navigate(url: string): Navigate to a URL\n", "- browser_click(ref: string, button?: left|right): Perform click on a web page\n"} {
		if !strings.Contains(r.Joined(), want) {
			t.Errorf("list lacks %q:\n%s", want, r.Joined())
		}
	}
	if r, err := c.Call(ctx, "browser", map[string]any{"action": "navigate", "args": map[string]any{"url": "u"}}); err != nil || r.Joined() != "browser_navigate u" {
		t.Fatalf("navigate: %+v %v", r, err)
	}
	if r, _ := c.Call(ctx, "browser", map[string]any{"action": "fly"}); !r.IsError {
		t.Errorf("unknown action: %+v", r)
	}
	if err := c.ListTools(ctx); err != nil || !strings.HasSuffix(toolNames(c.Tools), ",browser") {
		t.Fatalf("list changed: %s %v", toolNames(c.Tools), err)
	}
	ag.mu.Lock()
	defer ag.mu.Unlock()
	if !ag.on {
		t.Error("agentd was not told the browser is on")
	}
}

// A conversation from before 0.0.22 may still call browser_open and the
// browser's own tools by name: they work, and the list stays the one
// tool.
func TestBrowserOldNames(t *testing.T) {
	ag := &fakeAgentd{}
	c := dialBus(t, ag.serve(t).URL)
	ctx := context.Background()
	r, err := c.Call(ctx, "browser_open", map[string]any{})
	if err != nil || r.IsError || !strings.Contains(r.Joined(), "- browser_navigate(url: string)") {
		t.Fatalf("browser_open: %+v %v", r, err)
	}
	if r, err := c.Call(ctx, "browser_navigate", map[string]any{"url": "https://example.com"}); err != nil || r.Joined() != "browser_navigate https://example.com" {
		t.Fatalf("navigate: %+v %v", r, err)
	}
	if err := c.ListTools(ctx); err != nil || !strings.HasSuffix(toolNames(c.Tools), ",browser") || strings.Contains(toolNames(c.Tools), "browser_") {
		t.Fatalf("list changed: %s %v", toolNames(c.Tools), err)
	}
}
