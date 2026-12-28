package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// A browser call always ends. Playwright bounds its own steps (a page has 60
// seconds to load, a click 5), but waits without a bound for what the browser
// never sends; the agent, and the person, then watched nothing for minutes.
// Past callBound a call is answered here, saying so, and the tools' browser
// connection is made anew for the next one.

var (
	callBound  = 75 * time.Second // a little over Playwright's longest step
	codeBound  = 3 * time.Minute  // the agent's own script
	stopBounds = 5 * time.Second  // how long a call the person stopped may still end by itself
)

type callWatch struct {
	mu      sync.Mutex
	timers  map[string]*time.Timer
	dropped map[string]bool // answered here: the server's late answer is dropped
	write   func([]byte) error
	reset   func()
}

func newCallWatch(write func([]byte) error, reset func()) *callWatch {
	return &callWatch{timers: map[string]*time.Timer{}, dropped: map[string]bool{}, write: write, reset: reset}
}

// boundOf is how long a call may take.
func boundOf(tool string, args map[string]any) time.Duration {
	switch tool {
	case "browser_run_code_unsafe", "browser_run_code", "browser_evaluate":
		return codeBound
	case "browser_wait_for":
		if s, ok := args["time"].(float64); ok && s > 0 {
			return callBound + time.Duration(min(s, 3600)*float64(time.Second))
		}
	}
	return callBound
}

// sent looks at a line the agent sent on to the server.
func (c *callWatch) sent(line []byte) {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string          `json:"name"`
			Arguments map[string]any  `json:"arguments"`
			RequestID json.RawMessage `json:"requestId"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch {
	case m.Method == "tools/call" && len(m.ID) > 0:
		id, d := string(m.ID), boundOf(m.Params.Name, m.Params.Arguments)
		c.mu.Lock()
		c.timers[id] = time.AfterFunc(d, func() {
			if c.giveUp(id) {
				_ = c.write(mcpToolError(m.ID, fmt.Sprintf("The browser did not answer %s in %d seconds, so Paddock stopped waiting. It may still have done part of it: look at the page (browser_snapshot) before trying again.", m.Params.Name, int(d.Seconds()))))
				c.reset()
			}
		})
		c.mu.Unlock()
	case m.Method == "notifications/cancelled" && len(m.Params.RequestID) > 0:
		id := string(m.Params.RequestID)
		c.mu.Lock()
		if t := c.timers[id]; t != nil {
			t.Stop()
			c.timers[id] = time.AfterFunc(stopBounds, func() {
				if c.giveUp(id) {
					c.reset()
				}
			})
		}
		c.mu.Unlock()
	}
}

// giveUp ends the wait for a call, unless it was answered.
func (c *callWatch) giveUp(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timers[id] == nil {
		return false
	}
	delete(c.timers, id)
	c.dropped[id] = true
	return true
}

// answered looks at a line from the server; true drops it.
func (c *callWatch) answered(line []byte) bool {
	var m rpcLine
	if json.Unmarshal(line, &m) != nil || len(m.ID) == 0 || m.Method != "" {
		return false
	}
	id := string(m.ID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.timers[id]; t != nil {
		t.Stop()
		delete(c.timers, id)
	}
	late := c.dropped[id]
	delete(c.dropped, id)
	return late
}

func (c *callWatch) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, t := range c.timers {
		t.Stop()
		delete(c.timers, id)
	}
}

// resetTools has the bridge cut the session's browser connection, for
// Playwright to connect afresh; only the extension's bridge can.
func (b *Browser) resetTools(session string) {
	if session == "" || b.Settings.EffectiveMode() != ModeExtension {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.ExtEndpoint()+"/s/"+url.PathEscape(session)+"/reset", nil)
	if err != nil {
		return
	}
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
	}
}
