package claudebridge

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The transcript has a message only once it ends, so the interactive run
// takes its replies as they stream from the tap: Claude Code is a Bun
// program, and Bun loads first what BUN_OPTIONS names with --preload.
// tap.js copies the main turn's replies, as Anthropic streams them, to a
// file, and they are told on as -p's stream_event lines. The requests are
// Claude Code's own; the tap reads a copy of each reply's body. Ported
// from magpie's internal/claudetui/tap.go (github.com/yetone/magpie, MIT).
//
//go:embed tap.js
var tapJS []byte

const tapEnv = "PADDOCK_CLAUDE_TAP"

// guardEnv names the file tap.js reads the effort the run's next requests
// ask at (setEffort): the interactive mode takes another level only from a
// person typing /effort, which saves it as the account's default.
const guardEnv = "PADDOCK_CLAUDE_GUARD"

// how long a message of the transcript waits for its stream, and a turn's
// end for its streams to end; and how often the tap is read meanwhile
var (
	tapWait = time.Second
	tapPoll = 10 * time.Millisecond
)

type tapEmitter interface{ emit(v any) }

// tap reads what tap.js writes.
type tap struct {
	dir   string
	guard string // the effort file tap.js reads (guardEnv)
	f     *os.File
	rd    *bufio.Reader
	part  []byte
	// on: tap.js was loaded and taps Claude Code's requests
	on      bool
	seen    bool // tap.js said whether it is on
	open    map[int]*tapStream
	ended   map[int]bool
	started map[string]bool
	dropped map[string]bool
	out     tapEmitter
	// limits is an allowance told by a reply whose stream never began a
	// message, of stream limitsOf, told at the turn's end; toldOf is the
	// latest stream whose allowance was told
	limits   json.RawMessage
	limitsOf int
	toldOf   int
}

type tapStream struct {
	id      string
	stopped bool
	limits  json.RawMessage
}

// newTap writes tap.js and its file to a folder of its own, and returns
// what Claude Code's environment needs to load it; nil when it can't.
func newTap() (*tap, []string) {
	dir, err := tempDir("tap-")
	if err != nil {
		return nil, nil
	}
	t := &tap{dir: dir, guard: filepath.Join(dir, "guard.json"), open: map[int]*tapStream{}, ended: map[int]bool{}, started: map[string]bool{}, dropped: map[string]bool{}}
	js, out := filepath.Join(dir, "tap.js"), filepath.Join(dir, "tap.jsonl")
	if os.WriteFile(js, tapJS, 0o600) != nil || os.WriteFile(out, nil, 0o600) != nil {
		t.drop()
		return nil, nil
	}
	if t.f, err = os.Open(out); err != nil {
		t.drop()
		return nil, nil
	}
	t.rd = bufio.NewReaderSize(t.f, 1<<20)
	preload := filepath.ToSlash(js)
	// BUN_OPTIONS is split at whitespace with no quoting
	if strings.ContainsAny(preload, " \t\r\n") {
		t.drop()
		return nil, nil
	}
	opts := "--preload " + preload
	if v := strings.TrimSpace(os.Getenv("BUN_OPTIONS")); v != "" {
		opts = v + " " + opts
	}
	return t, []string{"BUN_OPTIONS=" + opts, tapEnv + "=" + out, guardEnv + "=" + t.guard}
}

func (t *tap) drop() {
	if t == nil {
		return
	}
	if t.f != nil {
		_ = t.f.Close()
	}
	_ = os.RemoveAll(t.dir)
}

// read tells what tap.js wrote since it was last read.
func (t *tap) read() {
	if t == nil || t.rd == nil {
		return
	}
	for {
		line, err := t.rd.ReadBytes('\n')
		t.part = append(t.part, line...)
		if err != nil {
			return
		}
		t.line(t.part)
		t.part = nil
	}
}

func (t *tap) line(b []byte) {
	var l struct {
		Tap     string            `json:"tap"`
		S       int               `json:"s"`
		Open    bool              `json:"open"`
		End     string            `json:"end"`
		Event   json.RawMessage   `json:"e"`
		Headers map[string]string `json:"h"`
	}
	if json.Unmarshal(b, &l) != nil || t.ended[l.S] {
		return
	}
	switch {
	case l.Tap != "":
		t.on, t.seen = l.Tap == "on", true
	case l.Open:
		t.open[l.S] = &tapStream{limits: rateLimitInfo(l.Headers)}
	case len(l.Event) > 0:
		var e struct {
			Type    string `json:"type"`
			Message struct {
				ID string `json:"id"`
			} `json:"message"`
		}
		if json.Unmarshal(l.Event, &e) != nil {
			return
		}
		st := t.open[l.S]
		if e.Type == "message_start" {
			var limits json.RawMessage
			if st != nil {
				limits = st.limits
			}
			st = &tapStream{id: e.Message.ID, limits: limits}
			t.open[l.S] = st
			if t.dropped[st.id] {
				t.keepLimits(l.S, st)
				return
			}
			t.started[st.id] = true
			// as -p tells it, before the reply
			if st.limits != nil && l.S > t.toldOf {
				t.out.emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": st.limits})
				t.toldOf = l.S
				if t.limitsOf < l.S {
					t.limits, t.limitsOf = nil, 0
				}
			}
			st.limits = nil
		}
		if st == nil || st.id == "" || t.dropped[st.id] {
			return
		}
		if e.Type == "message_stop" {
			st.stopped = true
		}
		t.event(l.Event)
	case l.End != "":
		t.end(l.S)
	}
}

// end ends stream n: one cut short ends as -p ends such a stream, with a
// message_stop and no message_delta.
func (t *tap) end(n int) {
	st := t.open[n]
	delete(t.open, n)
	t.ended[n] = true
	t.keepLimits(n, st)
	if st != nil && st.id != "" && !st.stopped && !t.dropped[st.id] {
		t.event(json.RawMessage(`{"type":"message_stop"}`))
	}
}

func (t *tap) event(e json.RawMessage) {
	t.out.emit(map[string]any{"type": "stream_event", "event": e, "parent_tool_use_id": nil})
}

// going says whether a stream is open, one with no message yet if bare.
func (t *tap) going(bare bool) bool {
	if t == nil {
		return false
	}
	for _, st := range t.open {
		if !bare || st.id == "" {
			return true
		}
	}
	return false
}

// before is called as the transcript names message id: it reports whether
// the message was streamed, waiting up to tapWait for a stream with no
// message yet to start as it. One that wasn't has its stream, if it comes
// late, left out.
func (t *tap) before(id string) bool {
	if t == nil {
		return false
	}
	t.read()
	if t.started[id] {
		return true
	}
	if !t.on || t.dropped[id] {
		return false
	}
	for until := time.Now().Add(tapWait); t.going(true) && time.Now().Before(until); {
		time.Sleep(tapPoll)
		t.read()
		if t.started[id] {
			return true
		}
	}
	t.dropped[id] = true
	return false
}

// settle is called before a turn's end is told: its streams end first,
// within tapWait, and any still going end there.
func (t *tap) settle() {
	if t == nil {
		return
	}
	t.read()
	for until := time.Now().Add(tapWait); t.going(false) && time.Now().Before(until); {
		time.Sleep(tapPoll)
		t.read()
	}
	for n := range t.open {
		t.end(n)
	}
	if t.limits != nil {
		t.out.emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": t.limits})
		t.limits, t.limitsOf = nil, 0
	}
}

func (t *tap) keepLimits(n int, st *tapStream) {
	if st == nil || st.limits == nil {
		return
	}
	if n > t.toldOf && n >= t.limitsOf {
		t.limits, t.limitsOf = st.limits, n
	}
	st.limits = nil
}

// limitWindows are the windows Anthropic tells on a reply, as
// anthropic-ratelimit-unified-<window>-*, by the kind -p names them.
var limitWindows = []struct{ kind, window string }{
	{"five_hour", "5h"},
	{"seven_day", "7d"},
	{"seven_day_opus", "7d_opus"},
	{"seven_day_sonnet", "7d_sonnet"},
	{"seven_day_overage_included", "7d_oi"},
}

// rateLimitInfo is a reply's allowance from its headers, as -p tells it in
// a rate_limit_event (magpie's rateLimitInfo): each window that says both
// its share used and when it renews; nil when none does.
func rateLimitInfo(h map[string]string) json.RawMessage {
	num := func(name string) (float64, bool) {
		v := strings.TrimSpace(h["anthropic-ratelimit-unified-"+name])
		f, err := strconv.ParseFloat(v, 64)
		return f, v != "" && err == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
	}
	ws := map[string]any{}
	for _, w := range limitWindows {
		used, ok := num(w.window + "-utilization")
		reset, ok2 := num(w.window + "-reset")
		if ok && ok2 {
			win := map[string]any{"utilization": used, "resetsAt": int64(math.Round(reset))}
			switch st := strings.TrimSpace(h["anthropic-ratelimit-unified-"+w.window+"-status"]); st {
			case "allowed", "allowed_warning", "rejected":
				win["status"] = st
			}
			ws[w.kind] = win
		}
	}
	status := h["anthropic-ratelimit-unified-status"]
	if len(ws) == 0 && status == "" {
		return nil
	}
	info := map[string]any{"unifiedWindows": ws}
	if status != "" {
		info["status"] = status
	}
	if r, ok := num("reset"); ok {
		info["resetsAt"] = int64(math.Round(r))
	}
	if c := h["anthropic-ratelimit-unified-representative-claim"]; c != "" {
		for _, w := range limitWindows {
			if c == w.kind || c == w.window {
				info["rateLimitType"] = w.kind
			}
		}
	}
	b, _ := json.Marshal(info)
	return b
}
