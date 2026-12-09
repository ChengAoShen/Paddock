package mcpbus

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// The browser on first use. A conversation is not given the browser's
// tools (Playwright MCP's 25, about 5k tokens on every request of Codex,
// Kimi, Copilot or Goose: AGENT-TOKENS, 2026-12-09) until its agent uses
// the browser. Until then this server offers one small tool for it:
//
//   - browser_open, to a program that asks for the tool list again when
//     told it changed (agentcfg ToolsChanged): it starts the browser's
//     server, and from then on this server lists the browser's own tools
//     and passes their calls on;
//   - browser, to any other: it runs the browser's tools by name
//     (action "list" names them), so its list never needs to change.
//
// agentd keeps whether a conversation's browser is on (BrowserCall,
// agentd Meta.Browser): after the Hub restarts its tools are there again,
// and the person can turn it on by hand, which this server notices when
// it next asks.

// EnvBrowser holds a BrowserSpec (JSON) when the session may use the
// browser of the machine it runs on.
const EnvBrowser = "PADDOCK_BUS_BROWSER"

// BrowserSpec is how the server reaches the browser's MCP server
// (`paddock mcp-browser`) for its session.
type BrowserSpec struct {
	Mode    string   `json:"mode"` // BrowserTools or BrowserProxy
	Command []string `json:"command"`
	Env     []string `json:"env,omitempty"`
}

const (
	BrowserTools = "tools"
	BrowserProxy = "proxy"
	// BrowserCall is the call the server makes to agentd to learn whether
	// the browser is on for its session (answer "on" or not), and with
	// {"on": true} to turn it on; not a tool the agent sees.
	BrowserCall = "_browser"
)

var (
	openTool = Tool{Name: "browser_open", Description: "Use the browser: opens it and adds the browser tools to this conversation.",
		InputSchema: schema(``)}
	proxyTool = Tool{Name: "browser", Description: `Use the browser (it keeps the person's sign-ins). First call with action "list": it opens the browser and lists the actions and their args. Then call an action with its args, e.g. {"action": "browser_navigate", "args": {"url": "https://example.com"}}.`,
		InputSchema: schema(`"action":{"type":"string"},"args":{"type":"object"}`, "action")}
)

// browserBus is the server's side of its session's browser.
type browserBus struct {
	spec    BrowserSpec
	post    func(ctx context.Context, tool string, args json.RawMessage) (Result, error)
	changed chan<- struct{}

	start sync.Mutex // one start of the browser's server at a time
	mu    sync.Mutex
	on    bool // the browser is on for the session
	c     *Client
}

// newBrowserBus reads EnvBrowser's value; nil when there is no browser.
func newBrowserBus(v string, post func(context.Context, string, json.RawMessage) (Result, error), changed chan<- struct{}) *browserBus {
	var spec BrowserSpec
	if v == "" || json.Unmarshal([]byte(v), &spec) != nil || len(spec.Command) == 0 {
		return nil
	}
	if spec.Mode != BrowserTools {
		spec.Mode = BrowserProxy
	}
	return &browserBus{spec: spec, post: post, changed: changed}
}

// tools are the browser's tools this server lists now.
func (b *browserBus) tools() []Tool {
	if b == nil {
		return nil
	}
	if b.spec.Mode == BrowserProxy {
		return []Tool{proxyTool}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.on && b.c != nil {
		return append([]Tool(nil), b.c.Tools...)
	}
	return []Tool{openTool}
}

// handles reports whether a call is the browser's.
func (b *browserBus) handles(tool string) bool {
	if b == nil {
		return false
	}
	if tool == openTool.Name || tool == proxyTool.Name {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.c != nil && findTool(b.c.Tools, tool) != ""
}

// watch learns at the start whether the browser is on (the Hub
// restarted), and in BrowserTools mode keeps asking until it is (the
// person may turn it on by hand); when on, the browser's tools are
// listed.
func (b *browserBus) watch(period time.Duration) {
	if b == nil {
		return
	}
	for first := true; ; first = false {
		if !first {
			time.Sleep(period)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		r, err := b.post(ctx, BrowserCall, json.RawMessage(`{}`))
		cancel()
		if err == nil && !r.IsError && r.Joined() == "on" {
			if b.spec.Mode == BrowserProxy {
				b.mu.Lock()
				b.on = true // its server starts at the first call
				b.mu.Unlock()
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			_, _ = b.attach(ctx)
			cancel()
			return
		}
		if b.spec.Mode == BrowserProxy {
			return // its one tool is there either way
		}
	}
}

// attach starts the browser's server unless running, records the browser
// on, and in BrowserTools mode tells the client its tools changed.
func (b *browserBus) attach(ctx context.Context) (*Client, error) {
	b.start.Lock()
	defer b.start.Unlock()
	b.mu.Lock()
	c, was := b.c, b.on
	b.mu.Unlock()
	started := false
	if c == nil {
		var err error
		if c, err = Dial(ctx, b.spec.Command[0], b.spec.Command[1:], b.spec.Env); err != nil {
			return nil, err
		}
		started = true
		go func() {
			<-c.done // gone (it crashed): started again at the next call
			b.mu.Lock()
			if b.c == c {
				b.c = nil
			}
			b.mu.Unlock()
		}()
	}
	b.mu.Lock()
	b.c, b.on = c, true
	b.mu.Unlock()
	if !was {
		_, _ = b.post(ctx, BrowserCall, json.RawMessage(`{"on":true}`))
	}
	if started && b.spec.Mode == BrowserTools && b.changed != nil {
		b.changed <- struct{}{}
	}
	return c, nil
}

// call runs a call of the browser's.
func (b *browserBus) call(ctx context.Context, tool string, args json.RawMessage) (Result, error) {
	c, err := b.attach(ctx)
	if err != nil {
		return Errorf("The browser could not be opened: %v", err), nil
	}
	switch tool {
	case openTool.Name:
		names := make([]string, 0, len(c.Tools))
		for _, t := range c.Tools {
			names = append(names, t.Name)
		}
		return Text(fmt.Sprintf("The browser is open and its %d tools are added to this conversation: %s. Call them directly.",
			len(names), strings.Join(names, ", "))), nil
	case proxyTool.Name:
		var a struct {
			Action string          `json:"action"`
			Args   json.RawMessage `json:"args"`
		}
		_ = json.Unmarshal(args, &a)
		act := strings.TrimSpace(a.Action)
		if act == "" || act == "list" || act == "open" {
			return Text(describeTools(c.Tools)), nil
		}
		name := findTool(c.Tools, act)
		if name == "" {
			return Errorf("The browser has no action %q: call it with action \"list\" to see them.", act), nil
		}
		tool, args = name, a.Args
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage(`{}`)
		}
	}
	return c.Call(ctx, tool, args)
}

// findTool is the name of the tool called name, or browser_name.
func findTool(tools []Tool, name string) string {
	for _, want := range []string{name, "browser_" + name} {
		for _, t := range tools {
			if t.Name == want {
				return t.Name
			}
		}
	}
	return ""
}

// describeTools lists the browser's actions for the browser tool: each
// with its args (? when optional, the choices of an enum) and the first
// sentence of its description.
func describeTools(tools []Tool) string {
	var b strings.Builder
	b.WriteString("The browser is open. Its actions (call browser with action and args):\n")
	for _, t := range tools {
		var s struct {
			Properties map[string]struct {
				Type any      `json:"type"`
				Enum []string `json:"enum"`
			} `json:"properties"`
			Required []string `json:"required"`
		}
		_ = json.Unmarshal(t.InputSchema, &s)
		req := map[string]bool{}
		for _, r := range s.Required {
			req[r] = true
		}
		names := make([]string, 0, len(s.Properties))
		for n := range s.Properties {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			if req[names[i]] != req[names[j]] {
				return req[names[i]]
			}
			return names[i] < names[j]
		})
		var params []string
		for _, n := range names {
			p := s.Properties[n]
			x := n
			if !req[n] {
				x += "?"
			}
			switch {
			case len(p.Enum) > 0:
				x += ": " + strings.Join(p.Enum, "|")
			case p.Type != nil:
				x += fmt.Sprintf(": %v", p.Type)
			}
			params = append(params, x)
		}
		desc := t.Description
		if i := strings.Index(desc, ". "); i > 0 {
			desc = desc[:i]
		}
		desc = strings.TrimSuffix(strings.TrimSpace(desc), ".")
		fmt.Fprintf(&b, "- %s(%s): %s\n", t.Name, strings.Join(params, ", "), desc)
	}
	return b.String()
}
