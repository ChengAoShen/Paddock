package mcpbus

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// The browser. A conversation is never given the browser's own tools
// (Playwright MCP's 25, about 5k tokens on every request of Codex, Kimi,
// Copilot or Goose: AGENT-TOKENS, 2026-12-09). This server offers one
// small tool, browser, from the start: it starts the browser's server at
// its first call and runs the browser's tools by name (action "list"
// names them). The tool list never changes, so the model's prompt cache
// holds (adding the 25 tools on first use, as 0.0.21 did for programs
// that list tools again, threw it away).
//
// agentd keeps whether a conversation's browser is on (BrowserCall,
// agentd Meta.Browser), for the page.

// EnvBrowser holds a BrowserSpec (JSON) when the session may use the
// browser of the machine it runs on.
const EnvBrowser = "PADDOCK_BUS_BROWSER"

// BrowserSpec is how the server reaches the browser's MCP server
// (`paddock mcp-browser`) for its session.
type BrowserSpec struct {
	Command []string `json:"command"`
	Env     []string `json:"env,omitempty"`
}

const (
	// BrowserCall is the call the server makes to agentd to learn whether
	// the browser is on for its session (answer "on" or not), and with
	// {"on": true} to turn it on; not a tool the agent sees.
	BrowserCall = "_browser"
)

var (
	proxyTool = Tool{Name: "browser", Description: `Use the browser (it keeps the person's sign-ins). First call with action "list": it opens the browser and lists the actions and their args. Then call an action with its args, e.g. {"action": "browser_navigate", "args": {"url": "https://example.com"}}.`,
		InputSchema: schema(`"action":{"type":"string"},"args":{"type":"object"}`, "action")}
)

// browserBus is the server's side of its session's browser.
type browserBus struct {
	spec BrowserSpec
	post func(ctx context.Context, tool string, args json.RawMessage) (Result, error)

	start sync.Mutex // one start of the browser's server at a time
	mu    sync.Mutex
	on    bool // the browser was recorded on for the session
	c     *Client
}

// newBrowserBus reads EnvBrowser's value; nil when there is no browser.
func newBrowserBus(v string, post func(context.Context, string, json.RawMessage) (Result, error)) *browserBus {
	var spec BrowserSpec
	if v == "" || json.Unmarshal([]byte(v), &spec) != nil || len(spec.Command) == 0 {
		return nil
	}
	return &browserBus{spec: spec, post: post}
}

// tools are the browser's tools this server lists: always the one.
func (b *browserBus) tools() []Tool {
	if b == nil {
		return nil
	}
	return []Tool{proxyTool}
}

// handles reports whether a call is the browser's: browser, and the
// browser's own tools and browser_open by name, which a conversation from
// before 0.0.22 may still call.
func (b *browserBus) handles(tool string) bool {
	return b != nil && (tool == proxyTool.Name || strings.HasPrefix(tool, "browser_"))
}

// attach starts the browser's server unless running and records the
// browser on.
func (b *browserBus) attach(ctx context.Context) (*Client, error) {
	b.start.Lock()
	defer b.start.Unlock()
	b.mu.Lock()
	c, was := b.c, b.on
	b.mu.Unlock()
	if c == nil {
		var err error
		if c, err = Dial(ctx, b.spec.Command[0], b.spec.Command[1:], b.spec.Env); err != nil {
			return nil, err
		}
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
	return c, nil
}

// call runs a call of the browser's.
func (b *browserBus) call(ctx context.Context, tool string, args json.RawMessage) (Result, error) {
	c, err := b.attach(ctx)
	if err != nil {
		return Errorf("The browser could not be opened: %v", err), nil
	}
	switch tool {
	case "browser_open":
		return Text(describeTools(browserHead, c.Tools)), nil
	case proxyTool.Name:
		var a struct {
			Action string          `json:"action"`
			Args   json.RawMessage `json:"args"`
		}
		_ = json.Unmarshal(args, &a)
		act := strings.TrimSpace(a.Action)
		if act == "" || act == "list" || act == "open" {
			return Text(describeTools(browserHead, c.Tools)), nil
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

// browserHead heads the list of the browser's actions.
const browserHead = "The browser is open. Its actions (call browser with action and args):\n"

// describeTools lists the actions of a dispatching tool (browser, team)
// under head: each
// with its args (? when optional, the choices of an enum) and the first
// sentence of its description.
func describeTools(head string, tools []Tool) string {
	var b strings.Builder
	b.WriteString(head)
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
