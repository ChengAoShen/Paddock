package claudebridge

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// A reply the tap didn't stream is told whole, from the transcript, as
// magpie's helper tells it where Claude Code loads no tap: Claude Code
// 2.1.339 and later is a Bun build that ignores BUN_OPTIONS, so tap.js is
// never loaded and only the transcript says what the model answered.
// Claude Code writes a row for each content block of an assistant message
// once the message has ended, each row with the message's id, its final
// stop_reason and its usage. The rows of one message are kept until it is
// whole, then told as the events -p streams for it: message_start, each
// block's start, one delta and stop, then message_delta and message_stop.
// The message is whole once none of its rows came for messageQuiet, or
// anything else did.
//
// A message that calls the agent's tools may not be written until its
// calls are answered: Claude Code starts a call as soon as the model has
// streamed it (before the message ends) and writes the message only once
// it has ended and the calls made by then returned (2.1.340, 2.1.341;
// magpie #9441). The result is the agent's to give, so it would wait for
// ever. A call the transcript hasn't shown within callFirst of reaching
// Paddock's MCP server tells itself, as magpie's onCall does: a message
// calling it (with any other call that came meanwhile) is the reply, and
// the message Claude Code writes later holding it is left out, its usage
// accounted for when the next message is sent.
//
// The message left out may call more tools than told themselves: Claude
// Code makes the calls of one message one after the other, the next once
// the one before is answered, and a message that ends while its first call
// waits is written whole with its later calls, before they are made. Those
// are told as each is made, at once, with the input the message wrote
// (magpie's "written": told when it is made). Left out with the message
// and never told, the next call waited for ever on a result only the agent
// could give: the "stalled on a tool call" the bridge then ran as -p
// (Claude Code 2.1.340 and 2.1.341, a second call streamed after the first
// was called).
//
// A call whose input is empty when it is made (magpie #4611: a call made
// while its input was still being streamed) isn't told by itself: its
// message, which holds its input whole, tells it.

// messageQuiet is how long after a message's last row it is taken as whole
// (magpie's messageQuiet).
var messageQuiet = 150 * time.Millisecond

// callFirst is how long a call of the agent's tool waits for its message in
// the transcript before it tells itself (magpie's callFirst: a message
// written before its call was read 118 to 162ms after the call came in).
var callFirst = 500 * time.Millisecond

// wholeMsg is the message being read whole.
type wholeMsg struct {
	id     string
	model  string
	blocks []json.RawMessage
	uses   []string // its tool calls' ids
	stop   string
	stopSq any
	usage  map[string]any
	last   time.Time
}

// heldCall is a call of the agent's tool, as Claude Code made it over MCP.
type heldCall struct {
	id   string // Claude Code's tool_use id (_meta "claudecode/toolUseId")
	name string // as the run offers it
	args json.RawMessage
	at   time.Time
}

// streamUsageKeys are the usage fields Anthropic's own stream has; Claude Code's
// own (fallback_credit) are left out.
var streamUsageKeys = []string{"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens",
	"cache_creation", "server_tool_use", "service_tier"}

func pickUsage(u map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range streamUsageKeys {
		if v, ok := u[k]; ok && v != nil {
			out[k] = v
		}
	}
	if _, ok := out["input_tokens"]; !ok {
		out["input_tokens"] = 0
	}
	if _, ok := out["output_tokens"]; !ok {
		out["output_tokens"] = 0
	}
	return out
}

func (p *tuiProc) streamEvent(e map[string]any) {
	p.emit(map[string]any{"type": "stream_event", "event": e, "parent_tool_use_id": nil})
}

// wholeRow keeps an assistant row's blocks, ending the message before when
// the row is a new message's.
func (p *tuiProc) wholeRow(raw json.RawMessage) {
	var m struct {
		ID           string            `json:"id"`
		Model        string            `json:"model"`
		StopReason   string            `json:"stop_reason"`
		StopSequence any               `json:"stop_sequence"`
		Usage        map[string]any    `json:"usage"`
		Content      []json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || m.ID == "" {
		return
	}
	if p.whole != nil && p.whole.id != m.ID {
		p.endWhole()
	}
	w := p.whole
	if w == nil {
		w = &wholeMsg{id: m.ID, model: m.Model}
		p.whole = w
	}
	if m.StopReason != "" {
		w.stop = m.StopReason
	}
	if m.StopSequence != nil {
		w.stopSq = m.StopSequence
	}
	if m.Usage != nil {
		w.usage = m.Usage
	}
	for _, c := range m.Content {
		var b struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(c, &b) == nil && b.Type == "tool_use" && b.ID != "" {
			w.uses = append(w.uses, b.ID)
		}
		w.blocks = append(w.blocks, c)
	}
	w.last = time.Now()
}

// wholeBlock tells one content block as its start, one delta and its stop.
func (p *tuiProc) wholeBlock(i int, raw json.RawMessage) {
	var blk map[string]any
	if json.Unmarshal(raw, &blk) != nil {
		return
	}
	start := blk
	var deltas []map[string]any
	switch blk["type"] {
	case "text":
		start = map[string]any{"type": "text", "text": ""}
		if s, _ := blk["text"].(string); s != "" {
			deltas = append(deltas, map[string]any{"type": "text_delta", "text": s})
		}
	case "thinking":
		start = map[string]any{"type": "thinking", "thinking": ""}
		if s, _ := blk["thinking"].(string); s != "" {
			deltas = append(deltas, map[string]any{"type": "thinking_delta", "thinking": s})
		}
		if s, _ := blk["signature"].(string); s != "" {
			deltas = append(deltas, map[string]any{"type": "signature_delta", "signature": s})
		}
	case "tool_use":
		start = map[string]any{"type": "tool_use", "id": blk["id"], "name": blk["name"], "input": map[string]any{}}
		in := blk["input"]
		if in == nil {
			in = map[string]any{}
		}
		deltas = append(deltas, map[string]any{"type": "input_json_delta", "partial_json": string(mustJSON(in))})
	}
	p.streamEvent(map[string]any{"type": "content_block_start", "index": i, "content_block": start})
	for _, d := range deltas {
		p.streamEvent(map[string]any{"type": "content_block_delta", "index": i, "delta": d})
	}
	p.streamEvent(map[string]any{"type": "content_block_stop", "index": i})
}

// endWhole tells the message being read whole, if any: all of it, or
// nothing when its calls told themselves (tellCalls) already.
func (p *tuiProc) endWhole() {
	w := p.whole
	if w == nil {
		return
	}
	p.whole = nil
	late := false
	for _, id := range w.uses {
		if p.told[id] {
			late = true
			delete(p.told, id)
		}
	}
	if late {
		// the client has the calls that told themselves; what the message
		// cost goes with the next one, and its other calls are told as
		// they are made, with their input as written here
		addUsage(p.owed, w.usage)
		for _, raw := range w.blocks {
			var b struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Input json.RawMessage `json:"input"`
			}
			if json.Unmarshal(raw, &b) == nil && b.Type == "tool_use" && b.ID != "" && !p.given[b.ID] {
				p.written[b.ID] = b.Input
			}
		}
		return
	}
	for _, id := range w.uses {
		p.given[id] = true
	}
	usage := summed(p.owed["output_tokens"], w.usage, 0)
	extraInput := map[string]any{
		"input_tokens": p.owed["input_tokens"], "cache_read_input_tokens": p.owed["cache_read_input_tokens"],
		"cache_creation_input_tokens": p.owed["cache_creation_input_tokens"],
	}
	clear(p.owed)
	stop := w.stop
	if stop == "" {
		stop = "end_turn"
	}
	p.streamEvent(map[string]any{"type": "message_start", "message": map[string]any{"id": w.id, "type": "message",
		"role": "assistant", "model": w.model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": pickUsage(usage)}})
	for i, b := range w.blocks {
		p.wholeBlock(i, b)
	}
	p.emit(map[string]any{"type": "stream_event", "extra_input": extraInput, "event": map[string]any{
		"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": w.stopSq}, "usage": pickUsage(usage)}})
	p.streamEvent(map[string]any{"type": "message_stop"})
}

// wholeQuiet ends the message being read whole once its rows stopped.
func (p *tuiProc) wholeQuiet() {
	if p.whole != nil && time.Since(p.whole.last) >= messageQuiet {
		p.endWhole()
	}
}

// called hands tail a call of the agent's tool Claude Code made, when
// replies are told whole: tail tells it if its message doesn't come.
func (p *tuiProc) called(id, name string, args json.RawMessage) {
	if p.streaming || id == "" {
		return
	}
	select {
	case p.calls <- heldCall{id: id, name: name, args: args, at: time.Now()}:
	default:
	}
}

// noInput says a call came with no input at all: not even {}.
func noInput(args json.RawMessage) bool {
	s := strings.TrimSpace(string(args))
	return s == "" || s == "null"
}

// tellCalls tells, as a message of their own calling them all, the calls
// no message showed the client: those of a left-out message as soon as
// they are made, the others once the transcript hasn't shown their message
// within callFirst.
func (p *tuiProc) tellCalls() {
	due := false
	for _, c := range p.held {
		_, written := p.written[c.id]
		due = due || written || time.Since(c.at) >= callFirst
	}
	if !due {
		return
	}
	if p.whole != nil {
		for _, c := range p.held {
			if slices.Contains(p.whole.uses, c.id) {
				// the message being read calls it: shown, or left out
				p.endWhole()
				break
			}
		}
	}
	var tell, keep []heldCall
	for _, c := range p.held {
		input, written := p.written[c.id]
		switch {
		case p.given[c.id]:
		case written:
			delete(p.written, c.id)
			if len(input) > 0 && string(input) != "null" {
				c.args = input
			}
			tell = append(tell, c)
		case time.Since(c.at) < callFirst, noInput(c.args):
			keep = append(keep, c)
		default:
			tell = append(tell, c)
		}
	}
	p.held = keep
	if len(tell) == 0 {
		return
	}
	p.endWhole()
	p.streamEvent(map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_" + randomToken()[:24], "type": "message",
		"role": "assistant", "model": p.model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": pickUsage(nil)}})
	for i, c := range tell {
		p.told[c.id], p.given[c.id] = true, true
		args := c.args
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage("{}")
		}
		p.wholeBlock(i, mustJSON(map[string]any{"type": "tool_use", "id": c.id, "name": mcpPrefix + c.name, "input": args}))
	}
	p.streamEvent(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil},
		"usage": pickUsage(nil)})
	p.streamEvent(map[string]any{"type": "message_stop"})
}
