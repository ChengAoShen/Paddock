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
	"time"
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

func dialBus(t *testing.T, url, mode string) *Client {
	t.Helper()
	spec, _ := json.Marshal(BrowserSpec{Mode: mode, Command: []string{os.Args[0], "-test.run=^$"}, Env: []string{"MCPBUS_TEST_BROWSER=1"}})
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

func waitChanged(t *testing.T, c *Client) {
	t.Helper()
	select {
	case <-c.Changed:
	case <-time.After(20 * time.Second):
		t.Fatal("no tools/list_changed")
	}
}

// A program that asks for its tools again is given browser_open; using
// it adds the browser's own tools, whose calls go to the browser.
func TestBrowserOpen(t *testing.T) {
	ag := &fakeAgentd{}
	c := dialBus(t, ag.serve(t).URL, BrowserTools)
	ctx := context.Background()
	if got := toolNames(c.Tools); !strings.HasSuffix(got, ",browser_open") || strings.Contains(got, "browser_navigate") {
		t.Fatalf("before: %s", got)
	}
	r, err := c.Call(ctx, "browser_open", map[string]any{})
	if err != nil || r.IsError || !strings.Contains(r.Joined(), "browser_navigate, browser_click") {
		t.Fatalf("browser_open: %+v %v", r, err)
	}
	waitChanged(t, c)
	if err := c.ListTools(ctx); err != nil {
		t.Fatal(err)
	}
	if got := toolNames(c.Tools); !strings.HasSuffix(got, ",browser_navigate,browser_click") || strings.Contains(got, "browser_open") {
		t.Fatalf("after: %s", got)
	}
	if r, err := c.Call(ctx, "browser_navigate", map[string]any{"url": "https://example.com"}); err != nil || r.Joined() != "browser_navigate https://example.com" {
		t.Fatalf("navigate: %+v %v", r, err)
	}
	ag.mu.Lock()
	defer ag.mu.Unlock()
	if !ag.on {
		t.Error("agentd was not told the browser is on")
	}
}

// Any other program is given the one tool browser, which lists the
// browser's actions and runs them by name; its list never changes.
func TestBrowserProxy(t *testing.T) {
	ag := &fakeAgentd{}
	c := dialBus(t, ag.serve(t).URL, BrowserProxy)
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
}

// A conversation whose browser is on (the Hub restarted, or the person
// turned it on) has the browser's tools without asking for them.
func TestBrowserOnAtStart(t *testing.T) {
	ag := &fakeAgentd{on: true}
	c := dialBus(t, ag.serve(t).URL, BrowserTools)
	waitChanged(t, c)
	if err := c.ListTools(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := toolNames(c.Tools); !strings.Contains(got, "browser_navigate") || strings.Contains(got, "browser_open") {
		t.Fatalf("tools: %s", got)
	}
}
