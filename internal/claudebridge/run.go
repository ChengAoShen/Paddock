package claudebridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/translate"
)

// A run: one Claude Code process, what it streams and the calls of the
// agent's tools it waits on.

const (
	stBusy = iota
	stWaiting
	stIdle
	stDead
)

type toolUse struct {
	idx     int
	id      string
	name    string // the agent's name
	partial strings.Builder
	input   json.RawMessage
	done    bool
	taken   bool
}

type mcpCall struct {
	name  string
	args  json.RawMessage
	use   string // the tool_use id Claude Code says the call is for, "" when it says none
	id    string // the tool call it was matched to
	at    time.Time
	reply chan toolResult
}

type toolResult struct {
	content []map[string]any
	isError bool
}

type event struct {
	kind       string          // stream | result | rejected | own
	extraInput translate.Usage // earlier requests omitted from the stream
	raw        json.RawMessage
	own        ownResult // kind own: the result of a call Claude Code ran itself
	typ        string    // stream event type
	err        bool
	text       string
	reset      time.Time
}

type run struct {
	b         *Bridge
	dir       string
	model     string // as run: with [1m] for the 1M variant
	effort    string // as the run was told last (effort.go)
	ownEffort string // as it started: its --effort
	thinkOff  bool   // --thinking disabled
	fast      bool
	sysHash   string
	toolsHash string
	web       string // the request's web search tool, "" for none: the run has Claude Code's WebSearch
	token     string
	tmp       string
	tools     []map[string]any  // for tools/list
	names     map[string]string // bridged name -> the agent's
	defs      map[string]string // bridged name -> its definition's hash

	proc process
	tui  bool // the interactive mode, not -p
	// printWhy: why a -p run is -p (printWhy, or the interactive mode not
	// starting); printOnce: for one turn's sake (an image or a message the
	// interactive mode didn't take), the conversation's next turn not
	printWhy  string
	printOnce bool
	resumed   bool          // it resumed a suspended session (suspend.go)
	listed    chan struct{} // closed once Claude Code has listed the tools
	lonce     sync.Once
	events    chan event
	dead      chan struct{}
	stderr    *tail

	mu            sync.Mutex
	state         int
	uses          []*toolUse      // the current message's tool calls
	ownIDs        map[string]bool // Claude Code's own calls (WebSearch) whose results are to come
	lastIDs       map[string]bool
	calls         []*mcpCall
	results       map[string]toolResult
	reply         string // the last reply's text, for the next turn to find
	timer         *time.Timer
	onLimits      func([]claudeauth.Limit)
	onNotice      func(string)
	started       time.Time
	contextTokens int       // latest model request and reply
	parked        time.Time // when it last came to wait (stWaiting, stIdle)
	finishing     bool      // its reply's message_stop is out, it is not yet parked
	hist          string    // the conversation its latest reply answers (histKey)
	oneOff        bool      // started for a one-off ask: shelved once answered (shelveOneOff)
	session       string    // the Paddock session it serves (Caller), for Drop
	retry         string    // why its turn runs again as -p, when stream gave no reply
	// toolsChanged: tools were added since Claude Code listed them, to be
	// told with a call's answer (mcp.go); relisted is closed by the next
	// tools/list after; notify carries list_changed to an open GET stream
	toolsChanged bool
	relisted     chan struct{}
	notify       chan struct{}
}

// send writes one user message to the run.
func (r *run) send(content []map[string]any) error {
	line, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	if err != nil {
		return err
	}
	_, err = r.proc.Write(append(line, '\n'))
	return err
}

func (r *run) kill() {
	r.mu.Lock()
	r.state = stDead
	r.stopTimer()
	r.mu.Unlock()
	if r.proc != nil {
		r.proc.Kill()
	}
}

func (r *run) stopTimer() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

// park keeps the run for what comes next, for d at most; one kept idle
// is then suspended (idleOut). It is parked with its reply given: an
// interactive run's account is taken off -p's backoff (tuiWorked).
func (r *run) park(state int, d time.Duration) {
	// Parked (or shelved, or dead) it is no longer finishing: a turn
	// waiting on it (awaitFinishing) may look for it now.
	defer func() {
		r.mu.Lock()
		r.finishing = false
		r.mu.Unlock()
	}()
	if r.tui {
		r.b.tuiWorked(r.dir) // b.mu, never under r.mu (findWaiting takes them the other way)
	}
	if state == stIdle && r.shelveOneOff() {
		return
	}
	r.mu.Lock()
	if r.state == stDead {
		r.mu.Unlock()
		return
	}
	r.state = state
	r.parked = time.Now()
	r.stopTimer()
	if state == stIdle {
		r.timer = time.AfterFunc(d, r.idleOut)
	} else {
		r.timer = time.AfterFunc(d, r.waitOut)
	}
	r.mu.Unlock()
	if state == stIdle {
		r.b.nudge() // an ask waiting for room may let it go
	}
}

// read parses Claude Code's stdout until it closes.
func (r *run) read(stdout io.Reader) {
	defer close(r.events)
	br := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			r.line(line)
		}
		if err != nil {
			return
		}
	}
}

func (r *run) line(line []byte) {
	var l struct {
		ExtraInput translate.Usage `json:"extra_input"`
		Type       string          `json:"type"`
		Event      json.RawMessage `json:"event"`
		Parent     *string         `json:"parent_tool_use_id"`
		Info       json.RawMessage `json:"rate_limit_info"`
		IsErr      bool            `json:"is_error"`
		Result     string          `json:"result"`
		Sub        string          `json:"subtype"`
		Errors     []string        `json:"errors"`
	}
	if json.Unmarshal(line, &l) != nil {
		return
	}
	switch l.Type {
	case "user":
		// the result of a call Claude Code ran itself (its WebSearch): the
		// agent's tools are answered over MCP, never told here
		if l.Parent != nil && *l.Parent != "" {
			return
		}
		for _, res := range ownResults(line) {
			r.mu.Lock()
			mine := r.ownIDs[res.id]
			delete(r.ownIDs, res.id)
			r.mu.Unlock()
			if mine {
				r.events <- event{kind: "own", own: res}
			}
		}
	case "stream_event":
		if l.Parent != nil && *l.Parent != "" {
			return
		}
		var ev struct {
			Type  string           `json:"type"`
			Index int              `json:"index"`
			Block *translate.Block `json:"content_block"`
			Delta *translate.Delta `json:"delta"`
		}
		if json.Unmarshal(l.Event, &ev) != nil {
			return
		}
		r.track(ev.Type, ev.Index, ev.Block, ev.Delta)
		r.events <- event{kind: "stream", raw: l.Event, typ: ev.Type, extraInput: l.ExtraInput}
	case "rate_limit_event":
		ls := ParseLimits(l.Info)
		r.mu.Lock()
		f := r.onLimits
		r.mu.Unlock()
		if f != nil && len(ls) > 0 {
			f(ls)
		}
		var info struct {
			Status   string `json:"status"`
			ResetsAt int64  `json:"resetsAt"`
		}
		if json.Unmarshal(l.Info, &info) == nil && info.Status == "rejected" {
			r.events <- event{kind: "rejected", reset: time.Unix(info.ResetsAt, 0)}
		}
	case "system":
		if l.Sub != "notification" {
			return
		}
		// Claude Code tells a fast-mode turn retried at standard speed this
		// way ("Fast mode disabled · Out of usage credits",
		// code.claude.com/docs/en/fast-mode); which field carries the words
		// isn't documented, so the likely ones are read
		var n map[string]any
		_ = json.Unmarshal(line, &n)
		text := ""
		for _, k := range []string{"text", "message", "notification", "content", "title"} {
			if s, ok := n[k].(string); ok && strings.TrimSpace(s) != "" {
				text = strings.TrimSpace(s)
				break
			}
		}
		r.mu.Lock()
		f := r.onNotice
		r.mu.Unlock()
		if f != nil && text != "" {
			f(text)
		}
	case "result":
		text := l.Result
		if text == "" && len(l.Errors) > 0 {
			text = strings.Join(l.Errors, "; ")
		}
		if text == "" {
			text = l.Sub
		}
		r.events <- event{kind: "result", err: l.IsErr, text: text}
	}
}

// track follows the tool calls of the message being streamed, so the MCP
// calls Claude Code makes for them can be matched to their ids.
func (r *run) track(typ string, idx int, blk *translate.Block, d *translate.Delta) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch typ {
	case "message_start":
		r.uses = nil
	case "content_block_start":
		if blk != nil && blk.Type == "tool_use" && blk.Name == ownSearch {
			r.ownIDs[blk.ID] = true // Claude Code's to run, not the agent's
		} else if blk != nil && blk.Type == "tool_use" {
			name := blk.Name
			if bn, ok := strings.CutPrefix(name, mcpPrefix); ok {
				if orig, ok := r.names[bn]; ok {
					name = orig
				}
			}
			r.uses = append(r.uses, &toolUse{idx: idx, id: blk.ID, name: name})
		}
	case "content_block_delta":
		if d != nil && d.Type == "input_json_delta" {
			for _, u := range r.uses {
				if u.idx == idx && !u.done {
					u.partial.WriteString(d.PartialJSON)
				}
			}
		}
	case "content_block_stop":
		for _, u := range r.uses {
			if u.idx == idx && !u.done {
				u.done = true
				u.input = json.RawMessage(u.partial.String())
				if len(bytes.TrimSpace(u.input)) == 0 {
					u.input = json.RawMessage("{}")
				}
			}
		}
		r.matchLocked()
	}
}

// matchLocked pairs MCP calls with the tool calls they run, and answers
// those whose results are in.
func (r *run) matchLocked() {
	for _, c := range r.calls {
		if c.id != "" {
			continue
		}
		var pick *toolUse
		for _, u := range r.uses {
			if c.use != "" {
				// Claude Code said which call it is
				if u.done && !u.taken && u.id == c.use {
					pick = u
					break
				}
				continue
			}
			if u.done && !u.taken && u.name == c.name {
				if jsonEqual(u.input, c.args) {
					pick = u
					break
				}
				if pick == nil {
					pick = u
				}
			}
		}
		if pick != nil {
			pick.taken = true
			c.id = pick.id
		}
	}
	kept := r.calls[:0]
	for _, c := range r.calls {
		if res, ok := r.results[c.id]; ok && c.id != "" {
			delete(r.results, c.id)
			c.reply <- res
			continue
		}
		kept = append(kept, c)
	}
	r.calls = kept
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

// call is an MCP tools/call (for tool_use id use, "" when Claude Code
// says none): it waits for the agent's result.
func (r *run) call(ctx context.Context, name string, args json.RawMessage, use string) (toolResult, error) {
	offered := name
	r.mu.Lock()
	if orig, ok := r.names[name]; ok {
		name = orig
	}
	r.mu.Unlock()
	given := args // as Claude Code gave it: none at all is told by its message (whole.go)
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	c := &mcpCall{name: name, args: args, use: use, at: time.Now(), reply: make(chan toolResult, 1)}
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.matchLocked()
	matched := c.id != ""
	p, tui := r.proc.(*tuiProc)
	r.mu.Unlock()
	r.b.opt.Log.Debug("claude bridge: a call of the agent's tool", "tool", name, "use", use, "matched", matched)
	if tui && !matched {
		// its message may not come until the call is answered (whole.go)
		p.called(use, offered, given)
	}
	select {
	case res := <-c.reply:
		return res, nil
	case <-r.dead:
		return toolResult{}, errors.New("run ended")
	case <-ctx.Done():
		return toolResult{}, ctx.Err()
	}
}

// resume hands the agent's tool results to the waiting run.
func (r *run) resume(results map[string]toolResult, extra []translate.Block) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// the user's words sent beside the results go with the last of them,
	// marked as the user's (magpie: "The user's words beside tool results")
	if len(extra) > 0 {
		var lastID string
		for _, u := range r.uses {
			if _, ok := results[u.id]; ok {
				lastID = u.id
			}
		}
		if res, ok := results[lastID]; ok {
			for _, blk := range extra {
				switch blk.Type {
				case "text":
					text := blk.Text
					if !strings.HasPrefix(text, "<system-reminder>\n") {
						text = "[user message]\n" + text
					}
					res.content = append(res.content, map[string]any{"type": "text", "text": text})
				case "image":
					if im := mcpImage(blk.Source); im != nil {
						res.content = append(res.content, im)
					}
				}
			}
			results[lastID] = res
		}
	}
	for id, res := range results {
		r.results[id] = res
	}
	r.matchLocked()
}

// callStall is how long an interactive run may hold a call of the agent's
// tool that no reply has told the agent of: Claude Code waits on it, and
// only the agent can answer it, so the turn would wait for ever. A call
// tells itself within callFirst of being made (whole.go), so this is the
// last resort for one that can't: Claude Code gave it no tool_use id, or
// it came with no input and its message was never written.
var callStall = 10 * time.Second

// stalled says whether the run waits on such a call.
func (r *run) stalled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.id == "" && time.Since(c.at) >= callStall {
			return true
		}
	}
	return false
}

// stallInfo says what a stalled run waited on, for the log: the calls no
// reply told the agent of (name, whether Claude Code named a tool_use id, input
// size and age), the session, and whether it resumed one or streamed.
func (r *run) stallInfo() []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var calls []string
	for _, c := range r.calls {
		if c.id == "" {
			calls = append(calls, fmt.Sprintf("%s(use=%q args=%dB age=%s)", c.name, c.use, len(c.args), time.Since(c.at).Round(time.Second)))
		}
	}
	return []any{"session", r.session, "resumed", r.resumed, "calls", strings.Join(calls, ", "), "since_start", time.Since(r.started).Round(time.Second)}
}

const mcpPrefix = "mcp__paddock__"

// rename gives a tool call the agent's own name.
func (r *run) rename(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	cb, _ := m["content_block"].(map[string]any)
	if cb == nil || cb["type"] != "tool_use" {
		return raw
	}
	name, _ := cb["name"].(string)
	if bn, ok := strings.CutPrefix(name, mcpPrefix); ok {
		r.mu.Lock()
		orig, ok := r.names[bn]
		r.mu.Unlock()
		if ok {
			cb["name"] = orig
		} else {
			cb["name"] = bn
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// tail keeps the last few KB a process wrote.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
